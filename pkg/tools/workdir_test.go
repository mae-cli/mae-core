package tools

import "testing"

func TestSanitizeSlug(t *testing.T) {
	cases := map[string]string{
		"Hello World!":    "hello-world",
		"conv_123":        "conv_123",
		"..":              "scratch",
		"":                "scratch",
		"   ":             "scratch",
		"a/b\\c":          "a-b-c",
		"  --x--  ":       "x",
		"abc.":            "abc",
		"UPPER Case":      "upper-case",
		"héllo":           "h-llo",
		"chat-2026-11-24": "chat-2026-11-24",
	}
	for in, want := range cases {
		if got := SanitizeSlug(in); got != want {
			t.Errorf("SanitizeSlug(%q) = %q, want %q", in, got, want)
		}
	}

	long := make([]byte, 100)
	for i := range long {
		long[i] = 'a'
	}
	if got := SanitizeSlug(string(long)); got != "scratch" {
		t.Errorf("over-64-char slug = %q, want scratch", got)
	}
}
