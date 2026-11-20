package task

import (
	"fmt"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	historyLimit     = 50
	maxThinkingBytes = 32 * 1024
)

type TaskRegistry struct {
	mu          sync.RWMutex
	tasks       map[string]*ActiveTask
	subscribers map[chan TaskEvent]struct{}
	history     []ActiveTask
}

func NewTaskRegistry() *TaskRegistry {
	return &TaskRegistry{
		tasks:       make(map[string]*ActiveTask),
		subscribers: make(map[chan TaskEvent]struct{}),
	}
}

// -----------------------------------------------------------------------------
// Create
// -----------------------------------------------------------------------------

func (r *TaskRegistry) Add(t *ActiveTask) {
	r.mu.Lock()
	taskCopy := t.slim() // fresh copy, Steps dropped
	r.tasks[t.ID] = &taskCopy
	evt := taskCopy.slim() // separate value for the event
	r.mu.Unlock()

	r.publish(TaskEvent{Type: TaskAdded, Task: evt})
}

// -----------------------------------------------------------------------------
// Read
// -----------------------------------------------------------------------------

// Get returns a full copy of a live task, including its steps.
func (r *TaskRegistry) Get(id string) (ActiveTask, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	t, ok := r.tasks[id]
	if !ok {
		return ActiveTask{}, false
	}
	return t.clone(), true
}

// Returns a slice of value copies to safeguard concurrent reads/writes.
// Still used for the periodic metrics/tasks broadcast and initial state.
func (r *TaskRegistry) All() []ActiveTask {
	r.mu.RLock()
	defer r.mu.RUnlock()

	out := make([]ActiveTask, 0, len(r.tasks))
	for _, t := range r.tasks {
		out = append(out, t.clone())
	}
	return out
}

func (r *TaskRegistry) AllSlim() []ActiveTask {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]ActiveTask, 0, len(r.tasks))
	for _, t := range r.tasks {
		out = append(out, t.slim())
	}
	return out
}

// Load = open phases per node, not parent tasks. Covers classify/plan, which
// previously had no node at all. Delete the old CountByNode in registry.go.
func (r *TaskRegistry) CountByNode() map[string]int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	counts := make(map[string]int)
	for _, t := range r.tasks {
		for i := range t.Steps {
			s := &t.Steps[i]
			if s.Type == StepPhase && s.Status == StatusRunning && s.NodeID != "" {
				counts[s.NodeID]++
			}
		}
	}
	return counts
}

func (r *TaskRegistry) History() []ActiveTask {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]ActiveTask, len(r.history))
	copy(out, r.history) // newest last
	return out
}

// -----------------------------------------------------------------------------
// Update
// -----------------------------------------------------------------------------

func (r *TaskRegistry) Update(id string, fn func(t *ActiveTask)) {
	r.mu.Lock()
	t, ok := r.tasks[id]
	var snapshot ActiveTask
	changed := false
	if ok {
		nodeID, model, status := t.NodeID, t.Model, t.Status
		fn(t)
		snapshot = t.slim()
		changed = t.NodeID != nodeID || t.Model != model || t.Status != status
	}
	r.mu.Unlock()

	if ok && changed {
		r.publish(TaskEvent{Type: TaskUpdated, Task: snapshot})
	}
}

// Adds streamed reasoning text to a step. It deliberately does
// not clone the task or emit TaskUpdated, so per-token traffic never triggers
// a full dashboard rebuild.
func (r *TaskRegistry) AppendThinking(taskID, stepID, delta string) {
	if delta == "" || stepID == "" {
		return
	}
	r.mu.Lock()
	t, ok := r.tasks[taskID]
	if !ok {
		r.mu.Unlock()
		return
	}
	found := false
	for i := range t.Steps {
		if t.Steps[i].ID != stepID {
			continue
		}
		s := t.Steps[i].Thinking + delta
		if len(s) > maxThinkingBytes {
			s = s[len(s)-maxThinkingBytes:]
			for len(s) > 0 && !utf8.RuneStart(s[0]) { // don't start mid-rune
				s = s[1:]
			}
		}
		t.Steps[i].Thinking = s
		found = true
		break
	}
	r.mu.Unlock()

	if found {
		r.publish(TaskEvent{
			Type:   TaskThinking,
			Task:   ActiveTask{ID: taskID},
			StepID: stepID,
			Delta:  delta,
		})
	}
}

// Records a stage transition on a generating step. It publishes a
// normal step event, which is fine because it happens at most twice per turn,
// not per token.
func (r *TaskRegistry) SetStepStage(taskID, stepID, stage string) {
	r.mu.Lock()
	t, ok := r.tasks[taskID]
	if !ok {
		r.mu.Unlock()
		return
	}
	var snap Step
	found := false
	for i := range t.Steps {
		if t.Steps[i].ID == stepID {
			t.Steps[i].Stage = stage
			snap = t.Steps[i]
			found = true
			break
		}
	}
	r.mu.Unlock()

	if found {
		r.publish(TaskEvent{Type: TaskStepEvent, Task: ActiveTask{ID: taskID}, Step: snap})
	}
}

