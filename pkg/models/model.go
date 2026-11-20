package models

import "time"

// Represents a master LLM record in SQLite
type Model struct {
	ID               string `json:"id"`
	Family           string `json:"family"`
	Category         string `json:"category"`
	MaxContextTokens int64  `json:"max_context_tokens"`
	CapabilitiesJSON string `json:"capabilities_json"`
	IsActive         bool   `json:"is_active"`

	UpdatedAt time.Time `json:"updated_at"`
}
