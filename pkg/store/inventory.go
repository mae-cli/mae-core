package store

import (
	"context"
	"fmt"
	"strings"
)

// Removes node_inventory rows for a node whose model_id
// is not in the current manifest — i.e. models the worker no longer has on disk.
// Pass the full current set of model IDs for that node; anything else is pruned.
func (s *Store) DeleteStaleNodeModels(ctx context.Context, nodeID string, currentModelIDs []string) error {
	if len(currentModelIDs) == 0 {
		// Worker reported zero models — treat as "remove everything for this node"
		// rather than silently no-op'ing (a query with an empty IN() would match nothing).
		_, err := s.db.ExecContext(ctx, `DELETE FROM node_inventory WHERE node_id = ?`, nodeID)
		if err != nil {
			return fmt.Errorf("delete all node models: %w", err)
		}
		return nil
	}

	placeholders := make([]string, len(currentModelIDs))
	args := make([]any, 0, len(currentModelIDs)+1)
	args = append(args, nodeID)
	for i, id := range currentModelIDs {
		placeholders[i] = "?"
		args = append(args, id)
	}

	query := fmt.Sprintf(
		`DELETE FROM node_inventory WHERE node_id = ? AND model_id NOT IN (%s)`,
		strings.Join(placeholders, ","),
	)
	if _, err := s.db.ExecContext(ctx, query, args...); err != nil {
		return fmt.Errorf("delete stale node models: %w", err)
	}
	return nil
}

// Refreshes last_heartbeat/status for every model a node
// currently has inventory rows for, without needing the model list. Used for
// dynamic-only heartbeats where AvailableModels wasn't included (hash unchanged).
func (s *Store) TouchNodeHeartbeatAll(ctx context.Context, nodeID, status string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE node_inventory SET status = ?, last_heartbeat = CURRENT_TIMESTAMP WHERE node_id = ?`,
		status, nodeID,
	)
	if err != nil {
		return fmt.Errorf("touch node heartbeat all: %w", err)
	}
	return nil
}

func (s *Store) MarkNodeOffline(ctx context.Context, nodeID string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE node_inventory SET status = 'offline' WHERE node_id = ?`,
		nodeID,
	)
	if err != nil {
		return fmt.Errorf("mark node offline: %w", err)
	}
	return nil
}
