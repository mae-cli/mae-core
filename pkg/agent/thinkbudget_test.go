package agent

import (
	"testing"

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
