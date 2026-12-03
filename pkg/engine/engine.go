package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"sync"
	"time"

	"github.com/mae-cli/mae-core/pkg/agent"
	"github.com/mae-cli/mae-core/pkg/dispatch"
	"github.com/mae-cli/mae-core/pkg/models"
	"github.com/mae-cli/mae-core/pkg/node"
	"github.com/mae-cli/mae-core/pkg/ollama"
	"github.com/mae-cli/mae-core/pkg/placement"
	"github.com/mae-cli/mae-core/pkg/runner"
	"github.com/mae-cli/mae-core/pkg/store"
	"github.com/mae-cli/mae-core/pkg/task"
	"github.com/mae-cli/mae-core/pkg/tools"
)

type Engine struct {
	cfg         node.NodeConfig
	approvers   *task.ApproverRegistry
	nodes       dispatch.NodeSet
	store       *store.Store
	stepParents sync.Map // plan step task id -> user-facing parent task id (for approvals)
	registry    *task.TaskRegistry
	runner      Runner
	Remote      dispatch.RemoteOpener

	// Scheduler queue: placementWake is signalled whenever any task finishes
	// (memory/load may have changed); placementRetry is the fallback re-probe
	// interval while a placement is queued.
	placementWake  chan struct{}
	placementRetry time.Duration
}

// is how often a queued placement re-probes. Telemetry
// itself is refreshed on demand inside PickWorkerForStep (TTL-bounded).
const placementRetryInterval = 15 * time.Second

// Wakes any queued placement (non-blocking).
func (e *Engine) notifyPlacement() {
	select {
	case e.placementWake <- struct{}{}:
	default:
	}
}

// Retries placement until it succeeds, the failure is permanent, or
// ctx is cancelled. Transient reasons (NoFitMemory, NoNodesOnline) mean "not
// right now": the task waits — woken when any running task finishes, or every
// placementRetry — instead of failing. notify, if set, reports the queueing.
func (e *Engine) pickQueued(ctx context.Context, req task.StepRequirements, notify func(string), what string) (placement.Result, error) {
	first := true
	for {
		p := e.nodes.PickWorkerForStep(req)
		if p.Reason == placement.PlacementOK || !p.Reason.Transient() {
			return p, nil
		}
		if first && notify != nil {
			notify(fmt.Sprintf("queued: %s — waiting for capacity", p.Reason.Message()))
		}
		first = false
		log.Printf("placement: %s queued (reason=%v); waiting", what, p.Reason)
		select {
		case <-ctx.Done():
			return p, ctx.Err()
		case <-e.placementWake:
		case <-time.After(e.placementRetry):
		}
	}
}

func NewEngine(
	r runner.Runner,
	cfg node.NodeConfig,
	approvers *task.ApproverRegistry,
	nodes dispatch.NodeSet,
	st *store.Store,
	reg *task.TaskRegistry,
) *Engine {
	e := &Engine{
		runner:         r,
		cfg:            cfg,
		approvers:      approvers,
		nodes:          nodes,
		store:          st,
		registry:       reg,
		placementWake:  make(chan struct{}, 1),
		placementRetry: placementRetryInterval,
	}
	// If the node set reports roster changes (e.g. a worker just registered),
	// wake queued placements immediately instead of waiting for the retry timer.
	if nc, ok := nodes.(dispatch.NodesChangeNotifier); ok {
		nc.OnNodesChanged(e.notifyPlacement)
	}
	return e
}

