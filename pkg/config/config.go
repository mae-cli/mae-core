package config

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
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
}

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

	return Config{
		MaeDir:      maeDir,
		ConfigPath:  configPath,
		DBPath:      dbPath,
		SecretsPath: secretsPath,
		Port:        port,
		AllowedRoot: resolveAllowedRoot(maeDir, fileCfg.AllowedRoot),
		MCPServers:  fileCfg.MCPServers,
		NoColor:     resolveNoColor(fileCfg.NoColor),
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
