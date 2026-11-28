package task

import "errors"

var (
	ErrNotStarted  = errors.New("manager not started")
	ErrNoPlacement = errors.New("cannot place task")
	ErrNotFound    = errors.New("conversation not found")
	ErrHistoryLoad = errors.New("failed to load conversation history")
)
