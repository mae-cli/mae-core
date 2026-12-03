package agent

import (
	"testing"

	"github.com/mae-cli/mae-core/pkg/ollama"
	"github.com/mae-cli/mae-core/pkg/tools"
)

func TestThinkExceedsBudget(t *testing.T) {
	if thinkExceedsBudget(0, 1_000_000) {
		t.Fatal("budget 0 must mean unlimited")
	}
	if thinkExceedsBudget(-1, 1_000_000) {
		t.Fatal("negative budget must mean unlimited")
	}
	if thinkExceedsBudget(10, 40) { // 40 chars ~ 10 tokens: at budget, not over
		t.Fatal("at budget must not exceed")
	}
	if !thinkExceedsBudget(10, 44) { // ~11 tokens > 10
		t.Fatal("over budget must exceed")
	}
}

func TestSetThinkBudget(t *testing.T) {
	a := New(nil, "m", RoleChat, tools.NewRegistry(), nil)
	a.SetThinkBudget(123)
	if a.thinkBudget != 123 {
		t.Fatalf("thinkBudget = %d, want 123", a.thinkBudget)
	}
}

func TestHasToolResult(t *testing.T) {
	if hasToolResult(nil) {
		t.Fatal("empty history has no tool result")
	}
	msgs := []ollama.ChatMessage{{Role: "user", Content: "hi"}, {Role: "assistant", Content: ""}}
	if hasToolResult(msgs) {
		t.Fatal("no tool message yet")
	}
	msgs = append(msgs, ollama.ChatMessage{Role: "tool", Content: "ok"})
	if !hasToolResult(msgs) {
		t.Fatal("tool message present")
	}
}
