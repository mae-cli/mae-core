package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/mae-cli/mae-core/pkg/agent"
	"github.com/mae-cli/mae-core/pkg/models"
	"github.com/mae-cli/mae-core/pkg/placement"
	"github.com/mae-cli/mae-core/pkg/task"
	"github.com/mae-cli/mae-core/pkg/tools"
)

// Places and runs one step. It records the placement in the store.
func (e *Engine) runStep(ctx context.Context, st models.PlanStep, prompt, parentID, wsKey string, attempt int, fwd func(r *task.Chunk), streamTokens bool) (result, model, nodeID string, err error) {
	name := fmt.Sprintf("step:%s#%d", st.ID, attempt)

	req := stepRequirements(st)
	req.ContextTokens = uint64(e.cfg.NumCtx)
	p := e.nodes.PickWorkerForStep(req)
	if p.Reason != placement.PlacementOK { // relax the role: any chat-capable model
		req.TargetRole = agent.RoleChat
		p = e.nodes.PickWorkerForStep(req)
	}
	if p.Reason != placement.PlacementOK && p.Reason.Transient() {
		// Not right now: queue the step until capacity frees up.
		var notify func(string)
		if fwd != nil {
			notify = func(s string) { fwd(&task.Chunk{Type: task.ChunkStatus, Content: s}) }
		}
		qp, qerr := e.pickQueued(ctx, req, notify, "step "+st.ID)
		if qerr != nil {
			err = qerr
			e.failPhase(parentID, phaseSpec{Name: name, Input: st.Goal}, err)
			return "", "", "", err
		}
		p = qp
	}
	if p.Reason != placement.PlacementOK {
		err = fmt.Errorf("no placement (reason=%v)", p.Reason)
		e.failPhase(parentID, phaseSpec{Name: name, Input: st.Goal}, err)
		return "", "", "", err
	}
	_ = e.store.MarkStepRunning(ctx, st.PlanID, st.ID, p.ModelName, p.Node.ID)

	scope := tools.ToolScopeNone
	if len(st.AllowedTools) > 0 {
		scope = tools.ToolScopeScoped
	}
	needsPodman := false
	for _, t := range st.AllowedTools {
		if t == tools.NameRunCode {
			needsPodman = true
		}
	}

	taskID := st.PlanID + "-" + st.ID
	e.stepParents.Store(taskID, parentID)
	defer e.stepParents.Delete(taskID)

	if parentApprover, ok := e.approvers.Get(parentID); ok {
		e.approvers.Register(taskID, parentApprover)
		defer e.approvers.Remove(taskID)
	}

	var servers []string
	if p.Node.Snapshot != nil {
		servers = tools.MCPServers(p.Node.Snapshot.ToolNames)
	}

	out, err := e.runOneShot(ctx, parentID,
		phaseSpec{Name: name, Input: st.Goal, Node: p.Node, Model: p.ModelName},
		&task.Spec{
			ID:                    taskID,
			Goal:                  prompt,
			Model:                 p.ModelName,
			TargetRole:            st.Role,
			Type:                  task.TypeExecuteStep,
			WorkspaceKey:          wsKey,
			MCPServers:            servers,
			AllowedTools:          st.AllowedTools,
			ToolScope:             scope,
			RequiresCodeExecution: needsPodman,
			StreamTokens:          streamTokens,
			Think:                 supportsThinking(p.Node, p.ModelName),
		}, fwd)

	if err == nil && strings.TrimSpace(out) == "" {
		err = errors.New("step produced no answer")
	}
	return out, p.ModelName, p.Node.ID, err
}

// ─── Step helpers ─────────────────────────────────────────────────────────────

// Gives a step its own goal plus its dependencies' results.
// A step never sees the original request.
func stepPrompt(st models.PlanStep, byID map[string]models.PlanStep) string {
	var b strings.Builder
	if len(st.DependsOn) > 0 {
		b.WriteString("Results from previous steps:\n")
		for _, d := range st.DependsOn {
			fmt.Fprintf(&b, "[%s] %s\n\n", d, clipText(byID[d].Result, maxDepResultChars))
		}
	}
	b.WriteString("Your task: ")
	b.WriteString(st.Goal)
	return b.String()
}

// Derives placement requirements from a step's role and allowed tools.
func stepRequirements(st models.PlanStep) task.StepRequirements {
	req := task.StepRequirements{
		TargetRole:   st.Role,
		AllowedTools: st.AllowedTools,
		NeedsTools:   len(st.AllowedTools) > 0,
		// TODO: review
		PreferGPU:   false,
		PreferLight: true,
	}
	for _, n := range st.AllowedTools {
		if strings.Contains(n, "__") && !strings.ContainsAny(n, "*?[") {
			req.RequiredTools = append(req.RequiredTools, n)
		}
	}
	if st.Role == agent.RoleCoder {
		// TODO: review
		req.PreferCapable = true // strongest model that fits
	} else {
		// TODO: review
		req.PreferLight = true // read/list/summarise steps are fine on a small model
	}
	return req
}
