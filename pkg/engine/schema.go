package engine

import "encoding/json"

func mustJSON(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err) // static schema; can't fail at runtime
	}
	return b
}

func classifierSchema() json.RawMessage {
	return mustJSON(map[string]any{
		"type": "object",
		"properties": map[string]any{
			// Must match your IntentCategory string values.
			"category":        map[string]any{"type": "string", "enum": []string{"chat", "coding", "reasoning", "sysadmin"}},
			"confidence":      map[string]any{"type": "number"},
			"suggested_tools": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
			"multi_step":      map[string]any{"type": "boolean"},
		},
		"required": []string{"category", "multi_step"},
	})
}

func plannerSchema(lim planLimits) json.RawMessage {
	strs := map[string]any{"type": "array", "items": map[string]any{"type": "string"}}
	return mustJSON(map[string]any{
		"type": "object",
		"properties": map[string]any{
			"steps": map[string]any{
				"type":     "array",
				"minItems": 1,
				"maxItems": lim.MaxSteps,
				"items": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"id":   map[string]any{"type": "string"},
						"goal": map[string]any{"type": "string"},
						"role": map[string]any{"type": "string", "enum": sortedKeys(lim.Roles)},
						"tools": map[string]any{
							"type":  "array",
							"items": map[string]any{"type": "string", "enum": sortedKeys(lim.Tools)},
						},
						"depends_on": strs,
					},
					"required": []string{"id", "goal", "role"},
				},
			},
		},
		"required": []string{"steps"},
	})
}

func titleSchema() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"title": {"type": "string", "maxLength": 80}
		},
		"required": ["title"],
		"additionalProperties": false
	}`)
}
