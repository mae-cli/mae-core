package chat

import (
	"strings"
	"testing"
)

func TestCleanPrompt(t *testing.T) {
	if got := cleanPrompt("  /plan   write\n\na poem  "); got != "write a poem" {
		t.Fatalf("cleanPrompt = %q", got)
	}
	if got := cleanPrompt("plain prompt"); got != "plain prompt" {
		t.Fatalf("cleanPrompt = %q", got)
	}
}

func TestTitle(t *testing.T) {
	if got := title(""); got != "Untitled" {
		t.Fatalf("empty = %q", got)
	}
	if got := title("hello world"); got != "hello world" {
		t.Fatalf("short = %q", got)
	}
	long := strings.Repeat("x", titleMax+10)
	got := title(long)
	if len([]rune(got)) != titleMax+3 || !strings.HasSuffix(got, "...") {
		t.Fatalf("long title = %q (runes=%d)", got, len([]rune(got)))
	}
	// /plan prefix is stripped from the fallback title too
	if got := title("/plan do a thing"); got != "do a thing" {
		t.Fatalf("plan prefix = %q", got)
	}
}
