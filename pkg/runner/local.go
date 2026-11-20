package runner

import (
	"context"
	"log"
	"sync"

	"github.com/mae-cli/mae-core/pkg/agent"
	"github.com/mae-cli/mae-core/pkg/node"
	"github.com/mae-cli/mae-core/pkg/ollama"
	"github.com/mae-cli/mae-core/pkg/task"
)

type localRunner struct {
	nodeID       string
	cfg          node.NodeConfig
	toolSet      *node.ToolSet
	approvers    *task.ApproverRegistry
	ollamaClient *ollama.Client
	cancels      sync.Map
}

type ctxStream struct {
	ctx context.Context
	task.TaskStream
}

func NewLocalRunner(
	nodeID string,
	cfg node.NodeConfig,
	ollamaClient *ollama.Client,
	approvers *task.ApproverRegistry,
	toolSet *node.ToolSet,
) *localRunner {
	return &localRunner{
		nodeID:       nodeID,
		cfg:          cfg,
		toolSet:      toolSet,
		approvers:    approvers,
		ollamaClient: ollamaClient,
	}
}

// Returns the runner/node identifier ("local" for mae-core).
func (r *localRunner) ID() string {
	return r.nodeID
}

func (s ctxStream) Context() context.Context { return s.ctx }

// Runs the agent loop locally and streams results into the TaskStream.
func (r *localRunner) ExecuteTask(ctx context.Context, t *task.Spec, stream task.TaskStream) error {
	ctx, cancel := context.WithCancel(ctx)
	r.cancels.Store(t.ID, cancel)
	defer func() { r.cancels.Delete(t.ID); cancel() }()
	stream = ctxStream{ctx: ctx, TaskStream: stream}

	log.Printf("localRunner [%s]: executing task %s (type=%v, model=%s)", r.nodeID, t.ID, t.Type, t.Model)
	var approver agent.Approver = agent.DenyApprover{}

	if r.approvers != nil {
		if a, ok := r.approvers.Get(t.ID); ok && a != nil {
			approver = a
		}
	}
	snap := r.toolSet.Snapshot()
	log.Printf("task %s scope=%v allowed=%d mcp_tools=%d", t.ID, t.ToolScope, len(t.AllowedTools), len(snap.Tools))
	return task.Execute(t, stream, r.cfg, r.nodeID, r.ollamaClient, approver, snap.Tools)
}

func (r *localRunner) StopTask(ctx context.Context, taskID string) error {
	if c, ok := r.cancels.Load(taskID); ok {
		c.(context.CancelFunc)()
	}
	return nil
}

func (r *localRunner) Health(ctx context.Context) (*node.NodeHealth, error) {
	return &node.NodeHealth{NodeID: r.nodeID, Status: node.HealthHealthy}, nil
}
