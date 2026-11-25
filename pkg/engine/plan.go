package engine

import (
	"context"
	"fmt"
	"log"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/mae-cli/mae-core/pkg/agent"
	"github.com/mae-cli/mae-core/pkg/models"
	"github.com/mae-cli/mae-core/pkg/placement"
	"github.com/mae-cli/mae-core/pkg/task"
	"github.com/mae-cli/mae-core/pkg/tools"
)

var plannerRequirements = task.StepRequirements{
	TargetRole: agent.RolePlanner,
	NeedsTools: false,
	NeedsGPU:   false,
	// The plan drives every later step, so use the strongest model that
	// fits — not the lightest. Thinking still follows planner_think/auto.
	PreferCapable: true,
	PreferLight:   false,
	// Category and NeedsThinking are left unset: thinking is used if the chosen
	// model supports it, but a machine without a thinking model must still plan.
}

const maxDepResultChars = 2000

// maxParallelPlanSteps caps how many independent plan steps run at once.
const maxParallelPlanSteps = 4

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
	think := resolvePlannerThink(e.cfg.PlannerThink, p.Node, p.ModelName)
	budget := e.cfg.ThinkBudget
	log.Printf("planner: model=%s node=%s think=%v think_budget=%d", p.ModelName, p.Node.ID, think, budget)

	lim := e.planLimits()
	prevErr := ""
	for attempt := 1; attempt <= 2; attempt++ {
		start := time.Now()

		hint := ""
		if servers := e.mcpServerNames(); len(servers) > 0 {
			hint = "\n\nExternal tool servers (" + strings.Join(servers, ", ") +
				") are reachable from any step that includes find_tools. " +
				"Prefer built-in tools; add find_tools only when no built-in fits."
		}

		ph := phaseSpec{
			Name:  fmt.Sprintf("plan#%d", attempt),
			Input: goal, // the raw goal, not the long planner prompt
			Node:  p.Node,
			Model: p.ModelName,
		}

		ts := task.Spec{
			ID:          fmt.Sprintf("%s-plan%d", parentID, attempt),
			Goal:        buildPlannerRequest(goal, lim, prevErr) + hint,
			Model:       p.ModelName,
			Type:        task.TypePlan,
			TargetRole:  agent.RolePlanner,
			ToolScope:   tools.ToolScopeNone,
			Format:      plannerSchema(lim),
			Think:       think,
			ThinkBudget: budget,
		}

		raw, err := e.runOneShot(ctx, parentID, ph, &ts, fwd)
		if err != nil {
			// The chunk wire carries errors as strings, so match the sentinel
			// text: on a thinking-budget overrun, retry once with think off.
			if think && strings.Contains(err.Error(), agent.ErrThinkBudget.Error()) {
				log.Printf("planner: attempt %d hit the thinking budget; retrying with think off", attempt)
				think = false
				prevErr = agent.ErrThinkBudget.Error()
				continue
			}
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

// Constraints a plan must satisfy: step count and allowed roles.
// Tools are not planned; each step's tools are derived from its role.
func (e *Engine) planLimits() planLimits {
	return planLimits{
		MaxSteps: 6,
		Roles:    map[string]bool{agent.RoleChat: true, agent.RoleCoder: true},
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

// gatherReady splits pending steps into ready (all deps done) and skipped
// (some dep failed or was skipped) IDs, preserving plan order.
func gatherReady(order []string, byID map[string]models.PlanStep) (ready, skipped []string) {
	for _, id := range order {
		st := byID[id]
		if st.Status != models.StepPending {
			continue
		}
		blocked, skip := false, false
		for _, d := range st.DependsOn {
			switch byID[d].Status {
			case models.StepDone:
			case models.StepFailed, models.StepSkipped:
				skip = true
			default:
				blocked = true
			}
		}
		switch {
		case skip:
			skipped = append(skipped, id)
		case !blocked:
			ready = append(ready, id)
		}
	}
	return ready, skipped
}

// Stores the plan, runs ready steps (independent ones concurrently, capped at
// maxParallelPlanSteps; dependent ones still in order), and returns the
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
			AllowedTools: agent.ToolsForRole(sp.Role), DependsOn: sp.DependsOn, Status: models.StepPending,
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

		// Gather every ready step, skipping any whose dependencies failed.
		// Independent steps run concurrently below; dependent ones wait.
		ready, skipped := gatherReady(order, byID)
		for _, id := range skipped {
			st := byID[id]
			st.Status = models.StepSkipped
			byID[id] = st
			_ = e.store.MarkStepSkipped(ctx, planID, id)
			e.markPhase(parentID, phaseSpec{Name: "step:" + id}, task.StatusSkipped)
		}
		if len(ready) == 0 {
			break
		}

		// fwd is shared by all parallel steps; serialize it so the stream
		// (local pipe today, gRPC in mae-cluster) never sees concurrent Sends.
		var fwdMu sync.Mutex
		safeFwd := func(c *task.Chunk) {
			if fwd == nil {
				return
			}
			fwdMu.Lock()
			defer fwdMu.Unlock()
			fwd(c)
		}

		// Prompts are built up front: byID is only mutated after wg.Wait.
		type stepJob struct {
			st     models.PlanStep
			prompt string
		}
		jobs := make([]stepJob, len(ready))
		for i, id := range ready {
			jobs[i] = stepJob{st: byID[id], prompt: stepPrompt(byID[id], byID)}
		}

		type stepOutcome struct {
			id               string
			res, model, node string
			err              error
		}
		outcomes := make([]stepOutcome, len(jobs))
		sem := make(chan struct{}, maxParallelPlanSteps)
		var wg sync.WaitGroup
		for i, j := range jobs {
			wg.Add(1)
			go func(i int, j stepJob) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()

				st := j.st
				var stepErr error
				var res, model, node string
				for attempt := 1; attempt <= 2; attempt++ {
					p := j.prompt
					if attempt > 1 && stepErr != nil {
						p += "\n\nYour previous attempt failed: " + clipText(stepErr.Error(), 500) +
							"\nUse a different approach, or report the failure plainly."
					}

					var err error
					res, model, node, err = e.runStep(ctx, st, p, parentID, wsKey, attempt, safeFwd, st.ID == lastID)
					stepErr = err

					if err == nil {
						break // success: nothing below may run
					}

					if ctx.Err() != nil { // cancelled: no retry, no retract
						_ = e.store.MarkStepFailed(context.Background(), planID, st.ID, models.StepFailed, "cancelled")
						break
					}

					log.Printf("plan %s: step %s failed: %v", planID, st.ID, err)

					if st.ID == lastID {
						safeFwd(&task.Chunk{Type: task.ChunkRetract}) // failed attempt may have streamed
					}

					failStatus := models.StepPending
					if attempt == 2 {
						failStatus = models.StepFailed
					}
					_ = e.store.MarkStepFailed(ctx, planID, st.ID, failStatus, err.Error())
				}
				outcomes[i] = stepOutcome{id: st.ID, res: res, model: model, node: node, err: stepErr}
			}(i, j)
		}
		wg.Wait()

		for _, o := range outcomes {
			st := byID[o.id]
			if o.err != nil {
				st.Status, st.Error = models.StepFailed, o.err.Error()
				byID[o.id] = st
				continue
			}
			_ = e.store.MarkStepDone(ctx, planID, o.id, o.res)
			st.Status, st.Result, st.Model, st.NodeID = models.StepDone, o.res, o.model, o.node
			byID[o.id] = st
			lastNode = o.node
			log.Printf("plan %s: step %s done", planID, o.id)
		}
	}

	bg := context.Background()
	result, status, err := finalPlanResult(byID, order, lastID)
	_ = e.store.SetPlanStatus(bg, planID, status, errString(err))
	return result, lastNode, err
}

func errString(err error) string {
	if err != nil {
		return err.Error()
	}
	return ""
}

// finalPlanResult decides what the user gets when a plan ends — outcome over
// process: the final step's result on success; if the final step failed or
// was skipped, the last completed step's result with a caveat (plan status
// "partial"); an error only when no step produced anything.
func finalPlanResult(byID map[string]models.PlanStep, order []string, lastID string) (result, status string, err error) {
	if last := byID[lastID]; last.Status == models.StepDone {
		return last.Result, "done", nil
	}

	reason := "the final step failed or was skipped"
	for _, id := range order {
		if st := byID[id]; st.Status == models.StepFailed && st.Error != "" {
			reason = fmt.Sprintf("step %s failed: %s", id, clipText(st.Error, 300))
			break
		}
	}

	for i := len(order) - 1; i >= 0; i-- {
		if st := byID[order[i]]; st.Status == models.StepDone && strings.TrimSpace(st.Result) != "" {
			return fmt.Sprintf("(plan incomplete: %s — showing the last completed step's result)\n\n%s", reason, st.Result), "partial", nil
		}
	}
	return "", "failed", fmt.Errorf("plan did not complete: %s", reason)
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