// Executes a task end to end. It is transport-agnostic: the api layer
// can call it through the in-process pipe, or via gRPC through the wrapper.
func (e *Engine) Run(ctx context.Context, t *task.Spec, stream task.TaskStream) error {
	// Classification & requirements
	class := e.classify(ctx, t.ID, t.Goal, loadOnly(e.forwarder(t.ID, stream)))
	log.Printf("task %s classified: category=%s multi_step=%v", t.ID, class.Category, class.MultiStep)
	_ = stream.Send(&task.Chunk{Type: task.ChunkStatus, TaskID: t.ID,
		Content: fmt.Sprintf("classified: %s (multi_step=%v)", class.Category, class.MultiStep)})

	if class.MultiStep {
		if e.submitPlanned(t, stream, t.Goal) {
			return nil
		}
		log.Printf("task %s: planning failed, falling back to direct execution", t.ID)
	}

	// Placement
	wr := task.RequirementsFor(class)
	wr = preferCapableForMCP(wr, e.mcpServerNames())
	p := e.nodes.PickWorkerForStep(wr)
	if p.Reason != placement.PlacementOK && class.Category != task.DefaultClassification.Category {
		log.Printf("task %s: no placement for %s (reason=%v), trying default", t.ID, class.Category, p.Reason)
		wr = task.RequirementsFor(task.DefaultClassification)
		p = e.nodes.PickWorkerForStep(wr)
	}
	if p.Reason != placement.PlacementOK || p.Node == nil || p.Node.Snapshot == nil {
		if p.Reason.Transient() { // not right now: queue instead of failing
			notify := func(s string) {
				_ = stream.Send(&task.Chunk{Type: task.ChunkStatus, TaskID: t.ID, Content: s})
			}
			qp, qerr := e.pickQueued(ctx, wr, notify, "task "+t.ID)
			if qerr != nil {
				return qerr
			}
			p = qp
		}
		if p.Reason != placement.PlacementOK || p.Node == nil || p.Node.Snapshot == nil {
			return fmt.Errorf("%w: %v", task.ErrNoPlacement, p.Reason)
		}
	}
	worker := p.Node
	snap := worker.Snapshot

	// An explicit model wins if the chosen node has it.
	if t.Model == "" || findModel(snap, t.Model) == nil {
		t.Model = p.ModelName
	}
	t.TargetRole = wr.TargetRole
	t.Category = string(wr.Category)
	t.StreamTokens = true
	t.Think = supportsThinking(p.Node, t.Model)
	t.WorkspaceKey = t.ChatID
	if t.WorkspaceKey == "" {
		t.WorkspaceKey = t.ID
	}

	// Tool scope: built-ins by category. MCP tools stay hidden until the model
	// unlocks them through find_tools.
	switch {
	case !wr.NeedsTools || len(wr.AllowedTools) == 0:
		t.ToolScope, t.AllowedTools = tools.ToolScopeNone, nil
	case len(wr.AllowedTools) == 1 && wr.AllowedTools[0] == "*":
		// "*" would also expand to every MCP tool, so list built-ins explicitly.
		t.ToolScope = tools.ToolScopeScoped
		t.AllowedTools = tools.BuiltinNames(snap.ToolNames)
	default:
		t.ToolScope = tools.ToolScopeScoped
		t.AllowedTools = append(append([]string(nil), wr.AllowedTools...), "find_tools")
	}
	t.MCPServers = tools.MCPServers(snap.ToolNames)
	log.Printf("task %s: scope=%d offered=%d mcp_servers=%v", t.ID, t.ToolScope, len(t.AllowedTools), t.MCPServers)
	_ = stream.Send(&task.Chunk{Type: task.ChunkStatus, TaskID: t.ID, NodeID: worker.ID, Model: t.Model,
		Content: fmt.Sprintf("placed: node=%s model=%s; tools: %d offered (scope=%d), mcp servers: %v",
			worker.ID, t.Model, len(t.AllowedTools), t.ToolScope, t.MCPServers)})

	// History
	if t.ChatID != "" {
		if _, err := e.store.GetConversation(ctx, t.ChatID); err != nil {
			return fmt.Errorf("%w: %v", task.ErrNotFound, err)
		}
		msgs, err := e.store.GetRecentMessages(ctx, t.ChatID, 200)
		if err != nil {
			return fmt.Errorf("%w: %v", task.ErrHistoryLoad, err)
		}
		// Cap history by estimated tokens so it fits the chosen model's
		// context window (num_ctx); the store's turn limit is just a ceiling.
		t.History = fitHistory(toHistory(msgs), historyBudget(findModel(snap, t.Model)))
	}

	// Dispatch: local and remote both go through consume, so the registry
	// sees phases, thinking, model loads and output for either.
	run := func(w *node.Node, model string) (string, error) {
		t.Model = model
		ph := phaseSpec{Name: "chat", Input: t.Goal, Node: w, Model: model}
		rs, cancel, err := e.open(ctx, w, t)
		if err != nil {
			cancel()
			e.failPhase(t.ID, ph, err)
			return "", err
		}
		defer cancel()
		return e.consume(t.ID, ph, rs, e.forwarder(t.ID, stream))
	}

	answer, err := run(worker, t.Model)
	if errors.Is(err, task.ErrModelLoad) {
		// The chosen model won't load (e.g. segfaults): retry once with a
		// lighter model instead of failing the task outright.
		relaxed := wr
		relaxed.PreferCapable, relaxed.PreferLight = false, true
		if p2 := e.nodes.PickWorkerForStep(relaxed); p2.Reason == placement.PlacementOK &&
			p2.Node != nil && p2.Node.Snapshot != nil && p2.ModelName != t.Model {
			log.Printf("task %s: model %s failed to load, falling back to %s", t.ID, t.Model, p2.ModelName)
			_ = stream.Send(&task.Chunk{Type: task.ChunkStatus, TaskID: t.ID, NodeID: p2.Node.ID,
				Content: fmt.Sprintf("model %s failed to load, falling back to %s", t.Model, p2.ModelName)})
			worker = p2.Node
			answer, err = run(worker, p2.ModelName)
		}
	}
	if err != nil {
		return stream.Send(&task.Chunk{Error: err.Error(), Done: true, NodeID: worker.ID, TaskID: t.ID})
	}
	return stream.Send(&task.Chunk{
		Type: task.ChunkAnswer, Content: answer, Done: true,
		NodeID: worker.ID, Model: t.Model, TaskID: t.ID,
	})
}

