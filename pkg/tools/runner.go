package tools

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Embed the assets dir into the binary. gvisor.tar.zstd is a local,
// gitignored artifact, so on a fresh clone only extensions.json is present
// and the build still succeeds; sandbox setup then fails with a clear
// message (see gvisorAsset) instead of a compile error.
//
//go:embed assets
var assetsFS embed.FS

var embeddedExtensions = mustAsset("extensions.json")

func mustAsset(name string) []byte {
	b, err := assetsFS.ReadFile("assets/" + name)
	if err != nil {
		panic(fmt.Sprintf("embedded asset assets/%s: %v", name, err))
	}
	return b
}

// gvisorAsset returns the embedded gVisor archive, or a clear error when the
// gitignored gvisor.tar.zstd was never placed in pkg/tools/assets/.
func gvisorAsset() ([]byte, error) {
	b, err := assetsFS.ReadFile("assets/gvisor.tar.zstd")
	if err != nil {
		return nil, fmt.Errorf("gvisor.tar.zstd is not embedded: place it at pkg/tools/assets/gvisor.tar.zstd and rebuild (eval/build.sh checks this): %w", err)
	}
	if len(b) == 0 {
		return nil, errors.New("embedded gvisor.tar.zstd is empty: replace the placeholder at pkg/tools/assets/gvisor.tar.zstd with the real archive and rebuild")
	}
	return b, nil
}

type RunnerConfig struct {
	Image     string   `json:"image"`
	RunnerCmd []string `json:"runner_cmd"`
}

type fileExtensionSpecFull struct {
	Extension string   `json:"extension"`
	Image     string   `json:"image"`
	RunnerCmd []string `json:"runner_cmd"`
}

type runnerMapFile struct {
	Extensions []fileExtensionSpecFull `json:"extensions"`
}

// baseRunner contains common podman & gvisor execution state shared by both tools
type baseRunner struct {
	allowedRoot string
	runners     map[string]RunnerConfig
	images      map[string]struct{}
}

const (
	runTimeout  = 30 * time.Second
	pullTimeout = 10 * time.Minute
	maxOutput   = 64 * 1024 // bytes kept per stream
)

