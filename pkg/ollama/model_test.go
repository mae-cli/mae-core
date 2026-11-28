package ollama

import "testing"

func TestNormaliseTag(t *testing.T) {
	cases := map[string]string{
		"llama3":                 "llama3:latest",
		"llama3:latest":          "llama3:latest",
		"registry:5000/ns/model": "registry:5000/ns/model:latest", // only the last segment is checked for a tag
		"ns/model":               "ns/model:latest",
		"ns/model:v2":            "ns/model:v2",
	}
	for in, want := range cases {
		if got := normaliseTag(in); got != want {
			t.Errorf("normaliseTag(%q) = %q, want %q", in, got, want)
		}
	}
}