// Appends a running step and publishes it. Returns "" if the task
// is gone or hit the step cap (EndStep on "" is a no-op).
func (r *TaskRegistry) BeginStep(taskID string, s Step) string {
	r.mu.Lock()
	t, ok := r.tasks[taskID]
	if !ok || len(t.Steps) >= maxStepsPerTask {
		r.mu.Unlock()
		return ""
	}
	t.stepSeq++
	s.ID = fmt.Sprintf("%s-s%d", taskID, t.stepSeq)
	if s.Status == "" {
		s.Status = StatusRunning
	}
	if s.StartTime.IsZero() {
		s.StartTime = time.Now()
	}
	s.clipText()
	t.Steps = append(t.Steps, s)
	t.StepCount = len(t.Steps)
	evt := TaskEvent{Type: TaskStepEvent, Task: t.slim(), Step: s}
	r.mu.Unlock()

	r.publish(evt)
	return s.ID
}

// Lets fn fill in output/error/status, stamps EndTime, and publishes.
// If fn leaves Status as running, it becomes completed.
func (r *TaskRegistry) EndStep(taskID, stepID string, fn func(s *Step)) {
	if stepID == "" {
		return
	}
	r.mu.Lock()
	t, ok := r.tasks[taskID]
	if !ok {
		r.mu.Unlock()
		return
	}
	var evt TaskEvent
	found := false
	for i := len(t.Steps) - 1; i >= 0; i-- {
		if t.Steps[i].ID != stepID {
			continue
		}
		s := &t.Steps[i]
		if fn != nil {
			fn(s)
		}
		if s.Status == StatusRunning || s.Status == "" {
			s.Status = StatusCompleted
		}
		now := time.Now()
		s.EndTime = &now
		s.clipText()
		evt = TaskEvent{Type: TaskStepEvent, Task: t.slim(), Step: *s}
		found = true
		break
	}
	r.mu.Unlock()
	if found {
		r.publish(evt)
	}
}

// -----------------------------------------------------------------------------
// Delete
// -----------------------------------------------------------------------------

func (r *TaskRegistry) Remove(id string) {
	r.mu.Lock()
	t, ok := r.tasks[id]
	var snapshot ActiveTask
	if ok {
		snapshot = t.slim()
	}
	delete(r.tasks, id)
	r.mu.Unlock()

	if ok {
		r.publish(TaskEvent{Type: TaskRemoved, Task: snapshot})
	}
}

// Idempotent: the first call wins, later calls are no-ops.
func (r *TaskRegistry) Finish(id, status string) {
	r.mu.Lock()
	t, ok := r.tasks[id]
	if !ok {
		r.mu.Unlock()
		return
	}
	now := time.Now()
	t.Status, t.FinishedAt = status, &now
	for i := range t.Steps {
		if t.Steps[i].Status == StatusRunning {
			t.Steps[i].EndTime = &now
			switch status {
			case StatusFailed:
				t.Steps[i].Status = StatusFailed
			case StatusCancelled:
				t.Steps[i].Status = StatusCancelled
			default:
				t.Steps[i].Status = StatusCompleted
			}
		}
	}
	full := t.clone()
	r.history = append(r.history, full)
	if len(r.history) > historyLimit {
		r.history = r.history[len(r.history)-historyLimit:]
	}
	delete(r.tasks, id)
	r.mu.Unlock()

	r.publish(TaskEvent{Type: TaskRemoved, Task: full.slim()})
}

// -----------------------------------------------------------------------------
// Events & Subscriptions
// -----------------------------------------------------------------------------

// Creates a per-connection event channel. Buffer is generous
// (64) so a burst of fast task lifecycles (added -> updated -> removed)
// doesn't collide and drop events the way a size-1 signal channel would.
func (r *TaskRegistry) Subscribe() (<-chan TaskEvent, func()) {
	r.mu.Lock()
	defer r.mu.Unlock()

	ch := make(chan TaskEvent, 64)
	r.subscribers[ch] = struct{}{}

	unsubscribe := func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		delete(r.subscribers, ch)
		close(ch)
	}

	return ch, unsubscribe
}

// Publishes a visual/comms signal for a task without mutating it.
func (r *TaskRegistry) Signal(id string, kind signalKind) {
	r.mu.RLock()
	t, ok := r.tasks[id]
	var snapshot ActiveTask
	if ok {
		snapshot = t.slim()
	}
	r.mu.RUnlock()

	if ok {
		r.publish(TaskEvent{
			Type:   TaskSignal,
			Task:   snapshot,
			Signal: kind,
		})
	}
}

func (r *TaskRegistry) publish(evt TaskEvent) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	for ch := range r.subscribers {
		select {
		case ch <- evt:
		default:
			// Only drops if a single consumer falls more than 64 events
			// behind — at that point the periodic metrics/tasks ticker
			// in the SSE handler is a reasonable fallback for state sync.
		}
	}
}