var (
	imageRe    = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._/:@-]{0,254}$`)
	gvisorOnce sync.Once
	runscPath  string
	gvisorErr  error
)

// goos is a package-level seam so tests can exercise non-Linux behavior on any host.
var goos = runtime.GOOS

func newBaseRunner(allowedRoot string, extraImages ...string) baseRunner {
	if abs, err := filepath.Abs(allowedRoot); err == nil {
		allowedRoot = abs
	}

	runners := make(map[string]RunnerConfig)
	images := make(map[string]struct{})

	var wrapper runnerMapFile
	if err := json.Unmarshal(embeddedExtensions, &wrapper); err == nil {
		for _, spec := range wrapper.Extensions {
			if spec.Image != "" {
				runners[strings.ToLower(spec.Extension)] = RunnerConfig{
					Image:     spec.Image,
					RunnerCmd: spec.RunnerCmd,
				}
				images[spec.Image] = struct{}{}
			}
		}
	}
	for _, img := range extraImages {
		if img != "" {
			images[img] = struct{}{}
		}
	}

	return baseRunner{
		allowedRoot: allowedRoot,
		runners:     runners,
		images:      images,
	}
}

// -----------------------------------------------------------------------------
// Embedded gVisor Unpacking Engine
// -----------------------------------------------------------------------------

func ensureGvisorExtracted() (string, error) {
	gvisorOnce.Do(func() {
		cacheDir, err := os.UserCacheDir()
		if err != nil {
			cacheDir = filepath.Join(os.Getenv("HOME"), ".cache")
		}
		targetDir := filepath.Join(cacheDir, "mae", "gvisor")
		targetRunsc := filepath.Join(targetDir, "runsc")

		tarBytes, err := gvisorAsset()
		if err != nil {
			gvisorErr = err
			return
		}

		// Version hashing to avoid unnecessary extractions
		hash := sha256.Sum256(tarBytes)
		versionTag := hex.EncodeToString(hash[:8])
		versionFile := filepath.Join(targetDir, ".version")

		if content, err := os.ReadFile(versionFile); err == nil && string(content) == versionTag {
			runscPath = targetRunsc
			return
		}

		_ = os.RemoveAll(targetDir)
		if err := os.MkdirAll(targetDir, 0755); err != nil {
			gvisorErr = fmt.Errorf("failed to create gvisor target dir: %w", err)
			return
		}

		tarPath := filepath.Join(targetDir, "gvisor.tar.zstd")
		if err := os.WriteFile(tarPath, tarBytes, 0644); err != nil {
			gvisorErr = fmt.Errorf("failed to write gvisor archive: %w", err)
			return
		}

		// Decompress embedded tar.zstd archive with automatic fallback
		cmd := exec.Command("tar", "--zstd", "-xf", tarPath, "-C", targetDir)
		if out, err := cmd.CombinedOutput(); err != nil {
			// Fallback: pipe 'zstd -d -c' into 'tar -xf' if system tar lacks --zstd flag support
			fallbackCmd := fmt.Sprintf("zstd -d -c %q | tar -xf - -C %q", tarPath, targetDir)
			if fbOut, fbErr := exec.Command("sh", "-c", fallbackCmd).CombinedOutput(); fbErr != nil {
				gvisorErr = fmt.Errorf("failed to unpack gvisor archive (tar error: %v [%s], fallback error: %v [%s])",
					err, string(out), fbErr, string(fbOut))
				return
			}
		}
		_ = os.Remove(tarPath)

		if err := os.Chmod(targetRunsc, 0755); err != nil {
			gvisorErr = fmt.Errorf("failed to make runsc executable: %w", err)
			return
		}

		_ = os.WriteFile(versionFile, []byte(versionTag), 0644)
		runscPath = targetRunsc
	})

	return runscPath, gvisorErr
}

func selinuxEnforcing() bool {
	b, err := os.ReadFile("/sys/fs/selinux/enforce")
	return err == nil && strings.TrimSpace(string(b)) == "1"
}

func exitCodeIs(err error, code int) bool {
	var ee *exec.ExitError
	return errors.As(err, &ee) && ee.ExitCode() == code
}

func killedBySignal(err error) (syscall.Signal, bool) {
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			return ws.Signal(), true
		}
	}
	return 0, false
}

// Go's toolchain spawns many threads, so it needs a higher nproc than 128.
func nprocFor(image string) int {
	if strings.Contains(image, "golang") {
		return 1024
	}
	return 128
}

// gvisorRuntimeArgs returns the podman flags that plug gVisor (runsc) in as
// the OCI runtime. runsc is a Linux binary and gVisor only supports Linux, so
// on macOS this returns nil: podman then runs containers with its default
// runtime inside the podman machine VM, which is the isolation boundary there.
func gvisorRuntimeArgs() ([]string, error) {
	if goos != "linux" {
		return nil, nil
	}
	runsc, err := ensureGvisorExtracted()
	if err != nil {
		return nil, err
	}
	return []string{"--runtime", runsc, "--runtime-flag", "ignore-cgroups"}, nil
}

// sandboxSpec carries everything needed to assemble the sandbox command line.
type sandboxSpec struct {
	name        string
	image       string
	runtimeArgs []string // podman global flags (gVisor on Linux only)
	nproc       int
	mountRoot   string // workspace mount source; empty = no workspace mount
	stdin       bool
	execCmd     []string
}

// buildSandboxInvocation assembles the command that launches the sandboxed
// podman run, returning the binary and its argv.
//
// Linux: podman is wrapped in a transient systemd user scope (cgroup limits as
// -p properties) and gVisor is plugged in via --runtime runsc.
// macOS: runsc cannot execute on the host and systemd does not exist, so podman
// is exec'd directly with its default runtime inside the podman machine VM and
// the scope limits are expressed as podman run flags instead.
func buildSandboxInvocation(goos string, spec sandboxSpec) (string, []string) {
	podmanArgs := []string{"podman"}
	if goos == "linux" {
		podmanArgs = append(podmanArgs, spec.runtimeArgs...)
	}
	podmanArgs = append(podmanArgs,
		"run", "--rm",
		"--name", spec.name,
		"--pull=never",
		"--network=none",
		"--ulimit", fmt.Sprintf("nproc=%d:%d", spec.nproc, spec.nproc),
		"--read-only",
		"--tmpfs=/tmp:rw,nosuid,nodev,size=128m",
		"--env=HOME=/tmp",
		"--env=GOCACHE=/tmp/gocache",
		"--env=GOPATH=/tmp/gopath",
		"--env=GOTOOLCHAIN=local",
		"--cap-drop=ALL",
		"--security-opt=no-new-privileges",
		fmt.Sprintf("--timeout=%d", int(runTimeout.Seconds())),
	)
	if goos == "linux" {
		if selinuxEnforcing() {
			// gVisor rejects specs that carry an SELinux label.
			podmanArgs = append(podmanArgs, "--security-opt=label=disable")
		}
	} else {
		// No systemd scope off-Linux: same limits as podman flags.
		// --memory-swap equal to --memory leaves zero swap (cf. MemorySwapMax=0).
		podmanArgs = append(podmanArgs,
			"--memory=1g",
			"--memory-swap=1g",
			"--pids-limit=2048",
			"--cpus=1",
		)
	}
	if spec.mountRoot != "" {
		podmanArgs = append(podmanArgs,
			"--userns=keep-id",
			"-v", fmt.Sprintf("%s:/workspace:ro", spec.mountRoot),
			"-w", "/workspace",
		)
	}
	if spec.stdin {
		podmanArgs = append(podmanArgs, "-i")
	}
	podmanArgs = append(podmanArgs, spec.image)
	podmanArgs = append(podmanArgs, spec.execCmd...)

	if goos == "linux" {
		// Transient systemd user scope provides the cgroup accounting.
		scope := append([]string{
			"--user", "--scope", "-q",
			"-p", "MemoryMax=1G",
			"-p", "MemorySwapMax=0",
			"-p", "TasksMax=2048",
			"-p", "CPUQuota=100%",
		}, podmanArgs...)
		return "systemd-run", scope
	}
	return podmanArgs[0], podmanArgs[1:]
}

func (b baseRunner) run(ctx context.Context, image string, mountWorkspace bool, stdin string, execCmd []string) (string, error) {
	if err := b.checkImage(image); err != nil {
		return "", err
	}
	if err := b.ensureImage(ctx, image); err != nil {
		return "", err
	}

	runtimeArgs, err := gvisorRuntimeArgs()
	if err != nil {
		return "", fmt.Errorf("gvisor setup failed: %w", err)
	}

	ctx, cancel := context.WithTimeout(ctx, runTimeout+5*time.Second)
	defer cancel()

	mountRoot := ""
	if mountWorkspace {
		mountRoot = b.allowedRoot
	}

	name := containerName()
	bin, argv := buildSandboxInvocation(goos, sandboxSpec{
		name:        name,
		image:       image,
		runtimeArgs: runtimeArgs,
		nproc:       nprocFor(image),
		mountRoot:   mountRoot,
		stdin:       stdin != "",
		execCmd:     execCmd,
	})

	cmd := exec.CommandContext(ctx, bin, argv...)
	cmd.WaitDelay = 5 * time.Second
	if stdin != "" {
		cmd.Stdin = strings.NewReader(strings.TrimSpace(stdin) + "\n")
	}

	stdout := &cappedBuffer{max: maxOutput}
	stderr := &cappedBuffer{max: maxOutput}
	cmd.Stdout = stdout
	cmd.Stderr = stderr

	start := time.Now()
	err = cmd.Run()
	if err != nil {
		removeContainer(name)

		// Our context expired, or podman's own --timeout fired (exits 255).
		if errors.Is(ctx.Err(), context.DeadlineExceeded) ||
			(exitCodeIs(err, 255) && time.Since(start) >= runTimeout) {
			return "", fmt.Errorf("execution timed out after %s\nstdout: %s\nstderr: %s",
				runTimeout, stdout.String(), stderr.String())
		}

		// The scope's OOM kill takes down podman itself, so we see a signal, not an exit code.
		if sig, ok := killedBySignal(err); ok {
			return "", fmt.Errorf("killed by %s (most likely hit the 1GB memory cap)\nstdout: %s\nstderr: %s",
				sig, stdout.String(), stderr.String())
		}

		return "", fmt.Errorf("execution failed: %w\nstdout: %s\nstderr: %s",
			err, stdout.String(), stderr.String())
	}

	var sb strings.Builder
	sb.WriteString("exit code: 0\n")
	if s := stdout.String(); s != "" {
		fmt.Fprintf(&sb, "stdout:\n%s\n", s)
	}
	if s := stderr.String(); s != "" {
		fmt.Fprintf(&sb, "stderr:\n%s\n", s)
	}
	return sb.String(), nil
}

func (b baseRunner) checkImage(image string) error {
	if !imageRe.MatchString(image) {
		return fmt.Errorf("invalid image reference %q", image)
	}
	if _, ok := b.images[image]; !ok {
		allowed := make([]string, 0, len(b.images))
		for img := range b.images {
			allowed = append(allowed, fmt.Sprintf("%q", img))
		}
		return fmt.Errorf("image %q is not in the approved image list. Approved images are: [%s]", image, strings.Join(allowed, ", "))
	}
	return nil
}

func (b baseRunner) ensureImage(ctx context.Context, image string) error {
	if exec.CommandContext(ctx, "podman", "image", "exists", image).Run() == nil {
		return nil
	}
	key := containerName()
	report(ctx, StepEvent{Kind: "sandbox", Key: key, Name: image})

	pctx, cancel := context.WithTimeout(ctx, pullTimeout)
	defer cancel()
	out, err := exec.CommandContext(pctx, "podman", "pull", "--quiet", image).CombinedOutput()

	ev := StepEvent{Kind: "sandbox", Key: key, Name: image, Done: true}
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if len(msg) > 500 {
			msg = msg[:500]
		}
		ev.Err = fmt.Sprintf("%v: %s", err, msg)
		report(ctx, ev)
		return fmt.Errorf("pull image %q: %s", image, ev.Err)
	}
	report(ctx, ev)
	return nil
}

func VerifyRootless(ctx context.Context) error {
	if os.Geteuid() == 0 {
		return errors.New("mae is running as root; run it as an unprivileged user")
	}
	out, err := exec.CommandContext(ctx, "podman", "info", "--format", "{{.Host.Security.Rootless}}").Output()
	if err != nil {
		return fmt.Errorf("podman info failed: %w", err)
	}
	if strings.TrimSpace(string(out)) != "true" {
		return errors.New("podman is not running rootless")
	}
	return nil
}

func containerName() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return "mae-run-" + hex.EncodeToString(b)
}

func removeContainer(name string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = exec.CommandContext(ctx, "podman", "rm", "-f", name).Run()
}

type cappedBuffer struct {
	buf       bytes.Buffer
	max       int
	truncated bool
}

func (c *cappedBuffer) Write(p []byte) (int, error) {
	remaining := c.max - c.buf.Len()
	switch {
	case remaining <= 0:
		if len(p) > 0 {
			c.truncated = true
		}
	case len(p) > remaining:
		c.buf.Write(p[:remaining])
		c.truncated = true
	default:
		c.buf.Write(p)
	}
	return len(p), nil
}

func (c *cappedBuffer) String() string {
	s := c.buf.String()
	if c.truncated {
		s += "\n[output truncated]"
	}
	return s
}
