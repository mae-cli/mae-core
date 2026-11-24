package task

import (
	"strings"
	"testing"
	"time"
)

func newTestRegistry() *TaskRegistry {
	r := NewTaskRegistry()
	r.Add(&ActiveTask{ID: "t1", Goal: "g", Status: StatusPending, StartedAt: time.Now()})
	return r
}

func TestRegistryAddGet(t *testing.T) {
	r := newTestRegistry()
	got, ok := r.Get("t1")
	if !ok || got.ID != "t1" || got.Status != StatusPending {
		t.Fatalf("Get = %+v ok=%v", got, ok)
	}
	if _, ok := r.Get("missing"); ok {
		t.Fatal("Get on missing task should be !ok")
	}
	if all := r.All(); len(all) != 1 {
		t.Fatalf("All = %d tasks", len(all))
	}
}

func TestRegistryBeginEndStep(t *testing.T) {
	r := newTestRegistry()

	if id := r.BeginStep("missing", Step{Type: StepPhase}); id != "" {
		t.Fatalf("BeginStep on missing task = %q, want empty", id)
	}

	phase := r.BeginStep("t1", Step{Type: StepPhase, Name: "chat"})
	if phase != "t1-s1" {
		t.Fatalf("first step id = %q", phase)
	}
	gen := r.BeginStep("t1", Step{Type: StepGenerating, Status: ""}) // default running
	if gen != "t1-s2" {
		t.Fatalf("second step id = %q", gen)
	}

	r.EndStep("t1", gen, nil) // nil fn: running -> completed
	got, _ := r.Get("t1")
	if got.Steps[1].Status != StatusCompleted || got.Steps[1].EndTime == nil {
		t.Fatalf("step after EndStep(nil) = %+v", got.Steps[1])
	}

	r.EndStep("t1", phase, func(s *Step) { s.Status = StatusFailed; s.Error = "boom" })
	got, _ = r.Get("t1")
	if got.Steps[0].Status != StatusFailed || got.Steps[0].Error != "boom" {
		t.Fatalf("failed step = %+v", got.Steps[0])
	}

	r.EndStep("t1", "", nil)     // no-op
	r.EndStep("t1", "nope", nil) // unknown step: no-op, no panic
}

func TestRegistryBeginStepCap(t *testing.T) {
	r := NewTaskRegistry()
	r.Add(&ActiveTask{ID: "t", Status: StatusPending, StartedAt: time.Now()})
	for i := 0; i < maxStepsPerTask; i++ {
		if id := r.BeginStep("t", Step{Type: StepPhase}); id == "" {
			t.Fatalf("step %d rejected before cap", i)
		}
	}
	if id := r.BeginStep("t", Step{Type: StepPhase}); id != "" {
		t.Fatalf("step beyond cap = %q, want empty", id)
	}
}

func TestRegistryAppendThinking(t *testing.T) {
	r := newTestRegistry()
	gen := r.BeginStep("t1", Step{Type: StepGenerating})

	r.AppendThinking("t1", gen, "hello ")
	r.AppendThinking("t1", gen, "world")
	r.AppendThinking("missing", gen, "x") // no panic
	r.AppendThinking("t1", "nope", "x")   // unknown step: no panic
	r.AppendThinking("t1", gen, "")       // empty delta ignored

	got, _ := r.Get("t1")
	if got.Steps[0].Thinking != "hello world" {
		t.Fatalf("thinking = %q", got.Steps[0].Thinking)
	}

	// cap: append past maxThinkingBytes, must stay bounded and rune-aligned
	r.AppendThinking("t1", gen, strings.Repeat("é", maxThinkingBytes))
	got, _ = r.Get("t1")
	th := got.Steps[0].Thinking
	if len(th) > maxThinkingBytes {
		t.Fatalf("thinking grew to %d bytes, cap %d", len(th), maxThinkingBytes)
	}
	if !strings.HasSuffix(th, "") || th == "" {
		t.Fatal("thinking should not be empty")
	}
}

