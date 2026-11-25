package agent

import (
	"context"
	"log"
)

type Decision int

const (
	Rejected Decision = iota
	Approved
	ApprovedAlways // approve this tool for the rest of the session
)

type ApprovalRequest struct {
	ToolName    string
	Args        string // stringified args, for display
	Destructive bool   // true => "always" must never be offered or granted (fail closed)
}

// Used by task executors to request decisions
type Approver interface {
	Approve(ctx context.Context, req ApprovalRequest) (Decision, error)
}

type DenyApprover struct{}

func (DenyApprover) Approve(ctx context.Context, req ApprovalRequest) (Decision, error) {
	return Rejected, nil
}

// AutoApprove approves every request exactly once (never "always").
// For scripted / non-interactive runs where no human can answer
// (eval harness, CI) — pair with the CLI's --yes flag, which logs each
// auto-approved call.
type AutoApprove struct{}

func (AutoApprove) Approve(ctx context.Context, req ApprovalRequest) (Decision, error) {
	if ctx.Err() != nil {
		return Rejected, ctx.Err() // Ctrl-C still cancels even with --yes
	}
	log.Printf("auto-approve (--yes): %s %s", req.ToolName, req.Args) // audit trail in mae.log
	return Approved, nil
}

// Is implemented by approvers that support external resolution (e.g., WSApprover)
type Resolver interface {
	Resolve(reqID string, decision Decision)
}
