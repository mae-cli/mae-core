package task

import (
	"sync"

	"github.com/mae-cli/mae-core/pkg/agent"
)

type ApproverRegistry struct {
	mu   sync.RWMutex
	byID map[string]agent.Approver
}

func NewApproverRegistry() *ApproverRegistry {
	return &ApproverRegistry{byID: make(map[string]agent.Approver)}
}

func (r *ApproverRegistry) Register(taskID string, a agent.Approver) {
	r.mu.Lock()
	r.byID[taskID] = a
	r.mu.Unlock()
}

func (r *ApproverRegistry) Get(taskID string) (agent.Approver, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	a, ok := r.byID[taskID]
	return a, ok
}

func (r *ApproverRegistry) Remove(taskID string) {
	r.mu.Lock()
	delete(r.byID, taskID)
	r.mu.Unlock()
}
