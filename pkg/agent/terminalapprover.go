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

// Asks for approval via a terminal. It fails closed on EOF, error or cancel.
type TerminalApprover struct {
	mu  sync.Mutex
	in  *bufio.Reader
	out io.Writer

	// tools approved for the session
	always map[string]bool
}

func NewTerminalApprover(in io.Reader, out io.Writer) *TerminalApprover {
	return &TerminalApprover{in: bufio.NewReader(in), out: out, always: map[string]bool{}}
}

func (a *TerminalApprover) Approve(ctx context.Context, req ApprovalRequest) (Decision, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.always[req.ToolName] {
		return Approved, nil
	}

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
	fmt.Fprint(logger.ConsoleOut(), "  Allow? [y]es / [n]o / [a]lways this session: ")

	type reply struct {
		line string
		err  error
	}
	ch := make(chan reply, 1)
	go func() {
		l, err := a.in.ReadString('\n')
		ch <- reply{l, err}
	}()

	select {
	case <-ctx.Done():
		fmt.Fprintln(logger.ConsoleOut())
		return Rejected, ctx.Err()
	case r := <-ch:
		// Print a newline after user input so subsequent logs don't collide
		fmt.Fprintln(logger.ConsoleOut())

		if r.err != nil && strings.TrimSpace(r.line) == "" {
			return Rejected, r.err
		}
		switch strings.ToLower(strings.TrimSpace(r.line)) {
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