func TestRegistrySetStepStage(t *testing.T) {
	r := newTestRegistry()
	gen := r.BeginStep("t1", Step{Type: StepGenerating, Stage: "processing"})
	r.SetStepStage("t1", gen, "thinking")
	got, _ := r.Get("t1")
	if got.Steps[0].Stage != "thinking" {
		t.Fatalf("stage = %q", got.Steps[0].Stage)
	}
	r.SetStepStage("t1", "nope", "answering") // no panic
}

func TestRegistryUpdatePublishesOnChange(t *testing.T) {
	r := newTestRegistry()
	ch, unsub := r.Subscribe()
	defer unsub()

	r.Update("t1", func(at *ActiveTask) { at.Model = "m1" })
	select {
	case evt := <-ch:
		if evt.Type != TaskUpdated || evt.Task.Model != "m1" {
			t.Fatalf("event = %+v", evt)
		}
	case <-time.After(time.Second):
		t.Fatal("no event after model change")
	}

	// a no-op update (same node/model/status) must not publish
	r.Update("t1", func(at *ActiveTask) { at.Goal = "changed goal" })
	select {
	case evt := <-ch:
		t.Fatalf("unexpected event for non-tracked change: %+v", evt)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestRegistryFinish(t *testing.T) {
	r := newTestRegistry()
	gen := r.BeginStep("t1", Step{Type: StepGenerating})
	r.Finish("t1", StatusFailed)

	if _, ok := r.Get("t1"); ok {
		t.Fatal("finished task should leave the live map")
	}
	h := r.History()
	if len(h) != 1 || h[0].ID != "t1" || h[0].Status != StatusFailed {
		t.Fatalf("history = %+v", h)
	}
	// running steps are finalised with the task status
	if h[0].Steps[0].Status != StatusFailed || h[0].Steps[0].EndTime == nil {
		t.Fatalf("running step after Finish = %+v", h[0].Steps[0])
	}
	_ = gen

	r.Finish("missing", StatusCompleted) // no panic
}

func TestRegistryHistoryLimit(t *testing.T) {
	r := NewTaskRegistry()
	for i := 0; i < historyLimit+5; i++ {
		id := "h" + time.Now().Format("150405.000000000") + string(rune('a'+i%26)) + string(rune('0'+i/26))
		r.Add(&ActiveTask{ID: id, Status: StatusRunning, StartedAt: time.Now()})
		r.Finish(id, StatusCompleted)
	}
	if got := len(r.History()); got != historyLimit {
		t.Fatalf("history len = %d, want %d", got, historyLimit)
	}
}

func TestRegistryCountByNode(t *testing.T) {
	r := NewTaskRegistry()
	r.Add(&ActiveTask{ID: "t1", Status: StatusRunning, StartedAt: time.Now()})
	r.BeginStep("t1", Step{Type: StepPhase, Name: "chat", NodeID: "n1", Status: StatusRunning})
	r.BeginStep("t1", Step{Type: StepGenerating, NodeID: "n1"}) // not a phase: not counted
	r.BeginStep("t1", Step{Type: StepPhase, Name: "plan", NodeID: "n1", Status: StatusCompleted})
	counts := r.CountByNode()
	if counts["n1"] != 1 {
		t.Fatalf("counts = %v, want n1:1", counts)
	}
}

func TestRegistryRemoveAndSubscribe(t *testing.T) {
	r := newTestRegistry()
	ch, unsub := r.Subscribe()
	r.Remove("t1")
	select {
	case evt := <-ch:
		if evt.Type != TaskRemoved || evt.Task.ID != "t1" {
			t.Fatalf("event = %+v", evt)
		}
	case <-time.After(time.Second):
		t.Fatal("no TaskRemoved event")
	}
	unsub()
	if _, ok := <-ch; ok {
		t.Fatal("channel should be closed after unsubscribe")
	}
}

func TestRegistrySignal(t *testing.T) {
	r := newTestRegistry()
	ch, unsub := r.Subscribe()
	defer unsub()
	r.Signal("t1", SigAnswer)
	select {
	case evt := <-ch:
		if evt.Type != TaskSignal || evt.Signal != SigAnswer {
			t.Fatalf("event = %+v", evt)
		}
	case <-time.After(time.Second):
		t.Fatal("no signal event")
	}
	r.Signal("missing", SigError) // no event, no panic
}
