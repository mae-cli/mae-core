package store

import (
	"context"
	"fmt"

	"github.com/mae-cli/mae-core/pkg/agent"
	"github.com/mae-cli/mae-core/pkg/models"
)

// UpsertModel inserts or updates a model entry in the master model registry.
func (s *Store) UpsertModel(ctx context.Context, modelID string, family string, category agent.IntentCategory, maxCtx int64, capsJSON string) (*models.Model, error) {
	query := `
		INSERT INTO models (
			model_id,
			family,
			category,
			max_context_tokens,
			is_active,
			capabilities_json,
			updated_at
		) VALUES (?, ?, ?, ?, 1, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(model_id) DO UPDATE SET
			family             = excluded.family,
			category           = excluded.category,
			max_context_tokens = excluded.max_context_tokens,
			is_active          = 1,
			capabilities_json  = excluded.capabilities_json,
			updated_at         = CURRENT_TIMESTAMP
		RETURNING model_id, family, category, max_context_tokens, is_active, capabilities_json, updated_at;
	`

	var m models.Model
	err := s.db.QueryRowContext(ctx, query, modelID, family, category, maxCtx, capsJSON).Scan(
		&m.ModelID,
		&m.Family,
		&m.Category,
		&m.MaxContextTokens,
		&m.IsActive,
		&m.CapabilitiesJSON,
		&m.UpdatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("upsert model: %w", err)
	}
	return &m, nil
}