// Plans the goal and runs it. It returns false only when
// planning itself failed, so the caller can fall back to the normal chat path.
// Once a plan has started running, errors are sent to the user and it returns true.
func (e *Engine) submitPlanned(t *task.Spec, stream task.TaskStream, goal string) bool {
	ctx := stream.Context()

	fwd := func(r *task.Chunk) {
		if r == nil {
			return
		}
		r.TaskID, r.Done = t.ID, false
		_ = stream.Send(r)
	}
	steps, err := e.plan(ctx, t.ID, goal, fwd)
	if err != nil {
		log.Printf("task %s plan failed: %v", t.ID, err)
		return false // nothing sent yet, so chat can still answer
	}
	if len(steps) < 2 {
		log.Printf("task %s: plan has %d step(s), running directly", t.ID, len(steps))
		return false
	}
	log.Printf("task %s plan: %d steps", t.ID, len(steps))
	_ = stream.Send(&task.Chunk{Type: task.ChunkStatus, TaskID: t.ID,
		Content: fmt.Sprintf("plan: %d steps", len(steps))})

	result, node, err := e.runPlan(ctx, t.ChatID, t.ID, goal, steps, fwd)
	if err != nil {
		log.Printf("task %s plan run failed: %v", t.ID, err)
		_ = stream.Send(&task.Chunk{Error: err.Error(), Done: true, NodeID: node, TaskID: t.ID})
		return true
	}

	_ = stream.Send(&task.Chunk{
		Type:    task.ChunkAnswer,
		Content: result,
		Done:    true,
		NodeID:  node,
		TaskID:  t.ID,
	})
	return true
}

// Starts a task on a node and returns a stream to read results from.
// Local nodes run in-process through a pipe; remote nodes go over gRPC.
func (e *Engine) open(ctx context.Context, target *node.Node, t *task.Spec) (dispatch.RecvStream, context.CancelFunc, error) {
	if target.ID == e.runner.ID() {
		lctx, cancel := context.WithCancel(ctx)
		pipe := dispatch.NewLocalPipe(lctx)
		go func() {
			defer close(pipe.Ch)
			pipe.Err = e.runner.ExecuteTask(lctx, t, pipe)
		}()
		return pipe, cancel, nil
	}

	if e.Remote == nil {
		return nil, func() {}, fmt.Errorf("node %s is remote, but this build has no cluster support", target.ID)
	}
	st, err := e.Remote(ctx, target, t)
	if err != nil {
		return nil, func() {}, err
	}
	return st, func() {}, nil
}

