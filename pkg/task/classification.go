// TODO: review
package task

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/mae-cli/mae-core/pkg/agent"
	"github.com/mae-cli/mae-core/pkg/tools"
)

type ClassificationResult struct {
	Category       agent.IntentCategory `json:"category"`
	Confidence     float64              `json:"confidence"`
	SuggestedTools []string             `json:"suggested_tools"` // Primary tool domain hinted
	MultiStep      bool                 `json:"multi_step"`      // True if needs task decomposition
}

// The classifier prompt offers "sysadmin", but it isn't a model category.
// Kept local because it only exists at the classification layer.
const categorySysadmin agent.IntentCategory = "sysadmin"

// Matches the previously hardcoded behavior
// (chat, all tools), so a failed classification changes nothing.
var DefaultClassification = ClassificationResult{
	Category: agent.CategoryChat,
	// TODO: replace hardcoded values for tools and confidence
	SuggestedTools: []string{"*"},
	Confidence:     0,
}

// Extracts and validates the classifier's JSON reply.
// On any error it returns DefaultClassification alongside the error.
// TODO: consider moving to engine
func ParseClassification(raw string) (ClassificationResult, error) {
	start := strings.Index(raw, "{")
	if start == -1 {
		return DefaultClassification, fmt.Errorf("no JSON object in classifier output")
	}

	// Decoder reads one JSON value and stops, so duplicated objects,
	// trailing prose, or leftover code fences after it are ignored.
	var c ClassificationResult
	if err := json.NewDecoder(strings.NewReader(raw[start:])).Decode(&c); err != nil {
		return DefaultClassification, fmt.Errorf("parse classification: %w", err)
	}

	c.Category = agent.IntentCategory(strings.ToLower(strings.TrimSpace(string(c.Category))))
	switch c.Category {
	case agent.CategoryChat, agent.CategoryCoding, agent.CategoryReasoning, categorySysadmin:
	default: // includes "embedding", which the classifier should never pick
		return DefaultClassification, fmt.Errorf("unknown category %q", c.Category)
	}

	c.SuggestedTools = tools.CleanTools(c.SuggestedTools)
	return c, nil
}

// Converts a classification into placement requirements.
// The category picks the model; SuggestedTools decides tool access.
// TODO: consider moving to engine
func RequirementsFor(c ClassificationResult) StepRequirements {
	// The classifier picks the route and model. It never picks tools.
	req := StepRequirements{
		TargetRole:    agent.RoleChat,
		Category:      agent.CategoryChat,
		AllowedTools:  agent.ChatSafeTools,
		NeedsTools:    true,
		PreferCapable: false,
		PreferGPU:     false,
		PreferLight:   true,
	}

	switch c.Category {
	case agent.CategoryCoding:
		// coding needs a code-capable model, and the strongest one that
		// fits — not the lightest (a small model writes worse code)
		req.TargetRole = agent.RoleCoder
		req.AllowedTools = agent.CoderTools
		req.PreferCapable = true
		req.PreferLight = false

	case agent.CategoryReasoning:
		// reasoning wants a thinking model; among those, the larger one
		req.NeedsThinking = true
		req.PreferCapable = true
		req.PreferLight = false

	case categorySysadmin:
		// sysadmin inspects the system with tools; tool calling needs a
		// capable model, not the lightest warm one
		req.PreferCapable = true
		req.PreferLight = false
	}

	return req
}
