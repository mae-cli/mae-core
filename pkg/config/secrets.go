package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
)

type Secrets struct{}

func loadSecrets(path string) (Secrets, error) {
	// secrets.json must not be accessible by group/others at all (e.g. 0644).
	if err := checkFilePerms(path, 0o077, "accessible by group or others"); err != nil {
		return Secrets{}, err
	}

	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			// Write a blank secrets file template if missing
			defaultSecrets := Secrets{}
			emptyJSON, _ := json.MarshalIndent(defaultSecrets, "", "  ")
			_ = os.WriteFile(path, emptyJSON, 0o600)
			return Secrets{}, fmt.Errorf("secrets file created at %s (please populate it)", path)
		}
		return Secrets{}, fmt.Errorf("failed to read secrets file: %w", err)
	}

	var sec Secrets
	if err := json.Unmarshal(data, &sec); err != nil {
		return Secrets{}, fmt.Errorf("failed to parse JSON in %s: %w", path, err)
	}

	return sec, nil
}
