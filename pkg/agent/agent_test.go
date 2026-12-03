package agent

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/mae-cli/mae-core/pkg/ollama"
)

func TestTruncate(t *testing.T) {
	if got := truncate("short"); got != "short" {
		t.Fatalf("short string changed: %q", got)
	}
	long := strings.Repeat("a", maxToolResult+100)
	got := truncate(long)
	if !strings.Contains(got, "…[truncated") {
		t.Fatalf("marker missing")
	}
	if !utf8.ValidString(got) {
		t.Fatal("truncate must not split a rune")
	}

	// multibyte char exactly at the cut point must not be split
	s := strings.Repeat("é", maxToolResult) // 2*maxToolResult bytes
	got = truncate(s)
	if !utf8.ValidString(got) {
		t.Fatal("multibyte split at boundary")
	}
}

func TestPrepareMessages(t *testing.T) {
	a := New(nil, "m", RoleChat, nil, nil)

	// empty history: system leads, goal appended as user
	msgs := a.prepareMessages(nil, "hello")
	if len(msgs) != 2 || msgs[0].Role != "system" || msgs[1].Role != "user" || msgs[1].Content != "hello" {
		t.Fatalf("msgs = %+v", msgs)
	}

	// existing system message is kept, not duplicated
	hist := []ollama.ChatMessage{{Role: "system", Content: "custom"}, {Role: "user", Content: "earlier"}}
	msgs = a.prepareMessages(hist, "now")
	if len(msgs) != 3 || msgs[0].Content != "custom" || msgs[2].Content != "now" {
		t.Fatalf("msgs = %+v", msgs)
	}

	// goal already the last user message: not appended twice
	msgs = a.prepareMessages(hist, "earlier")
	if len(msgs) != 2 {
		t.Fatalf("duplicate goal appended: %+v", msgs)
	}

	// caller's slice is not mutated
	if len(hist) != 2 || hist[0].Content != "custom" {
		t.Fatalf("input history mutated: %+v", hist)
	}
}

func TestRoleTemperatures(t *testing.T) {
	coder := New(nil, "m", RoleCoder, nil, nil)
	if coder.temp == nil || *coder.temp > 0.5 {
		t.Fatalf("coder temperature = %v, want a low pointer", coder.temp)
	}
	chat := New(nil, "m", RoleChat, nil, nil)
	if chat.temp != nil {
		t.Fatalf("chat should keep the model default (nil), got %v", *chat.temp)
	}
}

func TestFindToolsNudge(t *testing.T) {
	msgs := []ollama.ChatMessage{
		{Role: "tool", Name: "find_tools", Content: "Enabled. Call the best match NOW on your next turn:\n- srv__query: Query things\n  input: {}\n- srv__list: List things\n  input: {}\nShowing 2 of 9 matches on server \"srv\"\n"},
	}
	n := findToolsNudge(msgs)
	if !strings.Contains(n, "srv__query") || !strings.Contains(n, "srv__list") || !strings.Contains(n, "MUST call") {
		t.Fatalf("nudge = %q", n)
	}

	// last tool was not find_tools: no nudge
	msgs = append(msgs, ollama.ChatMessage{Role: "tool", Name: "get_time", Content: "noon"})
	if n := findToolsNudge(msgs); n != "" {
		t.Fatalf("no nudge expected, got %q", n)
	}

	// find_tools found nothing: no nudge
	if n := findToolsNudge([]ollama.ChatMessage{{Role: "tool", Name: "find_tools", Content: "No matching tools found."}}); n != "" {
		t.Fatalf("no nudge on empty result, got %q", n)
	}
}
