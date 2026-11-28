package tools

import (
	"reflect"
	"strings"
	"testing"
)

func TestGvisorRuntimeArgsNonLinux(t *testing.T) {
	for _, os := range []string{"darwin", "windows"} {
		old := goos
		goos = os
		restore := func() { goos = old }
		args, err := gvisorRuntimeArgs()
		restore()
		if err != nil {
			t.Fatalf("%s: gvisorRuntimeArgs returned error: %v", os, err)
		}
		if args != nil {
			t.Fatalf("%s: gVisor (runsc) is Linux-only, expected nil runtime args, got %v", os, args)
		}
	}
}

func TestBuildSandboxInvocationLinux(t *testing.T) {
	bin, argv := buildSandboxInvocation("linux", sandboxSpec{
		name:        "mae-run-abc123",
		image:       "docker.io/library/python:3.12-slim",
		runtimeArgs: []string{"--runtime", "/cache/mae/gvisor/runsc", "--runtime-flag", "ignore-cgroups"},
		nproc:       128,
		mountRoot:   "/home/u/.mae/workspaces/1",
		stdin:       true,
		execCmd:     []string{"python", "-"},
	})

	if bin != "systemd-run" {
		t.Fatalf("linux: expected systemd-run wrapper, got %q", bin)
	}

	wantPrefix := []string{
		"--user", "--scope", "-q",
		"-p", "MemoryMax=1G",
		"-p", "MemorySwapMax=0",
		"-p", "TasksMax=2048",
		"-p", "CPUQuota=100%",
		"podman",
		"--runtime", "/cache/mae/gvisor/runsc",
		"--runtime-flag", "ignore-cgroups",
		"run", "--rm",
		"--name", "mae-run-abc123",
		"--pull=never",
		"--network=none",
		"--ulimit", "nproc=128:128",
		"--read-only",
		"--tmpfs=/tmp:rw,nosuid,nodev,size=128m",
		"--env=HOME=/tmp",
		"--env=GOCACHE=/tmp/gocache",
		"--env=GOPATH=/tmp/gopath",
		"--env=GOTOOLCHAIN=local",
		"--cap-drop=ALL",
		"--security-opt=no-new-privileges",
	}
	if !reflect.DeepEqual(argv[:len(wantPrefix)], wantPrefix) {
		t.Fatalf("linux: argv prefix mismatch\n got: %v\nwant: %v", argv[:len(wantPrefix)], wantPrefix)
	}

	joined := strings.Join(argv, " ")
	for _, want := range []string{
		"--userns=keep-id",
		"/home/u/.mae/workspaces/1:/workspace:ro",
		"-w /workspace",
		"-i",
		"docker.io/library/python:3.12-slim",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("linux: argv missing %q\nfull: %s", want, joined)
		}
	}

	// image and exec command come last
	tail := argv[len(argv)-3:]
	if !reflect.DeepEqual(tail, []string{"docker.io/library/python:3.12-slim", "python", "-"}) {
		t.Fatalf("linux: expected image+execCmd at argv tail, got %v", tail)
	}
}

func TestBuildSandboxInvocationDarwin(t *testing.T) {
	// runtimeArgs is passed with a runsc path on purpose: the builder must drop
	// it on darwin because gVisor cannot run on macOS.
	bin, argv := buildSandboxInvocation("darwin", sandboxSpec{
		name:        "mae-run-abc123",
		image:       "docker.io/library/python:3.12-slim",
		runtimeArgs: []string{"--runtime", "/cache/mae/gvisor/runsc", "--runtime-flag", "ignore-cgroups"},
		nproc:       128,
		mountRoot:   "/Users/u/.mae/workspaces/1",
		stdin:       true,
		execCmd:     []string{"python", "-"},
	})

	if bin != "podman" {
		t.Fatalf("darwin: expected podman to be exec'd directly (no systemd), got %q", bin)
	}
	if argv[0] != "run" || argv[1] != "--rm" {
		t.Fatalf("darwin: expected argv to start with 'run --rm' (binary returned separately), got %v", argv[:2])
	}

	joined := strings.Join(argv, " ")
	for _, unwanted := range []string{
		"systemd-run",
		"--runtime",
		"runsc",
		"ignore-cgroups",
		"MemoryMax",
		"MemorySwapMax",
		"TasksMax",
		"CPUQuota",
		"label=disable",
	} {
		if strings.Contains(joined, unwanted) {
			t.Errorf("darwin: argv must not contain %q (Linux/gVisor/systemd-only)\nfull: %s", unwanted, joined)
		}
	}

	for _, want := range []string{
		"run", "--rm",
		"--name mae-run-abc123",
		"--pull=never",
		"--network=none",
		"--ulimit nproc=128:128",
		"--read-only",
		"--cap-drop=ALL",
		"--security-opt=no-new-privileges",
		// podman-native equivalents of the systemd scope limits
		"--memory=1g",
		"--memory-swap=1g",
		"--pids-limit=2048",
		"--cpus=1",
		"--userns=keep-id",
		"/Users/u/.mae/workspaces/1:/workspace:ro",
		"-w /workspace",
		"-i",
		"docker.io/library/python:3.12-slim",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("darwin: argv missing %q\nfull: %s", want, joined)
		}
	}

	tail := argv[len(argv)-3:]
	if !reflect.DeepEqual(tail, []string{"docker.io/library/python:3.12-slim", "python", "-"}) {
		t.Fatalf("darwin: expected image+execCmd at argv tail, got %v", tail)
	}
}

func TestBuildSandboxInvocationDarwinNoMountNoStdin(t *testing.T) {
	bin, argv := buildSandboxInvocation("darwin", sandboxSpec{
		name:    "mae-run-def456",
		image:   "docker.io/library/golang:1.23",
		nproc:   1024,
		execCmd: []string{"go", "run", "."},
	})
	if bin != "podman" {
		t.Fatalf("darwin: expected podman, got %q", bin)
	}
	joined := strings.Join(argv, " ")
	for _, unwanted := range []string{"--userns=keep-id", "/workspace", " -i "} {
		if strings.Contains(joined, unwanted) {
			t.Errorf("darwin (no mount/stdin): argv must not contain %q\nfull: %s", unwanted, joined)
		}
	}
	if !strings.Contains(joined, "--ulimit nproc=1024:1024") {
		t.Errorf("darwin: golang image should raise nproc to 1024\nfull: %s", joined)
	}
	tail := argv[len(argv)-4:]
	if !reflect.DeepEqual(tail, []string{"docker.io/library/golang:1.23", "go", "run", "."}) {
		t.Fatalf("darwin: expected image+execCmd at argv tail, got %v", tail)
	}
}