// Finds the user's approver for a task (plan steps resolve to
// their parent task) and asks it for a decision.
func (e *Engine) ResolveApproval(ctx context.Context, taskID string, req agent.ApprovalRequest) (agent.Decision, error) {
	lookupID := taskID
	if parent, ok := e.stepParents.Load(taskID); ok {
		lookupID = parent.(string)
	}
	approver, ok := e.approvers.Get(lookupID)
	if !ok {
		return agent.Rejected, fmt.Errorf("no active session for task %s", taskID)
	}
	return approver.Approve(ctx, req)
}

// Tool discovery via find_tools is where small models fail, so tool-heavy
// categories (not plain chat) prefer the largest fitting model when MCP
// servers are reachable.
func preferCapableForMCP(wr task.StepRequirements, servers []string) task.StepRequirements {
	if wr.NeedsTools && len(servers) > 0 && wr.Category != agent.CategoryChat {
		wr.PreferCapable = true
		wr.PreferLight = false
	}
	return wr
}

// Returns the distinct MCP server prefixes across all workers.
func (e *Engine) mcpServerNames() []string {
	var names []string
	for _, t := range e.mcpCatalog() {
		names = append(names, t.Name)
	}
	return tools.MCPServers(names)
}

// ---- helpers ----

func findModel(info *node.Snapshot, name string) *node.ModelInfo {
	for _, m := range info.AvailableModels {
		if m.Name == name {
			return m
		}
	}
	return nil
}

func supportsThinking(n *node.Node, model string) bool {
	if n == nil || n.Snapshot == nil {
		return false
	}
	m := findModel(n.Snapshot, model)
	return m != nil && m.SupportsThinking
}

// Converts stored conversation messages (DB rows) into wire format
// for dispatching a Task to a node. Manager-side.
func toHistory(msgs []models.Message) []ollama.ChatMessage {
	out := make([]ollama.ChatMessage, 0, len(msgs))
	for _, m := range msgs {
		out = append(out, ollama.ChatMessage{Role: m.Role, Content: m.Content})
	}
	return out
}

// Sends tool activity to the user's stream. It never sets Done:
// only SubmitTask/submitPlanned send the final chunk.
func (e *Engine) forwarder(taskID string, stream task.TaskStream) func(*task.Chunk) {
	return func(r *task.Chunk) {
		if r == nil {
			return
		}
		r.TaskID, r.Done = taskID, false
		_ = stream.Send(r)
	}
}

