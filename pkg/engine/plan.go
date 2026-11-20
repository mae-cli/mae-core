package engine

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mae-cli/mae-core/pkg/agent"
	"github.com/mae-cli/mae-core/pkg/models"
	"github.com/mae-cli/mae-core/pkg/placement"
	"github.com/mae-cli/mae-core/pkg/task"
	"github.com/mae-cli/mae-core/pkg/tools"
)

var plannerRequirements = task.StepRequirements{
	TargetRole:    agent.RolePlanner,
	NeedsTools:    false,
	NeedsGPU:      false,
	PreferLight:   true,
	PreferCapable: false,
	// Category and NeedsThinking are left unset: thinking is used if the chosen
	// model supports it, but a machine without a thinking model must still plan.
}

const maxDepResultChars = 2000

// ─── Planning ─────────────────────────────────────────────────────────────────

// Asks the planner for a validated step list, retrying once with the error.
func (e *Engine) plan(ctx context.Context, parentID, goal string, fwd func(r *task.Chunk)) ([]planStepSpec, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute) // cold load of a big model + thinking
	defer cancel()

	p := e.pickPlanner()
	if p.Reason != placement.PlacementOK {
		err := fmt.Errorf("no planner placement (reason=%v)", p.Reason)
		e.failPhase(parentID, phaseSpec{Name: "plan#1", Input: goal}, err)
		return nil, err
	}
	think := false
	if p.Node.Snapshot != nil {
		think = supportsThinking(p.Node, p.ModelName)
	}
	log.Printf("planner: model=%s node=%s think=%v", p.ModelName, p.Node.ID, think)

	lim := e.planLimits()
	prevErr := ""
	for attempt := 1; attempt <= 2; attempt++ {
		start := time.Now()
		ph := phaseSpec{
			Name:  fmt.Sprintf("plan#%d", attempt),
			Input: goal, // the raw goal, not the long planner prompt
			Node:  p.Node,
			Model: p.ModelName,
		}

		hint := ""
		if servers := e.mcpServerNames(); len(servers) > 0 {
			hint = "\n\nExternal tool servers (" + strings.Join(servers, ", ") +
				") are reachable from any step that includes find_tools. " +
				"Prefer built-in tools; add find_tools only when no built-in fits."
		}
		raw, err := e.runOneShot(ctx, parentID, ph, &task.Spec{
			ID:         fmt.Sprintf("%s-plan%d", parentID, attempt),
			Goal:       buildPlannerRequest(goal, lim, prevErr) + hint,
			Model:      p.ModelName,
			Type:       task.TypePlan,
			TargetRole: agent.RolePlanner,
			ToolScope:  tools.ToolScopeNone,
			Format:     plannerSchema(lim),
			Think:      false,
		}, fwd)
		if err != nil {
			return nil, err
		}
		steps, perr := parsePlan(raw, lim)
		if perr == nil {
			log.Printf("planner: attempt %d ok in %s", attempt, time.Since(start).Round(time.Millisecond))
			return steps, nil
		}
		log.Printf("planner: attempt %d rejected: %v (raw=%q)", attempt, perr, raw)
		// The phase itself completed (the model answered), but the plan was invalid.
		// Record that as its own failed marker so the UI shows why a retry happened.
		rej := ph
		rej.Name += " rejected"
		e.failPhase(parentID, rej, perr)
		prevErr = perr.Error()
	}
	return nil, fmt.Errorf("planner failed after retry: %s", prevErr)
}

// Tries the planner profile, then relaxes to any chat-capable model.
func (e *Engine) pickPlanner() placement.Result {
	p := e.nodes.PickWorkerForStep(plannerRequirements)
	if p.Reason == placement.PlacementOK {
		return p
	}
	relaxed := plannerRequirements
	relaxed.TargetRole = agent.RoleChat // SupportsRole(planner) needs tools or thinking
	relaxed.NeedsGPU = false
	log.Printf("planner: no strict placement (reason=%v), relaxing", p.Reason)
	return e.nodes.PickWorkerForStep(relaxed)
}

// Constraints a plan must satisfy: step count, allowed roles and allowed tools.
func (e *Engine) planLimits() planLimits {
	allowed := map[string]bool{tools.NameFindTools: true}
	for _, t := range agent.CoderTools {
		allowed[t] = true
	}
	return planLimits{
		MaxSteps: 6,
		Roles:    map[string]bool{agent.RoleChat: true, agent.RoleCoder: true},
		Tools:    allowed,
	}
}

