package models

import (
	"encoding/json"
	"time"
)

type TaskRecord struct {
	ID             string `json:"id"`
	ConversationID string `json:"conversation_id"`
	NodeID         string `json:"node_id"`

	Model  string          `json:"model"`
	Goal   string          `json:"goal"`
	Steps  json.RawMessage `json:"steps"`
	Kind   string          `json:"kind"`
	Status string          `json:"status"`
	Error  string          `json:"error"`

	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
}
