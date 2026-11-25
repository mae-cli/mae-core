package engine

import (
	"github.com/mae-cli/mae-core/pkg/node"
	"github.com/mae-cli/mae-core/pkg/ollama"
)

// estCharsPerToken approximates tokenisation (~4 chars per token).
const estCharsPerToken = 4

// estimateTokens approximates a message's token count, plus a small
// per-message overhead for the role and message framing.
func estimateTokens(s string) int {
	return (len(s)+estCharsPerToken-1)/estCharsPerToken + 4
}

// historyBudget is how many tokens of conversation history may be sent:
// the model's effective context window minus a reserve for the system
// prompt, the goal and the reply.
func historyBudget(m *node.ModelInfo) int {
	var ctx uint64
	if m != nil {
		ctx = m.ContextSize
		if ctx == 0 {
			ctx = m.MaxContextTokens
		}
	}
	if ctx == 0 {
		ctx = uint64(ollama.DefaultConfig().ContextLength)
	}
	return int(ctx * 3 / 4)
}

// fitHistory drops the oldest messages until the history fits maxTokens.
// The newest message is always kept. maxTokens <= 0 means no cap.
func fitHistory(msgs []ollama.ChatMessage, maxTokens int) []ollama.ChatMessage {
	if maxTokens <= 0 || len(msgs) == 0 {
		return msgs
	}
	total := 0
	for _, m := range msgs {
		total += estimateTokens(m.Content)
	}
	out := msgs
	for len(out) > 1 && total > maxTokens {
		total -= estimateTokens(out[0].Content)
		out = out[1:]
	}
	return out
}
