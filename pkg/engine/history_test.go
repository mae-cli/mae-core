package engine

import (
	"strings"
	"testing"

	"github.com/mae-cli/mae-core/pkg/node"
	"github.com/mae-cli/mae-core/pkg/ollama"
)

func TestEstimateTokens(t *testing.T) {
	if got := estimateTokens(""); got != 4 { // overhead only
		t.Fatalf("empty = %d, want 4", got)
	}
	if got := estimateTokens(strings.Repeat("x", 400)); got != 104 { // 100 tokens + 4
		t.Fatalf("400 chars = %d, want 104", got)
	}
}

func TestFitHistory(t *testing.T) {
	msgs := []ollama.ChatMessage{
		{Role: "user", Content: strings.Repeat("a", 400)},
		{Role: "assistant", Content: strings.Repeat("b", 400)},
		{Role: "user", Content: "latest question"},
	}

	// fits: unchanged
	if got := fitHistory(msgs, 10000); len(got) != 3 {
		t.Fatalf("fits: got %d msgs", len(got))
	}
	// no cap
	if got := fitHistory(msgs, 0); len(got) != 3 {
		t.Fatalf("cap 0: got %d msgs", len(got))
	}
	// tight budget: oldest dropped, newest always kept
	got := fitHistory(msgs, estimateTokens("latest question")+10)
	if len(got) != 1 || got[0].Content != "latest question" {
		t.Fatalf("tight budget: got %d msgs, last=%q", len(got), got[len(got)-1].Content)
	}
	// medium budget: only the two newest survive
	got = fitHistory(msgs, estimateTokens(strings.Repeat("b", 400))+estimateTokens("latest question")+10)
	if len(got) != 2 || got[0].Content != strings.Repeat("b", 400) {
		t.Fatalf("medium: got %d msgs", len(got))
	}
}

func TestHistoryBudget(t *testing.T) {
	def := ollama.DefaultConfig().ContextLength
	if got := historyBudget(nil); got != def*3/4 {
		t.Fatalf("nil model = %d, want %d", got, def*3/4)
	}
	m := &node.ModelInfo{ContextSize: 8192, MaxContextTokens: 128000}
	if got := historyBudget(m); got != 8192*3/4 {
		t.Fatalf("ContextSize should win: %d", got)
	}
	m = &node.ModelInfo{ContextSize: 0, MaxContextTokens: 4096}
	if got := historyBudget(m); got != 4096*3/4 {
		t.Fatalf("MaxContextTokens fallback: %d", got)
	}
}
