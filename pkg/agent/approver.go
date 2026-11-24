package agent

import (
	"context"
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

// Is implemented by approvers that support external resolution (e.g., WSApprover)
type Resolver interface {
	Resolve(reqID string, decision Decision)
}
