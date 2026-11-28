package task

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestClipShort(t *testing.T) {
	s, clipped := clip("hello", 100)
	if s != "hello" || clipped {
		t.Fatalf("clip short = (%q, %v)", s, clipped)
	}
}

func TestClipLongKeepsHeadAndTail(t *testing.T) {
	body := strings.Repeat("a", 1000) + strings.Repeat("b", 1000)
	out, clipped := clip(body, 500)
	if !clipped {
		t.Fatal("expected clipped=true")
	}
	if !strings.Contains(out, "…[") || !strings.Contains(out, "bytes omitted]…") {
		t.Fatalf("marker missing: %q", out)
	}
	if !strings.HasPrefix(out, strings.Repeat("a", 100)) {
		t.Fatal("head not preserved")
	}
	if !strings.HasSuffix(out, strings.Repeat("b", 100)) {
		t.Fatal("tail not preserved")
	}
	if !utf8.ValidString(out) {
		t.Fatal("clip must cut on rune boundaries")
	}
}

func TestClipMultibyteBoundary(t *testing.T) {
	s := strings.Repeat("é", 1000) // 2 bytes per rune
	out, clipped := clip(s, 100)
	if !clipped || !utf8.ValidString(out) {
		t.Fatalf("clipped=%v valid=%v", clipped, utf8.ValidString(out))
	}
}

func TestClipTinyBudget(t *testing.T) {
	// n below the marker reserve must not panic
	out, clipped := clip(strings.Repeat("x", 100), 10)
	if !clipped || !strings.Contains(out, "bytes omitted") {
		t.Fatalf("out=%q clipped=%v", out, clipped)
	}
}

func TestStepClipText(t *testing.T) {
	s := &Step{Input: strings.Repeat("i", maxStepText+1), Error: strings.Repeat("e", maxStepError+1)}
	s.clipText()
	if !s.Truncated {
		t.Fatal("Truncated should be set")
	}
	if len(s.Input) > maxStepText+clipMarkerReserve || len(s.Error) > maxStepError+clipMarkerReserve {
		t.Fatalf("input/error not clipped: %d %d", len(s.Input), len(s.Error))
	}

	s = &Step{Input: "short"}
	s.clipText()
	if s.Truncated || s.Input != "short" {
		t.Fatalf("short step changed: %+v", s)
	}
}
