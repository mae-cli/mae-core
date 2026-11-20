package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/mae-cli/mae-core/pkg/models"
)

// -----------------------------------------------------------------------------
// Create
// -----------------------------------------------------------------------------

// Inserts a new conversation thread.
func (s *Store) CreateConversation(ctx context.Context, id, title string) (*models.Conversation, error) {
	query := `
		INSERT INTO conversations (id, title)
		VALUES (?, ?)
		RETURNING id, title, created_at, deleted_at;
	`
	var conv models.Conversation
	err := s.db.QueryRowContext(ctx, query, id, title).Scan(
		&conv.ID,
		&conv.Title,
		&conv.CreatedAt,
		&conv.DeletedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("create conversation: %w", err)
	}
	return &conv, nil
}

// -----------------------------------------------------------------------------
// Read & Queries
// -----------------------------------------------------------------------------

// Fetches an active conversation alongside all its active messages.
func (s *Store) GetConversation(ctx context.Context, id string) (*models.ConversationWithMessages, error) {
	convQuery := `
		SELECT id, title, created_at, deleted_at
		FROM conversations
		WHERE id = ? AND deleted_at IS NULL;
	`
	var result models.ConversationWithMessages
	err := s.db.QueryRowContext(ctx, convQuery, id).Scan(
		&result.ID,
		&result.Title,
		&result.CreatedAt,
		&result.DeletedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("conversation not found or deleted")
	} else if err != nil {
		return nil, fmt.Errorf("get conversation: %w", err)
	}

	msgQuery := `
		SELECT id, conversation_id, role, content, node_id, model, created_at, deleted_at
		FROM messages
		WHERE conversation_id = ? AND deleted_at IS NULL
		ORDER BY created_at ASC;
	`
	rows, err := s.db.QueryContext(ctx, msgQuery, id)
	if err != nil {
		return nil, fmt.Errorf("get conversation messages: %w", err)
	}
	defer rows.Close()

	result.Messages = make([]models.Message, 0)
	for rows.Next() {
		var msg models.Message
		if err := rows.Scan(
			&msg.ID,
			&msg.ConversationID,
			&msg.Role,
			&msg.Content,
			&msg.NodeID,
			&msg.Model,
			&msg.CreatedAt,
			&msg.DeletedAt,
		); err != nil {
			return nil, fmt.Errorf("scan message: %w", err)
		}
		result.Messages = append(result.Messages, msg)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate conversation messages: %w", err)
	}

	return &result, nil
}

// Returns all non-deleted conversations ordered by newest first.
func (s *Store) ListConversations(ctx context.Context) ([]*models.Conversation, error) {
	query := `
		SELECT id, title, created_at, deleted_at
		FROM conversations
		WHERE deleted_at IS NULL
		ORDER BY created_at DESC;
	`
	rows, err := s.db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("list conversations: %w", err)
	}
	defer rows.Close()

	convs := make([]*models.Conversation, 0)
	for rows.Next() {
		var conv models.Conversation
		if err := rows.Scan(&conv.ID, &conv.Title, &conv.CreatedAt, &conv.DeletedAt); err != nil {
			return nil, fmt.Errorf("scan conversation: %w", err)
		}
		convs = append(convs, &conv)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate conversations: %w", err)
	}
	return convs, nil
}

// Fetches all soft-deleted conversations.
func (s *Store) ListTrashConversations(ctx context.Context) ([]*models.Conversation, error) {
	query := `
		SELECT id, title, created_at, deleted_at
		FROM conversations
		WHERE deleted_at IS NOT NULL
		ORDER BY deleted_at DESC;
	`
	rows, err := s.db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("list trash: %w", err)
	}
	defer rows.Close()

	convs := make([]*models.Conversation, 0)
	for rows.Next() {
		var conv models.Conversation
		if err := rows.Scan(&conv.ID, &conv.Title, &conv.CreatedAt, &conv.DeletedAt); err != nil {
			return nil, fmt.Errorf("scan trash item: %w", err)
		}
		convs = append(convs, &conv)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate trash items: %w", err)
	}
	return convs, nil
}

