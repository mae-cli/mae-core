package config

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	MaeDir      string
	ConfigPath  string
	DBPath      string
	SecretsPath string
	Port        string

	AllowedRoot  string
	MCPServers   []MCPServerSpec
	NoColor      bool     // defaults to false
	AllowedHosts []string // extra Host values, e.g. "mae-box.lan:8080"
	AuthToken    string   // required if ListenAddr is not loopback

	PlannerThink   string // "auto" (default), "on" or "off"
	ThinkBudget    int    // max streamed thinking tokens per LLM call; 0 = unlimited
	ModelKeepAlive string // Ollama keep_alive for warmed models, e.g. "30m"; "-1" = forever
	NumCtx         int    // Ollama num_ctx override; 0 = built-in default (16384)
}

// defaultModelKeepAlive keeps a warmed model hot long enough that an
// in-flight plan is not evicted mid-task by the server's 5m default.
const defaultModelKeepAlive = "30m"

// Allowed values for the planner_think setting.
const (
	PlannerThinkAuto = "auto"
	PlannerThinkOn   = "on"
	PlannerThinkOff  = "off"
)

// Initializes ~/.mae directories and resolves runtime configuration
// from environment variables, ~/.mae/config.json, and built-in defaults.
func InitConfig() (Config, error) {
	maeDir, err := GetMaeDir()
	if err != nil {
		return Config{}, fmt.Errorf("initialize root directory: %w", err)
	}

	configPath := filepath.Join(maeDir, "config.json")
	dbPath := filepath.Join(maeDir, "data", "mae.sqlite")
	secretsPath := filepath.Join(maeDir, "secrets.json")

	// Missing config.json is expected on first run; defaults apply.
	// Anything else (malformed, unknown keys, future version, unsafe
	// permissions) is a hard error.
	fileCfg, err := loadConfigFile(configPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			fileCfg = fileConfig{}
		} else {
			return Config{}, fmt.Errorf("load config: %w", err)
		}
	}

	// TODO: implement secrets consumption once wired into runtime services.
	if _, err := loadSecrets(secretsPath); err != nil {
		if errors.Is(err, errUnsafePerms) {
			return Config{}, err
		}
		log.Printf("Warning loading secrets: %v", err)
	}

	port, err := resolvePort(fileCfg.Server.Port)
	if err != nil {
		return Config{}, err
	}
	plannerThink, err := resolvePlannerThink(fileCfg.PlannerThink)
	if err != nil {
		return Config{}, err
	}
	thinkBudget, err := resolveThinkBudget(fileCfg.ThinkBudgetTokens)
	if err != nil {
		return Config{}, err
	}
	keepAlive, err := resolveModelKeepAlive(fileCfg.ModelKeepAlive)
	if err != nil {
		return Config{}, err
	}
	numCtx, err := resolveNumCtx(fileCfg.NumCtx)
	if err != nil {
		return Config{}, err
	}

	return Config{
		MaeDir:         maeDir,
		ConfigPath:     configPath,
		DBPath:         dbPath,
		SecretsPath:    secretsPath,
		Port:           port,
		AllowedRoot:    resolveAllowedRoot(maeDir, fileCfg.AllowedRoot),
		MCPServers:     fileCfg.MCPServers,
		NoColor:        resolveNoColor(fileCfg.NoColor),
		PlannerThink:   plannerThink,
		ThinkBudget:    thinkBudget,
		ModelKeepAlive: keepAlive,
		NumCtx:         numCtx,
	}, nil
}

// Precedence: MAE_PORT env -> API_PORT env -> config.json server.port.
// The result is a string port, validated to 1-65535; empty means "unset".
func resolvePort(filePort int) (string, error) {
	port := os.Getenv("MAE_PORT")
	if port == "" {
		port = os.Getenv("API_PORT")
	}
	if port == "" && filePort != 0 {
		port = strconv.Itoa(filePort)
	}
	if port == "" {
		return "", nil
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return "", fmt.Errorf("invalid port %q: must be a number between 1 and 65535", port)
	}
	return port, nil
}

