package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/mae-cli/mae-core/pkg/agent"
	"github.com/mae-cli/mae-core/pkg/chat"
	"github.com/mae-cli/mae-core/pkg/logger"
	"github.com/mae-cli/mae-core/pkg/task"
)

type turnOpts struct {
	showWait bool
	verbose  bool
}

// errUserInterrupted is returned when the run was cancelled by the user
// (Ctrl-C), so the CLI can exit with a clear message instead of
// "context canceled".
var errUserInterrupted = errors.New("interrupted by user (task stopped)")

// Sends one prompt to a conversation and streams the reply.
// Model output goes to stdout; progress goes to stderr.
func runTurn(ctx context.Context, svc *chat.Service, convID, prompt string, ap agent.Approver, opts turnOpts) error {
	start := time.Now()

	waiting := false
	clearWait := func() {
		if waiting {
			fmt.Fprint(os.Stderr, "\r\033[K")
			waiting = false
		}
	}

	if opts.showWait {
		fmt.Fprint(os.Stderr, "  thinking...")
		waiting = true
	}

	sawTokens := false
	toolCalls, toolFailures := 0, 0
	var callStart time.Time

	req := chat.Request{
		TaskID:         fmt.Sprintf("cli-%d", time.Now().UnixNano()),
		ConversationID: convID,
		Prompt:         prompt,
		Approver:       ap,
	}

	hooks := chat.Hooks{
		OnChunk: func(c *task.Chunk) error {
			clearWait()

			lastOutputChar := byte('\n')
			ensureOutputNewline := func() {
				if lastOutputChar != '\n' {
					fmt.Println()
					lastOutputChar = '\n'
				}
			}
			switch c.Type {
			case task.ChunkStatus:
				ensureOutputNewline()
				logger.PrintStderrInfo("%s", c.Content)

			case task.ChunkThinking:
				// streamed reasoning only under --verbose
				if opts.verbose && c.Content != "" {
					logger.PrintStderrInfo("thinking: %s", oneLine(c.Content, 120))
				}

			case task.ChunkToken:
				sawTokens = true
				_, err := fmt.Print(c.Content)
				if len(c.Content) > 0 {
					lastOutputChar = c.Content[len(c.Content)-1]
				}
				return err

			case task.ChunkToolCall:
				ensureOutputNewline()
				logger.Info("tool call", "skill", c.Skill)
				toolCalls++
				callStart = time.Now()

				if opts.verbose && c.Content != "" {
					logger.PrintStderrInfo("Calling %s %s", c.Skill, oneLine(c.Content, 120))
				} else {
					logger.PrintStderrInfo("Calling %s...", c.Skill)
				}

			case task.ChunkToolResult:
				logger.Info("tool result", "skill", c.Skill)

				var took time.Duration
				if !callStart.IsZero() {
					took = time.Since(callStart).Round(10 * time.Millisecond)
				}

				if reason, failed := agent.ParseToolError(c.Content); failed {
					toolFailures++
					limit := 120
					if opts.verbose {
						limit = 400
					}
					logger.PrintErr("loading %s failed: %s", c.Model, oneLine(reason, limit))
				} else {
					logger.PrintStderrOK("%s done%s", c.Skill, tookSuffix(took))
				}

				fmt.Fprintln(os.Stderr)

			case task.ChunkModelLoadStart:
				ensureOutputNewline()
				logger.PrintStderrInfo("loading model %s...", c.Model)

			case task.ChunkModelLoadEnd:
				if c.LoadError != "" {
					logger.PrintStderrWarn("model %s failed to load: %s", c.Model, oneLine(c.LoadError, 120))
				} else {
					logger.PrintStderrInfo("model %s ready", c.Model)
				}

			case task.ChunkStepStart:
				ensureOutputNewline()
				logger.PrintStderrInfo("sandbox: preparing %s (%s)...", c.StepKind, c.StepName)

			case task.ChunkStepEnd:
				if c.StepError != "" {
					logger.PrintStderrWarn("sandbox %s failed: %s", c.StepName, oneLine(c.StepError, 120))
				} else {
					logger.PrintStderrOK("sandbox %s ready", c.StepName)
				}
			}

			return nil
		},
	}

	res := svc.Run(ctx, req, hooks)
	clearWait()

	// Fall back to the final answer if no streamed tokens arrived.
	if !sawTokens && res.Answer != "" {
		fmt.Print(res.Answer)
	}

	fmt.Println()

	switch {
	case toolCalls > 0 && toolFailures == toolCalls:
		subject := "the tool call"
		if toolCalls > 1 {
			subject = fmt.Sprintf("all %d tool calls", toolCalls)
		}
		logger.PrintStderrWarn("%s failed; the answer above may not be based on tool results\n", subject)

	case toolFailures > 0:
		logger.PrintStderrWarn("%d of %s failed\n", toolFailures, plural(toolCalls, "tool call"))
	}

	if res.Status == task.StatusCompleted && res.Model != "" && flagVerbose {
		parts := []string{res.Model + onNode(res.NodeID)}
		parts = append(parts, time.Since(start).Round(100*time.Millisecond).String())
		if toolCalls > 0 {
			parts = append(parts, plural(toolCalls, "tool call"))
		}
		logger.PrintStderrInfo("%s", strings.Join(parts, " · "))
	}

	fmt.Fprintln(os.Stderr)

	switch res.Status {
	case task.StatusCompleted:
		return nil
	case task.StatusCancelled:
		// Ctrl-C (e.g. at an approval prompt): say what happened instead of
		// surfacing a bare "context canceled"
		logger.PrintStderrWarn("interrupted — task cancelled before it finished")
		return errUserInterrupted
	default:
		if res.Err != nil {
			return res.Err
		}
		return fmt.Errorf("task ended with unexpected status: %v", res.Status)
	}
}

func onNode(id string) string {
	switch id {
	case "":
		return ""
	case "__manager__":
		return " on local"
	default:
		return " on " + id
	}
}

func oneLine(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) > max {
		return string(r[:max-1]) + "…"
	}
	return s
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

func tookSuffix(d time.Duration) string {
	if d <= 0 {
		return ""
	}
	return " (" + d.String() + ")"
}
