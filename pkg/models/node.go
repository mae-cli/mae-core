package models

import "time"

// TODO: review usage in mae-core
// Represents a worker-model association record in SQLite
type NodeInventory struct {
	ID      int64  `json:"id"`
	NodeID  string `json:"node_id"`
	ModelID string `json:"model_id"`

	NodeAddress      string    `json:"node_address"`
	RegistrationHash string    `json:"registration_hash"`
	Status           string    `json:"status"`
	LastHeartbeat    time.Time `json:"last_heartbeat"`
}
