package agent

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/mae-cli/mae-core/pkg/logger"
)

// Asks for approval via a terminal and, optionally, a remote channel.
// First answer wins. It fails closed on EOF, error or cancel.
type TerminalApprover struct {
	mu  sync.Mutex // serialises prompts
	out io.Writer

	// One long-lived stdin reader feeds this channel, so an abandoned prompt
	// (remote answered first) can't swallow the next typed line.
	lines chan string

	// tools approved for the session (terminal "always" only)
	always map[string]bool

	pmu     sync.Mutex // guards pending only; never held while prompting
	pending map[string]chan Decision
}

func NewTerminalApprover(in io.Reader, out io.Writer) *TerminalApprover {
	a := &TerminalApprover{
		out:     out,
		lines:   make(chan string, 16),
		always:  map[string]bool{},
		pending: map[string]chan Decision{},
	}
	go func() {
		r := bufio.NewReader(in)
		for {
			l, err := r.ReadString('\n')
			if l != "" {
				a.lines <- l
			}
			if err != nil {
				close(a.lines)
				return
			}
		}
	}()
	return a
}

// Resolve delivers a remote decision for a pending request. It returns false
// for unknown, expired or already-resolved tokens, so replays do nothing.
// Remote answers can only approve once or reject: never "always".
func (a *TerminalApprover) Resolve(token, decision string) bool {
	a.pmu.Lock()
	ch, ok := a.pending[token]
	if ok {
		delete(a.pending, token) // single-use
	}
	a.pmu.Unlock()
	if !ok {
		return false
	}
	d := Rejected
	if decision == "approved" {
		d = Approved
	}
	ch <- d // buffered(1), never blocks
	return true
}

// Drops anything typed while no prompt was active, so a stray "y" can't
// answer a later request.
func (a *TerminalApprover) drainStdin() {
	for {
		select {
		case _, ok := <-a.lines:
			if !ok {
				return
			}
		default:
			return
		}
	}
}

func (a *TerminalApprover) Approve(ctx context.Context, req ApprovalRequest) (Decision, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.always[req.ToolName] {
		return Approved, nil
	}

	a.drainStdin()

	// Ensure we start on a fresh line away from any streaming LLM text above
	fmt.Fprintln(logger.ConsoleOut())

	logger.PrintAction("Tool request: %s", req.ToolName)

	var argsMap map[string]any
	if err := json.Unmarshal([]byte(req.Args), &argsMap); err == nil {
		if path, ok := argsMap["path"]; ok {
			fmt.Fprintf(logger.ConsoleOut(), "  %s: %v\n", logger.Dim("path"), path)
		}

		if content, ok := argsMap["content"].(string); ok {
			fmt.Fprintf(logger.ConsoleOut(), "  %s:\n", logger.Dim("content"))
			for line := range strings.SplitSeq(content, "\n") {
				fmt.Fprintf(logger.ConsoleOut(), "      %s\n", line)
			}
		} else {
			var buf bytes.Buffer
			enc := json.NewEncoder(&buf)
			enc.SetEscapeHTML(false)
			enc.SetIndent("", "  ")
			if err := enc.Encode(argsMap); err == nil {
				fmt.Fprintln(logger.ConsoleOut(), "  args:")
				for line := range strings.SplitSeq(strings.TrimSpace(buf.String()), "\n") {
					fmt.Fprintf(logger.ConsoleOut(), "      %s\n", line)
				}
			}
		}
	} else {
		fmt.Fprintf(logger.ConsoleOut(), "  args: %s\n", req.Args)
	}

	// Prompt user
	fmt.Fprint(logger.ConsoleOut(), "\n  Allow? [y]es / [n]o / [a]lways this session: ")

	select {
	case <-ctx.Done():
		fmt.Fprintln(logger.ConsoleOut())
		return Rejected, ctx.Err()

	case l, ok := <-a.lines:
		fmt.Fprintln(logger.ConsoleOut())
		if !ok {
			return Rejected, io.EOF
		}
		switch strings.ToLower(strings.TrimSpace(l)) {
		case "y", "yes":
			return Approved, nil
		case "a", "always":
			a.always[req.ToolName] = true
			return ApprovedAlways, nil
		default:
			return Rejected, nil
		}
	}
}
