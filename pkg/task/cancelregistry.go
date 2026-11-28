package task

import (
	"context"
	"sync"
)

type cancelEntry struct {
	cancel context.CancelFunc
	owner  any // the WS connection that started the task
}

type CancelRegistry struct {
	mu      sync.Mutex
	entries map[string]cancelEntry
}

func NewCancelRegistry() *CancelRegistry {
	return &CancelRegistry{entries: make(map[string]cancelEntry)}
}

func (r *CancelRegistry) Register(taskID string, owner any, cancel context.CancelFunc) {
	r.mu.Lock()
	r.entries[taskID] = cancelEntry{cancel: cancel, owner: owner}
	r.mu.Unlock()
}

func (r *CancelRegistry) Remove(taskID string) {
	r.mu.Lock()
	delete(r.entries, taskID)
	r.mu.Unlock()
}

// Stops one task, but only if owner started it
func (r *CancelRegistry) Cancel(taskID string, owner any) bool {
	r.mu.Lock()
	e, ok := r.entries[taskID]
	r.mu.Unlock()
	if !ok || e.owner != owner {
		return false
	}
	e.cancel()
	return true
}

// Stops every task the connection owns. Also used on socket close
func (r *CancelRegistry) CancelAll(owner any) int {
	r.mu.Lock()
	var fns []context.CancelFunc
	for _, e := range r.entries {
		if e.owner == owner {
			fns = append(fns, e.cancel)
		}
	}
	r.mu.Unlock()
	for _, fn := range fns {
		fn() // outside the lock
	}
	return len(fns)
}
