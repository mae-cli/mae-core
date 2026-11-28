package models

import "time"

type Message struct {
	ID             string  `json:"id"`
	ConversationID string  `json:"conversation_id"`
	NodeID         *string `json:"node_id,omitempty"`

	Model   *string `json:"model,omitempty"`
	Role    string  `json:"role"`
	Content string  `json:"content"`

	CreatedAt time.Time  `json:"created_at"`
	DeletedAt *time.Time `json:"deleted_at,omitempty"`
}
