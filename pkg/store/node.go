package store

import (
	"context"
	"fmt"

	"github.com/mae-cli/mae-core/pkg/models"
)

// UpsertNodeInventory records or updates a worker's model placement and hash.
func (s *Store) UpsertNodeInventory(ctx context.Context, modelID, nodeID, nodeAddress, registrationHash, status string) (*models.NodeInventory, error) {
	query := `
		INSERT INTO node_inventory (
			model_id,
			node_id,
			node_address,
			registration_hash,
			status,
			last_heartbeat
		) VALUES (?, ?, ?, ?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(node_id, model_id) DO UPDATE SET
			node_address      = excluded.node_address,
			registration_hash = excluded.registration_hash,
			status            = excluded.status,
			last_heartbeat    = CURRENT_TIMESTAMP
		RETURNING id, model_id, node_id, node_address, registration_hash, status, last_heartbeat;
	`

	var inv models.NodeInventory
	err := s.db.QueryRowContext(ctx, query, nodeID, nodeAddress, modelID, registrationHash, status).Scan(
		&inv.ID,
		&inv.NodeID,
		&inv.NodeAddress,
		&inv.ModelID,
		&inv.RegistrationHash,
		&inv.Status,
		&inv.LastHeartbeat,
	)
	if err != nil {
		return nil, fmt.Errorf("upsert node inventory: %w", err)
	}
	return &inv, nil
}

// GetActiveNodesForModel returns all online workers hosting a specific model tag (for fast routing).
func (s *Store) GetActiveNodesForModel(ctx context.Context, modelID string) ([]*models.NodeInventory, error) {
	query := `
		SELECT id, model_id, node_id, node_address, registration_hash, status, last_heartbeat
		FROM node_inventory
		WHERE model_id = ? AND status = 'online'
		ORDER BY last_heartbeat DESC;
	`

	rows, err := s.db.QueryContext(ctx, query, modelID)
	if err != nil {
		return nil, fmt.Errorf("get active nodes for model: %w", err)
	}
	defer rows.Close()

	var nodes []*models.NodeInventory
	for rows.Next() {
		var n models.NodeInventory
		if err := rows.Scan(
			&n.ID,
			&n.NodeAddress,
			&n.NodeID,
			&n.ModelID,
			&n.RegistrationHash,
			&n.Status,
			&n.LastHeartbeat,
		); err != nil {
			return nil, fmt.Errorf("scan node inventory: %w", err)
		}
		nodes = append(nodes, &n)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return nodes, nil
}
