package manager

import (
	"context"

	"github.com/mae-cli/mae-core/pkg/agent"
	"github.com/mae-cli/mae-core/pkg/task"
)

// What a transport must provide to receive results.
type TaskStream interface {
	Send(*task.Chunk) error
	Context() context.Context
}

// Runs a task through the full pipeline (classify, place, dispatch).
func (m *Manager) RunTask(ctx context.Context, t *task.Spec, s TaskStream) error {
	select {
	case <-m.ready:
	case <-ctx.Done():
		return ctx.Err()
	}
	return m.srv.Run(ctx, t, s)
}

// Asks the user's approver for a decision on a tool call.
func (m *Manager) ResolveApproval(ctx context.Context, taskID string, r agent.ApprovalRequest) (agent.Decision, error) {
	select {
	case <-m.ready:
	case <-ctx.Done():
		return agent.Rejected, ctx.Err()
	}
	return m.srv.ResolveApproval(ctx, taskID, r)
}
