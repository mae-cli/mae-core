package task

import (
	"context"
	"strings"
	"time"

	"github.com/mae-cli/mae-core/pkg/agent"
	"github.com/mae-cli/mae-core/pkg/models"
	"github.com/mae-cli/mae-core/pkg/node"
	"github.com/mae-cli/mae-core/pkg/ollama"
)

type ActiveTask struct {
	ID     string `json:"id"`
	NodeID string `json:"node_id"`
	ChatID string `json:"chat_id"`

	Goal   string `json:"goal"`
	Model  string `json:"model"`
	Status string `json:"status,omitempty"`

	Steps     []Step `json:"steps,omitempty"`
	StepCount int    `json:"step_count"`
	stepSeq   int

	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at"`
}

// Matches what gRPC streams expect (and what local consumers can implement).
type TaskStream interface {
	Send(*Chunk) error
	Context() context.Context
}

// Describes what a task needs from a worker.
type StepRequirements struct {
	NeedsGPU      bool   // hard: node must have a GPU
	PreferGPU     bool   // soft: GPU nodes score higher, CPU nodes still eligible
	MinVramMb     uint64 // minimum free VRAM required; 0 = no minimum
	PreferLight   bool   // prefer low-load workers / smaller models / non-thinking models for low TTFT
	PreferCapable bool   // soft: larger models win over warm or small ones

	Category         agent.IntentCategory // "chat" | "coding" | "reasoning" | "embedding"; empty = any
	TargetRole       string               // agent.RoleClassifier, agent.RoleSummariser, etc.
	NeedsThinking    bool                 // hard: step requires internal chain-of-thought reasoning
	RequiredTools    []string
	NeedsTools       bool     // hard: step requires tool execution capabilities
	AllowedTools     []string // specific tool IDs required by the step
	MinContextTokens uint64   // minimum effective context window size
	ContextTokens    uint64   // effective context window to reserve KV cache for; 0 = default num_ctx
}

// Converts stored conversation messages (DB rows) into
// wire format for dispatching a Task to a node. Manager-side.
func ToHistory(msgs []models.Message) []ollama.ChatMessage {
	out := make([]ollama.ChatMessage, 0, len(msgs))
	for _, m := range msgs {
		out = append(out, ollama.ChatMessage{Role: m.Role, Content: m.Content})
	}
	return out
}

// Computes a model's high-level routing category from its
// capability flags and name. Shared by manager (persistence) and cluster (routing)
// so both agree on the same classification without duplicating the logic.
func DeriveCategory(m *node.ModelInfo) agent.IntentCategory {
	if m.IsEmbedding {
		return agent.CategoryEmbedding
	}
	// removed: if m.SupportsThinking { return reasoning }
	name := strings.ToLower(m.Name)
	if strings.Contains(name, "code") || strings.Contains(name, "coder") {
		return agent.CategoryCoding
	}
	return agent.CategoryChat
}

// Reports whether a model satisfies a step's capability requirements.
func ModelMatches(m *node.ModelInfo, req StepRequirements) bool {
	// Hard check: Embedding isolation
	if m.IsEmbedding && req.Category != "embedding" && req.TargetRole != agent.RoleEmbedding {
		return false
	}

	// Hardware / VRAM headroom checks
	if req.NeedsGPU && m.Status != "loaded" && m.VramMb == 0 {
		return false
	}
	if req.MinVramMb > 0 && m.VramMb < req.MinVramMb {
		return false
	}

	// Category matching (if explicitly requested)
	if req.Category != "" && DeriveCategory(m) != req.Category {
		return false
	}

	// Target Role matching (functional capability check)
	if req.TargetRole != "" && !agent.SupportsRole(m, req.TargetRole) {
		return false
	}

	// Explicit feature requirements
	if req.NeedsThinking && !m.SupportsThinking {
		return false
	}
	if req.NeedsTools && !m.SupportsTools {
		return false
	}

	// Context size checks
	effectiveContext := m.ContextSize
	if effectiveContext == 0 {
		effectiveContext = m.MaxContextTokens
	}
	if req.MinContextTokens > 0 && effectiveContext < req.MinContextTokens {
		return false
	}

	return true
}

// Returns a copy without the steps slice, so events never alias live state.
func (t *ActiveTask) slim() ActiveTask { c := *t; c.Steps = nil; return c }

func (t *ActiveTask) clone() ActiveTask {
	c := *t
	c.Steps = append([]Step(nil), t.Steps...)
	return c
}

func (t ActiveTask) ClipSteps() []Step {
	out := make([]Step, len(t.Steps))
	copy(out, t.Steps)
	for i := range out {
		s := &out[i]
		if s.Type == StepToolCall && noPersistOutput[s.Name] && s.Output != "" {
			s.Output = "[output not saved]"
			s.Truncated = true
		}
		s.clipText()
	}
	return out
}
