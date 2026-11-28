package tools

import (
	"fmt"
	"path/filepath"
	"strings"
)

func resolvePath(allowedRoot, requested string) (string, error) {
	full := filepath.Join(allowedRoot, requested)
	rel, err := filepath.Rel(allowedRoot, full)
	if err != nil || strings.HasPrefix(rel, "..") {
		return "", fmt.Errorf("path %q is outside the allowed root", requested)
	}
	return full, nil
}