// Ensures the mae root and its standard subdirectories exist with 0700,
// and returns the root path. MAE_HOME overrides ~/.mae but must be absolute.
func GetMaeDir() (string, error) {
	maeDir := os.Getenv("MAE_HOME")
	if maeDir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("cannot resolve user home directory: %w", err)
		}
		maeDir = filepath.Join(home, ".mae")
	} else if !filepath.IsAbs(maeDir) {
		return "", fmt.Errorf("MAE_HOME must be an absolute path, got %q", maeDir)
	}

	for _, sub := range []string{"", "data", "logs", "workspaces"} {
		dir := filepath.Join(maeDir, sub)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return "", fmt.Errorf("failed to create directory %s: %w", dir, err)
		}
		// Tighten pre-existing dirs: older installs were created 0755.
		if err := os.Chmod(dir, 0o700); err != nil {
			return "", fmt.Errorf("failed to restrict permissions on %s: %w", dir, err)
		}
	}

	return maeDir, nil
}

// Precedence: MAE_ALLOWED_ROOT env -> config.json -> <maeDir>/workspaces.
func resolveAllowedRoot(maeDir, fileRoot string) string {
	root := os.Getenv("MAE_ALLOWED_ROOT")
	if root == "" {
		root = fileRoot
	}
	if root == "" {
		root = filepath.Join(maeDir, "workspaces")
	}
	return filepath.Clean(root)
}

// Precedence: NO_COLOR / MAE_NO_COLOR env -> config.json -> false.
func resolveNoColor(fileNoColor bool) bool {
	return fileNoColor ||
		os.Getenv("NO_COLOR") != "" ||
		os.Getenv("MAE_NO_COLOR") != ""
}

// Precedence: MAE_PLANNER_THINK env -> config.json planner_think -> "auto".
// Any other value is a hard error (strict config, same as a bad port).
func resolvePlannerThink(fileVal string) (string, error) {
	v := os.Getenv("MAE_PLANNER_THINK")
	if v == "" {
		v = fileVal
	}
	v = strings.ToLower(strings.TrimSpace(v))
	if v == "" {
		return PlannerThinkAuto, nil
	}
	switch v {
	case PlannerThinkAuto, PlannerThinkOn, PlannerThinkOff:
		return v, nil
	}
	return "", fmt.Errorf("invalid planner_think %q: must be %q, %q or %q", v, PlannerThinkAuto, PlannerThinkOn, PlannerThinkOff)
}

// Precedence: MAE_MODEL_KEEP_ALIVE env -> config.json model_keep_alive -> "30m".
// Must be a valid duration ("30m", "1h") or "-1" (keep forever).
func resolveModelKeepAlive(fileVal string) (string, error) {
	v := os.Getenv("MAE_MODEL_KEEP_ALIVE")
	if v == "" {
		v = fileVal
	}
	v = strings.TrimSpace(v)
	if v == "" {
		return defaultModelKeepAlive, nil
	}
	if v == "-1" {
		return v, nil
	}
	if _, err := time.ParseDuration(v); err != nil {
		return "", fmt.Errorf("invalid model_keep_alive %q: must be a duration like \"30m\" or \"-1\" (forever)", v)
	}
	return v, nil
}

// Precedence: MAE_NUM_CTX env -> config.json num_ctx -> 0 (built-in default).
// 0 means "use the default"; a positive value must be a sane window (>=512, <=1M).
func resolveNumCtx(fileVal int) (int, error) {
	if v := os.Getenv("MAE_NUM_CTX"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			return 0, fmt.Errorf("invalid MAE_NUM_CTX %q: must be a non-negative integer", v)
		}
		fileVal = n
	}
	if fileVal != 0 && (fileVal < 512 || fileVal > 1<<20) {
		return 0, fmt.Errorf("invalid num_ctx %d: must be 0 (default) or between 512 and %d", fileVal, 1<<20)
	}
	return fileVal, nil
}

// Precedence: MAE_THINK_BUDGET_TOKENS env -> config.json think_budget_tokens -> 0 (unlimited).
func resolveThinkBudget(fileVal int) (int, error) {
	if v := os.Getenv("MAE_THINK_BUDGET_TOKENS"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			return 0, fmt.Errorf("invalid MAE_THINK_BUDGET_TOKENS %q: must be a non-negative integer", v)
		}
		return n, nil
	}
	if fileVal < 0 {
		return 0, fmt.Errorf("invalid think_budget_tokens %d: must be a non-negative integer (0 = unlimited)", fileVal)
	}
	return fileVal, nil
}
