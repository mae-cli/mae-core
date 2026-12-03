package task

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/mae-cli/mae-core/pkg/ollama"
)

// ErrModelLoad wraps any failure to load/warm a model, so the engine can
// detect it and fall back to a lighter model instead of failing the task.
var ErrModelLoad = errors.New("model load failed")

type load struct {
	startedAt time.Time
	done      chan struct{}
	err       error
}

const loadTimeout = 5 * time.Minute

// keep_alive used when warming a model: long enough that an in-flight plan
// is not evicted mid-task by the server's 5m default. Managed automatically.
const warmKeepAlive = "30m"

var (
	warmMu     sync.Mutex // one resident model: warm-ups must not evict each other
	inflightMu sync.Mutex
	inflight   = map[string]*load{}
)

// Starts a warm-up for model, or joins one already running.
// It uses its own context so one cancelled task doesn't fail the others.
func joinLoad(c *ollama.Client, model string) *load {
	inflightMu.Lock()
	defer inflightMu.Unlock()
	if l, ok := inflight[model]; ok {
		return l
	}
	l := &load{startedAt: time.Now(), done: make(chan struct{})}
	inflight[model] = l

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), loadTimeout)
		defer cancel()

		warmMu.Lock()
		// Another warm-up may have loaded this model while we waited.
		if ok, err := c.IsLoaded(ctx, model); err != nil || !ok {
			_, l.err = c.Warm(ctx, model, nil, warmKeepAlive)
		}
		warmMu.Unlock()

		inflightMu.Lock()
		delete(inflight, model)
		inflightMu.Unlock()
		close(l.done)
	}()
	return l
}

// Emits MODEL_LOAD_START/END around a cold load. Cached models emit nothing.
func ensureLoaded(ctx context.Context, c *ollama.Client, model, taskID, nodeID string,
	send func(*Chunk) bool) error {
	if model == "" {
		return nil
	}
	// If the residency check fails, don't block the task; Run proceeds as before.
	if ok, err := c.IsLoaded(ctx, model); err != nil || ok {
		return nil
	}

	l := joinLoad(c, model)

	send(&Chunk{
		Type:          ChunkModelLoadStart,
		Model:         model,
		NodeID:        nodeID,
		TaskID:        taskID,
		LoadElapsedMs: uint64(time.Since(l.startedAt).Milliseconds()),
	})

	select {
	case <-l.done:
	case <-ctx.Done():
		return ctx.Err()
	}

	end := &Chunk{
		Type:   ChunkModelLoadEnd,
		Model:  model,
		NodeID: nodeID,
		TaskID: taskID,
	}
	if l.err != nil {
		end.LoadError = l.err.Error()
	}
	send(end)
	if l.err != nil {
		return fmt.Errorf("%w: %w", ErrModelLoad, l.err)
	}
	return nil
}
