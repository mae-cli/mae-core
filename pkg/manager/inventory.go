// TODO: review
package manager

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/mae-cli/mae-core/pkg/node"
	"github.com/mae-cli/mae-core/pkg/placement"
	"github.com/mae-cli/mae-core/pkg/store"
)

// Trimmed-down JSON stored inside DB capabilities_json
type modelRoutingCapabilities struct {
	Capabilities      []string `json:"capabilities"`       // e.g., ["completion", "tools", "thinking", "vision"]
	QuantizationLevel string   `json:"quantization_level"` // e.g., "QAT"
	ParameterSize     string   `json:"parameter_size"`     // e.g., "12B"
	HasThinking       bool     `json:"has_thinking"`       // Derived flag for fast filtering
	HasTools          bool     `json:"has_tools"`          // Derived flag for fast filtering
}

// TODO: review usage
// Registers a worker's full model manifest: upserts each
// model's spec + inventory row, then prunes any node_inventory row for that
// node whose model_id is no longer present (model was removed from disk).
func UpsertWorkerModels(
	ctx context.Context,
	st *store.Store,
	workerID string,
	workerAddress string,
	registrationHash string,
	models []*node.ModelInfo,
) error {
	currentModelIDs := make([]string, 0, len(models))

	for _, model := range models {
		caps := modelRoutingCapabilities{
			Capabilities:      model.Capabilities,
			QuantizationLevel: model.Quant,
			ParameterSize:     model.Params,
			HasThinking:       model.SupportsThinking,
			HasTools:          model.SupportsTools,
		}

		capsJSON, err := json.Marshal(caps)
		if err != nil {
			return fmt.Errorf("failed to marshal capabilities for %s: %w", model.Name, err)
		}

		category := placement.DeriveCategory(model)
		family := model.Family
		if family == "" {
			family = "unknown"
		}

		if _, err := st.UpsertModel(
			ctx, model.Name, family, category, int64(model.MaxContextTokens), string(capsJSON),
		); err != nil {
			return fmt.Errorf("failed to upsert master model %s: %w", model.Name, err)
		}

		if _, err := st.UpsertNodeInventory(
			ctx, workerID, workerAddress, model.Name, registrationHash, "online",
		); err != nil {
			return fmt.Errorf("failed to upsert node inventory for worker %s model %s: %w", workerID, model.Name, err)
		}

		currentModelIDs = append(currentModelIDs, model.Name)
	}

	if err := st.DeleteStaleNodeModels(ctx, workerID, currentModelIDs); err != nil {
		return fmt.Errorf("failed to prune stale models for worker %s: %w", workerID, err)
	}

	return nil
}
