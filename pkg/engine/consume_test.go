package engine

import (
	"io"
	"testing"
	"time"

	"github.com/mae-cli/mae-core/pkg/task"
)

type fakeStream struct {
	chunks []*task.Chunk
	i      int
}

func (f *fakeStream) Recv() (*task.Chunk, error) {
	if f.i < len(f.chunks) {
		c := f.chunks[f.i]
		f.i++
		return c, nil
	}
	return nil, io.EOF
}

func testEngine() *Engine {
	reg := task.NewTaskRegistry()
	reg.Add(&task.ActiveTask{ID: "t1", Status: task.StatusPending, StartedAt: time.Now()})
	return &Engine{registry: reg}
}

// A doubled ChunkAnswer must replace, never concatenate.
func TestConsumeDoubledAnswerDoesNotConcatenate(t *testing.T) {
	e := testEngine()
	fs := &fakeStream{chunks: []*task.Chunk{
		{Type: task.ChunkAnswer, Content: "Hello"},
		{Type: task.ChunkAnswer, Content: "World"},
	}}
	answer, err := e.consume("t1", phaseSpec{Name: "chat"}, fs, nil)
	if err != nil {
		t.Fatalf("consume: %v", err)
	}
	if answer != "World" {
		t.Fatalf("answer = %q, want %q (last chunk wins, no concatenation)", answer, "World")
	}
}

func TestConsumeSingleAnswer(t *testing.T) {
	e := testEngine()
	fs := &fakeStream{chunks: []*task.Chunk{
		{Type: task.ChunkToken, Content: "Hel"},
		{Type: task.ChunkToken, Content: "lo"},
		{Type: task.ChunkAnswer, Content: "Hello"},
	}}
	answer, err := e.consume("t1", phaseSpec{Name: "chat"}, fs, nil)
	if err != nil {
		t.Fatalf("consume: %v", err)
	}
	if answer != "Hello" {
		t.Fatalf("answer = %q, want Hello", answer)
	}
}

func TestConsumeWorkerErrorFails(t *testing.T) {
	e := testEngine()
	fs := &fakeStream{chunks: []*task.Chunk{
		{Error: "boom"},
	}}
	if _, err := e.consume("t1", phaseSpec{Name: "chat"}, fs, nil); err == nil {
		t.Fatal("worker error chunk must fail consume")
	}
}

func TestConsumeStreamErrorFails(t *testing.T) {
	e := testEngine()
	fs := &fakeStream{chunks: []*task.Chunk{
		{Type: task.ChunkAnswer, Content: "partial"},
	}}
	// append a failing read by using a stream that errors after the chunk
	fs2 := &errAfterStream{inner: fs, err: io.ErrUnexpectedEOF}
	answer, err := e.consume("t1", phaseSpec{Name: "chat"}, fs2, nil)
	if err == nil {
		t.Fatal("stream error must fail consume")
	}
	if answer != "partial" {
		t.Fatalf("answer = %q, want partial (kept on error)", answer)
	}
}

type errAfterStream struct {
	inner *fakeStream
	err   error
}

func (e *errAfterStream) Recv() (*task.Chunk, error) {
	c, err := e.inner.Recv()
	if err == io.EOF {
		return nil, e.err
	}
	return c, err
}

// Sandbox (image pull / container start) and model-load events must be
// forwarded to the client so the CLI can show progress instead of looking stuck.
func TestConsumeForwardsSandboxAndLoadEvents(t *testing.T) {
	e := testEngine()
	var got []task.ChunkType
	fs := &fakeStream{chunks: []*task.Chunk{
		{Type: task.ChunkStepStart, StepKind: "sandbox", StepName: "python:3.12-slim"},
		{Type: task.ChunkModelLoadStart, Model: "m:9b"},
		{Type: task.ChunkModelLoadEnd, Model: "m:9b"},
		{Type: task.ChunkStepEnd, StepKind: "sandbox", StepName: "python:3.12-slim"},
		{Type: task.ChunkAnswer, Content: "ok", Done: true},
	}}
	answer, err := e.consume("t1", phaseSpec{Name: "chat"}, fs, func(c *task.Chunk) { got = append(got, c.Type) })
	if err != nil || answer != "ok" {
		t.Fatalf("answer=%q err=%v", answer, err)
	}
	want := []task.ChunkType{task.ChunkStepStart, task.ChunkModelLoadStart, task.ChunkModelLoadEnd, task.ChunkStepEnd}
	if len(got) != len(want) {
		t.Fatalf("forwarded = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("forwarded = %v, want %v", got, want)
		}
	}
}
