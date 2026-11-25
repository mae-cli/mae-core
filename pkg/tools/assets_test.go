package tools

import (
	"encoding/json"
	"testing"
)

func TestEmbeddedExtensionsJSONLoads(t *testing.T) {
	var wrapper fileExtensionsFile
	if err := json.Unmarshal(embeddedExtensions, &wrapper); err != nil {
		t.Fatalf("embedded extensions.json does not parse: %v", err)
	}
	if len(wrapper.Extensions) == 0 {
		t.Fatal("embedded extensions.json has no extensions")
	}
}