// Every distinct tool advertised by any worker, sorted by name.
func (e *Engine) mcpCatalog() []tools.ToolInfo {
	seen := map[string]bool{}
	var out []tools.ToolInfo
	for _, w := range e.nodes.ListWorkers() {
		if w == nil || w.Snapshot == nil {
			continue
		}
		for _, t := range w.Snapshot.Tools {
			if !seen[t.Name] {
				seen[t.Name] = true
				out = append(out, t)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// ─── Plan execution ───────────────────────────────────────────────────────────

// Stores the plan, runs ready steps one at a time, and returns the
// last step's result and the node that produced it.
func (e *Engine) runPlan(ctx context.Context, convID, parentID, goal string, specs []planStepSpec, fwd func(r *task.Chunk)) (string, string, error) {
	planID := parentID + "-plan"

	wsKey := convID // all steps in a plan share one workspace
	if wsKey == "" {
		wsKey = parentID
	}

	steps := make([]models.PlanStep, len(specs))
	byID := make(map[string]models.PlanStep, len(specs))
	order := make([]string, len(specs))
	for i, sp := range specs {
		steps[i] = models.PlanStep{
			ID: sp.ID, PlanID: planID, Goal: sp.Goal, Role: sp.Role,
			AllowedTools: sp.Tools, DependsOn: sp.DependsOn, Status: models.StepPending,
		}
		byID[sp.ID] = steps[i]
		order[i] = sp.ID
	}
	lastID := order[len(order)-1]

	if err := e.store.CreatePlan(ctx, models.Plan{
		ID:             planID,
		ConversationID: convID,
		Goal:           goal,
	}, steps); err != nil {
		return "", "", fmt.Errorf("save plan: %w", err)
	}
	_ = e.store.SetPlanStatus(ctx, planID, "running", "")

	lastNode := ""
	for {
		if err := ctx.Err(); err != nil {
			bg := context.Background() // ctx is dead, so store writes need a fresh one
			for _, id := range order {
				if byID[id].Status == models.StepPending {
					_ = e.store.MarkStepSkipped(bg, planID, id)
				}
			}
			_ = e.store.SetPlanStatus(bg, planID, "cancelled", err.Error())
			return "", lastNode, err
		}

		// Find the next ready step, skipping any whose dependencies failed.
		var next *models.PlanStep
		for _, id := range order {
			st := byID[id]
			if st.Status != models.StepPending {
				continue
			}
			ready, skip := true, false
			for _, d := range st.DependsOn {
				switch byID[d].Status {
				case models.StepDone:
				case models.StepFailed, models.StepSkipped:
					skip = true
				default:
					ready = false
				}
			}
			if skip {
				st.Status = models.StepSkipped
				byID[id] = st
				_ = e.store.MarkStepSkipped(ctx, planID, id)
				e.markPhase(parentID, phaseSpec{Name: "step:" + id}, task.StatusSkipped)
				continue
			}
			if ready && next == nil {
				c := st
				next = &c
			}
		}
		if next == nil {
			break
		}

		st := *next
		prompt := stepPrompt(st, byID)

		var stepErr error
		var res, model, node string
		for attempt := 1; attempt <= 2; attempt++ {
			p := prompt
			if attempt > 1 && stepErr != nil {
				p += "\n\nYour previous attempt failed: " + clipText(stepErr.Error(), 500) +
					"\nUse a different approach, or report the failure plainly."
			}

			var err error
			res, model, node, err = e.runStep(ctx, st, p, parentID, wsKey, attempt, fwd, st.ID == lastID)
			stepErr = err

			if err == nil {
				break // success: nothing below may run
			}

			if ctx.Err() != nil { // cancelled: no retry, no retract
				_ = e.store.MarkStepFailed(context.Background(), planID, st.ID, models.StepFailed, "cancelled")
				break
			}

			log.Printf("plan %s: step %s failed: %v", planID, st.ID, err)

			if st.ID == lastID && fwd != nil {
				fwd(&task.Chunk{Type: task.ChunkRetract}) // failed attempt may have streamed
			}

			failStatus := models.StepPending
			if attempt == 2 {
				failStatus = models.StepFailed
			}
			_ = e.store.MarkStepFailed(ctx, planID, st.ID, failStatus, err.Error())
		}

		if stepErr != nil {
			st.Status, st.Error = models.StepFailed, stepErr.Error()
			byID[st.ID] = st
			continue
		}

		_ = e.store.MarkStepDone(ctx, planID, st.ID, res)
		st.Status, st.Result, st.Model, st.NodeID = models.StepDone, res, model, node
		byID[st.ID] = st
		lastNode = node
		log.Printf("plan %s: step %s done", planID, st.ID)
	}

	bg := context.Background()
	if last := byID[lastID]; last.Status == models.StepDone {
		_ = e.store.SetPlanStatus(bg, planID, "done", "")
		return last.Result, lastNode, nil
	}

	reason := "the final step failed or was skipped"
	for _, id := range order {
		if st := byID[id]; st.Status == models.StepFailed && st.Error != "" {
			reason = fmt.Sprintf("step %s failed: %s", id, clipText(st.Error, 300))
			break
		}
	}
	_ = e.store.SetPlanStatus(bg, planID, "failed", reason)
	return "", lastNode, fmt.Errorf("plan did not complete: %s", reason)
}

// Places and runs one step. It records the placement in the store.
func (e *Engine) runStep(ctx context.Context, st models.PlanStep, prompt, parentID, wsKey string, attempt int, fwd func(r *task.Chunk), streamTokens bool) (result, model, nodeID string, err error) {
	name := fmt.Sprintf("step:%s#%d", st.ID, attempt)

	req := stepRequirements(st)
	p := e.nodes.PickWorkerForStep(req)
	if p.Reason != placement.PlacementOK { // relax the role: any chat-capable model
		req.TargetRole = agent.RoleChat
		p = e.nodes.PickWorkerForStep(req)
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

// Sends a task to a node and returns the final answer text.
func (e *Engine) runOneShot(ctx context.Context, parentID string, ph phaseSpec, t *task.Spec, fwd func(*task.Chunk)) (string, error) {
	rs, cancel, err := e.open(ctx, ph.Node, t)
	defer cancel()
	if err != nil {
		e.failPhase(parentID, ph, err)
		return "", err
	}
	return e.consume(parentID, ph, rs, fwd)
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

// TODO: Consider merging?
// Cuts s to n bytes and marks the cut.
func clipText(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "\n…[truncated]"
}

// Cuts s to n runes and marks the cut.
func clipRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n]) + "…"
}