func (e *Engine) consume(parentID string, ph phaseSpec, stream dispatch.RecvStream, fwd func(*task.Chunk)) (string, error) {
	reg := e.registry
	nodeID := ph.NodeID()

	loads := map[string]string{}

	phase := reg.BeginStep(parentID, task.Step{
		Type: task.StepPhase, Name: ph.Name, Input: ph.Input, NodeID: nodeID, Model: ph.Model,
	})
	reg.Update(parentID, func(t *task.ActiveTask) {
		t.NodeID, t.Model = nodeID, ph.Model
		if t.Status == task.StatusPending {
			t.Status = task.StatusRunning
		}
	})

	var answer, gen, call, genStage string

	// A generating step starts as "processing" (prompt eval / context load).
	// It only moves to "thinking" or "answering" when real data arrives.
	newGen := func() string {
		genStage = "processing"
		return reg.BeginStep(parentID, task.Step{
			Type: task.StepGenerating, ParentID: phase, NodeID: nodeID, Model: ph.Model,
			Stage: "processing",
		})
	}
	setStage := func(st string) {
		if gen == "" || genStage == st {
			return
		}
		genStage = st
		reg.SetStepStage(parentID, gen, st)
	}
	end := func(id string, err error) {
		if id == "" {
			return
		}
		reg.EndStep(parentID, id, func(st *task.Step) {
			if err == nil {
				return
			}
			if errors.Is(err, context.Canceled) {
				st.Status = task.StatusCancelled
				return
			}
			st.Status, st.Error = task.StatusFailed, err.Error()
		})
	}

	finish := func(err error) (string, error) {
		e.notifyPlacement() // a finished task may have freed memory/load
		end(gen, err)
		end(call, err)
		for model, id := range loads {
			end(id, errors.New("task ended during model load"))
			delete(loads, model)
		}
		if err == nil && answer != "" {
			out := reg.BeginStep(parentID, task.Step{
				Type: task.StepOutput, ParentID: phase, NodeID: nodeID, Model: ph.Model, Output: answer,
			})
			reg.EndStep(parentID, out, nil)
		}
		end(phase, err)
		return answer, err
	}

	gen = newGen()

	for {
		res, err := stream.Recv()
		if err == io.EOF {
			return finish(nil)
		}
		if err != nil {
			return finish(fmt.Errorf("stream: %w", err))
		}
		if res.Error != "" {
			return finish(fmt.Errorf("worker: %s", res.Error))
		}

		switch res.Type {
		case task.ChunkToolCall:
			end(gen, nil)
			gen = ""
			call = reg.BeginStep(parentID, task.Step{
				Type: task.StepToolCall, ParentID: phase, Name: res.Skill,
				Input: res.Content, NodeID: nodeID, Model: ph.Model,
			})
			if fwd != nil {
				fwd(res)
			}

		case task.ChunkToolResult:
			reg.EndStep(parentID, call, func(st *task.Step) {
				if reason, failed := agent.ParseToolError(res.Content); failed {
					st.Status, st.Error = task.StatusFailed, reason
				} else {
					st.Output = res.Content
				}
			})
			call = ""
			gen = newGen()
			if fwd != nil {
				fwd(res)
			}

		case task.ChunkStepStart, task.ChunkStepEnd:
			// sandbox setup events (image pull, container start) — forward
			// so the CLI can show them instead of looking stuck
			if fwd != nil {
				fwd(res)
			}

		case task.ChunkAnswer:
			end(gen, nil)
			gen = ""
			if res.Content != "" {
				answer = res.Content // complete answer, not a delta; duplicates must not concatenate
			}

		case task.ChunkModelLoadStart:
			if gen != "" {
				reg.EndStep(parentID, gen, func(st *task.Step) { st.Status = task.StatusSkipped })
				gen = ""
			}
			if _, open := loads[res.Model]; !open {
				loads[res.Model] = reg.BeginStep(parentID, task.Step{
					Type:      task.StepModelLoad,
					ParentID:  phase,
					Name:      res.Model,
					NodeID:    nodeID,
					Model:     res.Model,
					StartTime: time.Now().Add(-time.Duration(res.LoadElapsedMs) * time.Millisecond),
				})
			}
			if fwd != nil {
				fwd(res)
			}

		case task.ChunkModelLoadEnd:
			done := res.Done // read before fwd, which clears Done on the chunk
			if id, open := loads[res.Model]; open {
				delete(loads, res.Model)
				reg.EndStep(parentID, id, func(st *task.Step) {
					if res.LoadError != "" {
						st.Status, st.Error = task.StatusFailed, res.LoadError
					}
				})
			}
			if res.LoadError == "" && gen == "" {
				gen = newGen() // the real generating step starts now
			}
			if fwd != nil {
				fwd(res)
			}
			if done {
				return finish(nil)
			}

		case task.ChunkToken, task.ChunkRetract:
			if fwd != nil {
				fwd(res)
			}

		case task.ChunkThinking:
			if gen != "" {
				setStage("thinking") // first real reasoning delta, not just "model loaded"
				reg.AppendThinking(parentID, gen, res.Content)
			}

		case task.ChunkAnswerStart:
			setStage("answering")
		}
	}
}

// Wraps fwd so only model load start/end chunks pass through.
func loadOnly(fwd func(*task.Chunk)) func(*task.Chunk) {
	return func(c *task.Chunk) {
		if c != nil && (c.Type == task.ChunkModelLoadStart || c.Type == task.ChunkModelLoadEnd) {
			fwd(c)
		}
	}
}
