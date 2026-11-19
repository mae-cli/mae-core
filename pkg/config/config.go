package config

import (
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
	ListenAddr   string   // default "127.0.0.1:" + Port
	AllowedHosts []string // extra Host values, e.g. "mae-box.lan:8080"
	AuthToken    string   // required if ListenAddr is not loopback
}

func InitConfig() (Config, error) {
	maeDir, err := GetMaeDir()
	if err != nil {
		return Config{}, fmt.Errorf("initialise root directory: %w", err)
	}

	configPath := filepath.Join(maeDir, "config.json")
	dbPath := filepath.Join(maeDir, "data", "mae.sqlite")
	secretsPath := filepath.Join(maeDir, "secrets.json")

	// Load ~/.mae/config.json (missing file is fine; defaults apply)
	fileCfg, err := loadConfigFile(configPath)
	if err != nil && !os.IsNotExist(err) {
		log.Printf("Warning loading config.json: %v", err)
	}

	// Port precedence: API_PORT env -> config.json -> "8080"
	port := os.Getenv("API_PORT")
	if port == "" {
		if fileCfg.Port > 0 {
			port = strconv.Itoa(fileCfg.Port)
		} else {
			port = "8080"
		}
	}

	// NoColor precedence: NO_COLOR / MAE_NO_COLOR env -> config.json (defaults to false)
	noColor := fileCfg.NoColor ||
		os.Getenv("NO_COLOR") != "" ||
		os.Getenv("MAE_NO_COLOR") != ""

	// TODO: implement
	// Load secrets from ~/.mae/secrets.json
	_, err = loadSecrets(secretsPath)
	if err != nil {
		log.Printf("Warning loading secrets: %v", err)
	}

	return Config{
		MaeDir:      maeDir,
		ConfigPath:  configPath,
		DBPath:      dbPath,
		SecretsPath: secretsPath,
		Port:        port,
		AllowedRoot: fileCfg.AllowedRoot,
		MCPServers:  fileCfg.MCPServers,
		NoColor:     noColor,
	}, nil
}

func GetMaeDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("cannot resolve user home directory: %w", err)
	}
	maeDir := filepath.Join(home, ".mae")

	for _, sub := range []string{"", "data", "logs"} {
		if err := os.MkdirAll(filepath.Join(maeDir, sub), 0o755); err != nil {
			return "", fmt.Errorf("failed to create directory %s: %w", sub, err)
		}
	}
	return maeDir, nil
}
