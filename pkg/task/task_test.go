package task

import (
	"testing"

	"github.com/mae-cli/mae-core/pkg/agent"
	"github.com/mae-cli/mae-core/pkg/models"
	"github.com/mae-cli/mae-core/pkg/node"
)

func TestDeriveCategory(t *testing.T) {
	cases := []struct {
		m    *node.ModelInfo
		want agent.IntentCategory
	}{
		{&node.ModelInfo{IsEmbedding: true, Name: "nomic-embed"}, agent.CategoryEmbedding},
		{&node.ModelInfo{Name: "qwen2.5-coder:7b"}, agent.CategoryCoding},
		{&node.ModelInfo{Name: "codellama"}, agent.CategoryCoding},
		{&node.ModelInfo{Name: "llama3.1"}, agent.CategoryChat},
		{&node.ModelInfo{Name: "llama3.1", SupportsThinking: true}, agent.CategoryChat}, // thinking no longer forces reasoning
	}
	for _, c := range cases {
		if got := DeriveCategory(c.m); got != c.want {
			t.Errorf("DeriveCategory(%q) = %q, want %q", c.m.Name, got, c.want)
		}
	}
}

func TestModelMatches(t *testing.T) {
	chatModel := &node.ModelInfo{Name: "llama3.1", SupportsTools: true, ContextSize: 8192}
	embed := &node.ModelInfo{Name: "nomic-embed", IsEmbedding: true}

	if !ModelMatches(chatModel, StepRequirements{}) {
		t.Fatal("plain model should match empty requirements")
	}
	if ModelMatches(embed, StepRequirements{}) {
		t.Fatal("embedding model must not match a non-embedding request")
	}
	if !ModelMatches(embed, StepRequirements{Category: "embedding"}) {
		t.Fatal("embedding model should match embedding category")
	}
	if !ModelMatches(embed, StepRequirements{TargetRole: agent.RoleEmbedding}) {
		t.Fatal("embedding model should match embedding role")
	}

	// GPU: a cold model with no VRAM report cannot satisfy NeedsGPU
	cold := &node.ModelInfo{Name: "big", Status: node.ModelAvailable, VramMb: 0}
	if ModelMatches(cold, StepRequirements{NeedsGPU: true}) {
		t.Fatal("cold model with VramMb=0 must not match NeedsGPU")
	}
	loaded := &node.ModelInfo{Name: "big", Status: node.ModelLoaded, VramMb: 8000}
	if !ModelMatches(loaded, StepRequirements{NeedsGPU: true}) {
		t.Fatal("loaded GPU model should match NeedsGPU")
	}

	// VRAM floor
	if ModelMatches(loaded, StepRequirements{MinVramMb: 16000}) {
		t.Fatal("8GB model must not match 16GB minimum")
	}

	// category / role / thinking / tools
	if ModelMatches(&node.ModelInfo{Name: "llama3.1"}, StepRequirements{Category: agent.CategoryCoding}) {
		t.Fatal("non-code model must not match coding category")
	}
	if ModelMatches(&node.ModelInfo{Name: "llama3.1"}, StepRequirements{TargetRole: agent.RolePlanner}) {
		t.Fatal("model without tools/thinking must not match planner role")
	}
	if ModelMatches(&node.ModelInfo{Name: "llama3.1", SupportsTools: true}, StepRequirements{NeedsThinking: true}) {
		t.Fatal("model without thinking must not match NeedsThinking")
	}
	if ModelMatches(&node.ModelInfo{Name: "llama3.1"}, StepRequirements{NeedsTools: true}) {
		t.Fatal("model without tools must not match NeedsTools")
	}

	// context window: ContextSize wins, MaxContextTokens is the fallback
	small := &node.ModelInfo{Name: "m", ContextSize: 4096, MaxContextTokens: 128000}
	if ModelMatches(small, StepRequirements{MinContextTokens: 8192}) {
		t.Fatal("effective context should be ContextSize (4096) when set")
	}
	fallback := &node.ModelInfo{Name: "m", ContextSize: 0, MaxContextTokens: 128000}
	if !ModelMatches(fallback, StepRequirements{MinContextTokens: 8192}) {
		t.Fatal("MaxContextTokens should be used when ContextSize is 0")
	}
}

func TestToHistory(t *testing.T) {
	msgs := []models.Message{
		{Role: "user", Content: "hi"},
		{Role: "assistant", Content: "hello"},
	}
	h := ToHistory(msgs)
	if len(h) != 2 || h[0].Role != "user" || h[0].Content != "hi" || h[1].Content != "hello" {
		t.Fatalf("history = %+v", h)
	}
}

func TestClipStepsRedactsReadFile(t *testing.T) {
	at := &ActiveTask{Steps: []Step{
		{Type: StepToolCall, Name: "read_file", Output: "secret file contents"},
		{Type: StepToolCall, Name: "run_code", Output: "exit code: 0"},
	}}
	out := at.ClipSteps()
	if out[0].Output != "[output not saved]" || !out[0].Truncated {
		t.Fatalf("read_file output = %q truncated=%v", out[0].Output, out[0].Truncated)
	}
	if out[1].Output != "exit code: 0" {
		t.Fatalf("run_code output = %q", out[1].Output)
	}
	// original must not be mutated
	if at.Steps[0].Output != "secret file contents" {
		t.Fatal("ClipSteps mutated the live task")
	}
}
