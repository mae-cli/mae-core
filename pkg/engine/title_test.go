package engine

import "testing"

func TestCleanTitle(t *testing.T) {
	cases := map[string]string{
		"My Chat Title":      "My Chat Title",
		"line one\nline two": "line one",
		`  "quoted"  `:       "quoted",
		"trailing dots...":   "trailing dots",
		"  spaced   out  ":   "spaced out",
		"":                   "",
		"‘curly’":            "curly",
	}
	for in, want := range cases {
		if got := cleanTitle(in); got != want {
			t.Errorf("cleanTitle(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCleanTitleRejectsRambles(t *testing.T) {
	long := make([]rune, 61)
	for i := range long {
		long[i] = 'a'
	}
	if got := cleanTitle(string(long)); got != "" {
		t.Fatalf("61-rune title = %q, want empty (caller keeps fallback)", got)
	}
	exactly60 := make([]rune, 60)
	for i := range exactly60 {
		exactly60[i] = 'a'
	}
	if got := cleanTitle(string(exactly60)); got == "" {
		t.Fatal("60-rune title should be kept")
	}
}
