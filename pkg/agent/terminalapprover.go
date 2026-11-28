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

// Asks for approval through a terminal and, optionally,
// a remote channel. It fails closed on EOF or read errors
type TerminalApprover struct {
	mu     sync.Mutex
	in     *bufio.Reader
	out    io.Writer
	always map[string]bool

	pmu     sync.Mutex
	pending map[string]chan Decision
}

func NewTerminalApprover(in *bufio.Reader, out io.Writer) *TerminalApprover {
	if in == nil {
		in = bufio.NewReader(strings.NewReader(""))
	}
	if out == nil {
		out = io.Discard
	}

	return &TerminalApprover{
		in:      in,
		out:     out,
		always:  make(map[string]bool),
		pending: make(map[string]chan Decision),
	}
}

// Delivers a remote decision for a pending request.
// Remote answers can approve once or reject, never "always"
func (a *TerminalApprover) Resolve(token, decision string) bool {
	a.pmu.Lock()
	ch, ok := a.pending[token]
	if ok {
		delete(a.pending, token)
	}
	a.pmu.Unlock()

	if !ok {
		return false
	}

	d := Rejected
	if decision == "approved" {
		d = Approved
	}

	ch <- d
	return true
}

func (a *TerminalApprover) Approve(ctx context.Context, req ApprovalRequest) (Decision, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return Rejected, err
	}

	if a.always[req.ToolName] {
		return Approved, nil
	}

	fmt.Fprintln(a.out)
	fmt.Fprintf(a.out, "Tool request: %s\n", req.ToolName)

	var argsMap map[string]any
	if err := json.Unmarshal([]byte(req.Args), &argsMap); err == nil {
		if path, ok := argsMap["path"]; ok {
			fmt.Fprintf(a.out, "  %s: %v\n", logger.Dim("path"), path)
		}

		if content, ok := argsMap["content"].(string); ok {
			fmt.Fprintf(a.out, "  %s:\n", logger.Dim("content"))
			for _, line := range strings.Split(content, "\n") {
				fmt.Fprintf(a.out, "      %s\n", line)
			}
		} else {
			var buf bytes.Buffer
			enc := json.NewEncoder(&buf)
			enc.SetEscapeHTML(false)
			enc.SetIndent("", "  ")

			if err := enc.Encode(argsMap); err == nil {
				fmt.Fprintln(a.out, "  args:")
				for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
					fmt.Fprintf(a.out, "      %s\n", line)
				}
			}
		}
	} else {
		fmt.Fprintf(a.out, "  args: %s\n", req.Args)
	}

	if req.Destructive {
		// Never offer "always" for destructive calls: one approval covers
		// exactly this call, not the tool for the rest of the session.
		fmt.Fprint(a.out, "\n  Allow? [y]es / [n]o: ")
	} else {
		fmt.Fprint(a.out, "\n  Allow? [y]es / [n]o / [a]lways this session: ")
	}

	line, err := a.in.ReadString('\n')
	fmt.Fprintln(a.out)

	if err != nil {
		return Rejected, err
	}

	if err := ctx.Err(); err != nil {
		return Rejected, err
	}

	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return Approved, nil
	case "a", "always":
		if req.Destructive {
			return Rejected, nil // not offered for destructive tools; fail closed
		}
		a.always[req.ToolName] = true
		return ApprovedAlways, nil
	case "n", "no":
		return Rejected, nil
	default:
		return Rejected, nil
	}
}