// Reports whether any conversation, including
// soft-deleted ones, already uses this ID.
func (s *Store) ConversationIDTaken(ctx context.Context, id string) (bool, error) {
	var one int
	err := s.db.QueryRowContext(ctx, `SELECT 1 FROM conversations WHERE id = ?;`, id).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("check conversation id: %w", err)
	}
	return true, nil
}

// Returns the most recently active conversation whose ID
// starts with idPrefix (newest message, falling back to creation time).
func (s *Store) LatestConversationID(ctx context.Context, idPrefix string) (string, bool, error) {
	var id string
	err := s.db.QueryRowContext(ctx, `
		SELECT c.id
		FROM conversations c
		LEFT JOIN messages m ON m.conversation_id = c.id AND m.deleted_at IS NULL
		WHERE c.deleted_at IS NULL AND c.id LIKE ?
		GROUP BY c.id
		ORDER BY COALESCE(MAX(m.created_at), c.created_at) DESC, c.created_at DESC
		LIMIT 1;`, idPrefix+"%").Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("latest conversation: %w", err)
	}
	return id, true, nil
}

// -----------------------------------------------------------------------------
// Update & Restore
// -----------------------------------------------------------------------------

func (s *Store) UpdateConversationTitle(ctx context.Context, id, title string) error {
	query := `
		UPDATE conversations
		SET title = ?
		WHERE id = ? AND deleted_at IS NULL;
	`
	res, err := s.db.ExecContext(ctx, query, title, id)
	if err != nil {
		return fmt.Errorf("update title: %w", err)
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if rows == 0 {
		return fmt.Errorf("conversation not found or soft-deleted")
	}
	return nil
}

// Unmarks deleted_at for a conversation and its messages.
func (s *Store) RestoreConversation(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, `UPDATE conversations SET deleted_at = NULL WHERE id = ?`, id); err != nil {
		return fmt.Errorf("restore conversation: %w", err)
	}

	if _, err := tx.ExecContext(ctx, `UPDATE messages SET deleted_at = NULL WHERE conversation_id = ?`, id); err != nil {
		return fmt.Errorf("restore messages: %w", err)
	}

	return tx.Commit()
}

// -----------------------------------------------------------------------------
// Delete, Trash & Purge
// -----------------------------------------------------------------------------

// Marks a conversation and all its associated messages as deleted inside a single transaction.
func (s *Store) SoftDeleteConversation(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	now := time.Now().UTC()

	if _, err := tx.ExecContext(ctx, `UPDATE conversations SET deleted_at = ? WHERE id = ? AND deleted_at IS NULL`, now, id); err != nil {
		return fmt.Errorf("soft delete conversation: %w", err)
	}

	if _, err := tx.ExecContext(ctx, `UPDATE messages SET deleted_at = ? WHERE conversation_id = ? AND deleted_at IS NULL`, now, id); err != nil {
		return fmt.Errorf("soft delete child messages: %w", err)
	}

	return tx.Commit()
}

// Permanently removes a conversation (SQLite ON DELETE CASCADE cleans up messages).
func (s *Store) HardDeleteConversation(ctx context.Context, id string) error {
	query := `DELETE FROM conversations WHERE id = ?;`
	_, err := s.db.ExecContext(ctx, query, id)
	if err != nil {
		return fmt.Errorf("hard delete conversation: %w", err)
	}
	return nil
}

// Removes soft-deleted conversations older than retentionDays.
func (s *Store) PurgeExpiredTrash(ctx context.Context, retentionDays int) (int64, error) {
	query := `
		DELETE FROM conversations
		WHERE deleted_at IS NOT NULL
		  AND deleted_at < DATETIME('now', printf('-%d days', ?));
	`
	res, err := s.db.ExecContext(ctx, query, retentionDays)
	if err != nil {
		return 0, fmt.Errorf("purge trash: %w", err)
	}
	return res.RowsAffected()
}
