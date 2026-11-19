package store

import (
	"context"
	"fmt"

	"github.com/mae-cli/mae-core/pkg/models"
)

const defaultHistoryTurns = 20

// GetRecentMessages returns up to `limit` most recent user/assistant messages
// for a conversation, oldest-first (ready to drop straight into a chat prompt).
// Deleted messages and any non-chat roles (tool calls, etc.) are excluded.
func (s *Store) GetRecentMessages(ctx context.Context, conversationID string, limit int) ([]models.Message, error) {
	if limit <= 0 {
		limit = defaultHistoryTurns
	}

	query := `
		SELECT id, conversation_id, role, content, node_id, model, created_at
		FROM messages
		WHERE conversation_id = ?
		  AND deleted_at IS NULL
		  AND role IN ('user', 'assistant')
		ORDER BY created_at DESC
		LIMIT ?;
	`

	rows, err := s.db.QueryContext(ctx, query, conversationID, limit)
	if err != nil {
		return nil, fmt.Errorf("get recent messages: %w", err)
	}
	defer rows.Close()

	var msgs []models.Message
	for rows.Next() {
		var m models.Message
		if err := rows.Scan(&m.ID, &m.ConversationID, &m.Role, &m.Content, &m.NodeID, &m.Model, &m.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan message: %w", err)
		}
		msgs = append(msgs, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Query returns newest-first (for LIMIT to bite the recent end) —
	// reverse back to chronological order before handing to the model.
	for i, j := 0, len(msgs)-1; i < j; i, j = i+1, j-1 {
		msgs[i], msgs[j] = msgs[j], msgs[i]
	}
	return msgs, nil
}

// CreateMessage appends a new message to an active conversation thread.
func (s *Store) CreateMessage(ctx context.Context, msg *models.Message) (*models.Message, error) {
	query := `
		INSERT INTO messages (id, conversation_id, role, content, node_id, model)
		VALUES (?, ?, ?, ?, ?, ?)
		RETURNING id, conversation_id, role, content, node_id, model, created_at, deleted_at;
	`
	var inserted models.Message
	err := s.db.QueryRowContext(
		ctx,
		query,
		msg.ID,
		msg.ConversationID,
		msg.Role,
		msg.Content,
		msg.NodeID,
		msg.Model,
	).Scan(
		&inserted.ID,
		&inserted.ConversationID,
		&inserted.Role,
		&inserted.Content,
		&inserted.NodeID,
		&inserted.Model,
		&inserted.CreatedAt,
		&inserted.DeletedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("create message: %w", err)
	}
	return &inserted, nil
}

// SoftDeleteMessage soft-deletes a single message by ID.
func (s *Store) SoftDeleteMessage(ctx context.Context, id string) error {
	query := `UPDATE messages SET deleted_at = CURRENT_TIMESTAMP WHERE id = ? AND deleted_at IS NULL;`
	_, err := s.db.ExecContext(ctx, query, id)
	if err != nil {
		return fmt.Errorf("soft delete message: %w", err)
	}
	return nil
}

// DeleteMessage permanently removes a message. Used when a turn is cancelled.
func (s *Store) DeleteMessage(ctx context.Context, id string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM messages WHERE id = ?;`, id); err != nil {
		return fmt.Errorf("delete message: %w", err)
	}
	return nil
}
