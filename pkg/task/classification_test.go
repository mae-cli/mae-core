package task

import (
	"reflect"
	"testing"

	"github.com/mae-cli/mae-core/pkg/agent"
)

func TestParseClassificationValid(t *testing.T) {
	c, err := ParseClassification(`{"category": "coding", "confidence": 0.9, "suggested_tools": ["read_file", "read_file", ""], "multi_step": true}`)
	if err != nil {
		t.Fatalf("ParseClassification: %v", err)
	}
	if c.Category != agent.CategoryCoding || !c.MultiStep || c.Confidence != 0.9 {
		t.Fatalf("result = %+v", c)
	}
	if len(c.SuggestedTools) != 1 || c.SuggestedTools[0] != "read_file" {
		t.Fatalf("suggested tools not cleaned: %v", c.SuggestedTools)
	}
}

func TestParseClassificationNormalises(t *testing.T) {
	// prose around the object, upper/space-padded category
	c, err := ParseClassification(`Sure! {"category": "  CODING ", "multi_step": false} trailing text`)
	if err != nil {
		t.Fatalf("ParseClassification: %v", err)
	}
	if c.Category != agent.CategoryCoding {
		t.Fatalf("category = %q, want coding", c.Category)
	}

	// sysadmin is offered by the classifier prompt and must be accepted
	c, err = ParseClassification(`{"category": "sysadmin", "multi_step": false}`)
	if err != nil || c.Category != "sysadmin" {
		t.Fatalf("sysadmin: %+v err=%v", c, err)
	}
}

func TestParseClassificationDuplicatedObjectFirstWins(t *testing.T) {
	// decoder reads one JSON value and stops: the second object is ignored
	c, err := ParseClassification(`{"category": "chat", "multi_step": false} {"category": "coding", "multi_step": true}`)
	if err != nil {
		t.Fatalf("ParseClassification: %v", err)
	}
	if c.Category != agent.CategoryChat || c.MultiStep {
		t.Fatalf("result = %+v, want the first object (chat, multi_step=false)", c)
	}
}

func TestParseClassificationCodeFences(t *testing.T) {
	raw := "```json\n" + `{"category": "coding", "multi_step": true}` + "\n```"
	c, err := ParseClassification(raw)
	if err != nil {
		t.Fatalf("ParseClassification with fences: %v", err)
	}
	if c.Category != agent.CategoryCoding || !c.MultiStep {
		t.Fatalf("result = %+v, want coding + multi_step", c)
	}
}

func TestParseClassificationErrors(t *testing.T) {
	cases := map[string]string{
		"no json":     "I think this is coding",
		"bad json":    `{"category": `,
		"unknown cat": `{"category": "hacking", "multi_step": false}`,
		"embedding":   `{"category": "embedding", "multi_step": false}`,
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			c, err := ParseClassification(raw)
			if err == nil {
				t.Fatalf("expected error for %s", name)
			}
			if !reflect.DeepEqual(c, DefaultClassification) {
				t.Fatalf("on error must return DefaultClassification, got %+v", c)
			}
		})
	}
}

func TestRequirementsFor(t *testing.T) {
	chat := RequirementsFor(ClassificationResult{Category: agent.CategoryChat})
	if chat.TargetRole != agent.RoleChat || !chat.NeedsTools || !chat.PreferLight {
		t.Fatalf("chat req = %+v", chat)
	}
	if len(chat.AllowedTools) == 0 {
		t.Fatal("chat req should carry safe tools")
	}

	coding := RequirementsFor(ClassificationResult{Category: agent.CategoryCoding})
	if coding.TargetRole != agent.RoleCoder {
		t.Fatalf("coding req role = %q", coding.TargetRole)
	}
	if !coding.PreferCapable || coding.PreferLight {
		t.Fatalf("coding should prefer the capable model, not light: %+v", coding)
	}
	found := false
	for _, tool := range coding.AllowedTools {
		if tool == "run_code" {
			found = true
		}
	}
	if !found {
		t.Fatalf("coding tools should include run_code: %v", coding.AllowedTools)
	}

	reasoning := RequirementsFor(ClassificationResult{Category: agent.CategoryReasoning})
	if !reasoning.NeedsThinking {
		t.Fatal("reasoning req should require thinking")
	}
	if !reasoning.PreferCapable || reasoning.PreferLight {
		t.Fatalf("reasoning should prefer the capable model, not light: %+v", reasoning)
	}

	sysadmin := RequirementsFor(ClassificationResult{Category: categorySysadmin})
	if !sysadmin.PreferCapable || sysadmin.PreferLight {
		t.Fatalf("sysadmin runs tools, so it should prefer the capable model: %+v", sysadmin)
	}
}
