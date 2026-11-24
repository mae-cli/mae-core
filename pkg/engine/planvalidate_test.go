package engine

import (
	"strings"
	"testing"
)

func testLimits() planLimits {
	return planLimits{
		MaxSteps: 6,
		Roles:    map[string]bool{"chat": true, "coder": true},
		Tools:    map[string]bool{"find_tools": true, "read_file": true, "write_file": true, "run_code": true},
	}
}

func TestParsePlanValid(t *testing.T) {
	raw := `{"steps": [
		{"id": "b", "goal": "second", "role": "chat", "tools": ["read_file"], "depends_on": ["a"]},
		{"id": "a", "goal": "first", "role": "coder", "tools": []}
	]}`
	steps, err := parsePlan(raw, testLimits())
	if err != nil {
		t.Fatalf("parsePlan: %v", err)
	}
	if len(steps) != 2 {
		t.Fatalf("got %d steps, want 2", len(steps))
	}
	// dependency order: a must come before b
	if steps[0].ID != "a" || steps[1].ID != "b" {
		t.Fatalf("order = [%s %s], want [a b]", steps[0].ID, steps[1].ID)
	}
	if steps[0].Role != "coder" || steps[1].DependsOn[0] != "a" {
		t.Fatalf("fields not mapped: %+v %+v", steps[0], steps[1])
	}
}

func TestParsePlanProseAroundJSON(t *testing.T) {
	raw := "Here is the plan:\n" + `{"steps": [{"id": "s1", "goal": "g", "role": "chat"}]}` + "\nHope this helps!"
	steps, err := parsePlan(raw, testLimits())
	if err != nil {
		t.Fatalf("parsePlan with prose: %v", err)
	}
	if len(steps) != 1 || steps[0].ID != "s1" {
		t.Fatalf("steps = %+v", steps)
	}
}

func TestParsePlanErrors(t *testing.T) {
	cases := map[string]string{
		"no json":       "no object here",
		"invalid json":  `{"steps": [`,
		"empty steps":   `{"steps": []}`,
		"too many":      `{"steps": [` + strings.Repeat(`{"id":"s","goal":"g","role":"chat"},`, 7) + `{"id":"s","goal":"g","role":"chat"}]}`,
		"missing id":    `{"steps": [{"goal": "g", "role": "chat"}]}`,
		"missing goal":  `{"steps": [{"id": "s", "role": "chat"}]}`,
		"unknown role":  `{"steps": [{"id": "s", "goal": "g", "role": "wizard"}]}`,
		"unknown tool":  `{"steps": [{"id": "s", "goal": "g", "role": "chat", "tools": ["rm_rf"]}]}`,
		"duplicate id":  `{"steps": [{"id": "s", "goal": "g", "role": "chat"}, {"id": "s", "goal": "g2", "role": "chat"}]}`,
		"self dep":      `{"steps": [{"id": "s", "goal": "g", "role": "chat", "depends_on": ["s"]}]}`,
		"unknown dep":   `{"steps": [{"id": "s", "goal": "g", "role": "chat", "depends_on": ["nope"]}]}`,
		"cycle":         `{"steps": [{"id": "a", "goal": "g", "role": "chat", "depends_on": ["b"]}, {"id": "b", "goal": "g", "role": "chat", "depends_on": ["a"]}]}`,
		"wildcard tool": `{"steps": [{"id": "s", "goal": "g", "role": "chat", "tools": ["*"]}]}`,
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := parsePlan(raw, testLimits()); err == nil {
				t.Fatalf("expected error for %s", name)
			}
		})
	}
}

func TestParsePlanNormalisesFields(t *testing.T) {
	raw := `{"steps": [{"id": "  S1 ", "goal": "  g  ", "role": "CODER", "tools": [" read_file ", "read_file", ""], "depends_on": ["a", "a", ""]}]}` +
		`{"steps2": 1}` // ignored: decoder stops after the first object
	steps, err := parsePlan(raw, testLimits())
	if err == nil {
		t.Fatal("depends_on references unknown step a, want error")
	}
	if !strings.Contains(err.Error(), `unknown step "a"`) {
		t.Fatalf("error = %v", err)
	}

	raw = `{"steps": [{"id": "  S1 ", "goal": "  g  ", "role": "CODER", "tools": [" read_file ", "read_file", ""]}]}`
	steps, err = parsePlan(raw, testLimits())
	if err != nil {
		t.Fatalf("parsePlan: %v", err)
	}
	s := steps[0]
	if s.ID != "S1" || s.Goal != "g" || s.Role != "coder" {
		t.Fatalf("not normalised: %+v", s)
	}
	if len(s.Tools) != 1 || s.Tools[0] != "read_file" {
		t.Fatalf("tools not cleaned: %v", s.Tools)
	}
}

func TestParsePlanDedupesDeps(t *testing.T) {
	raw := `{"steps": [
		{"id": "a", "goal": "g", "role": "chat"},
		{"id": "b", "goal": "g", "role": "chat", "depends_on": ["a", " a ", "a", ""]}
	]}`
	steps, err := parsePlan(raw, testLimits())
	if err != nil {
		t.Fatalf("parsePlan: %v", err)
	}
	if got := steps[1].DependsOn; len(got) != 1 || got[0] != "a" {
		t.Fatalf("depends_on = %v, want [a]", got)
	}
}

func TestOrderStepsTopological(t *testing.T) {
	steps := []planStepSpec{
		{ID: "c", DependsOn: []string{"b"}},
		{ID: "a"},
		{ID: "b", DependsOn: []string{"a"}},
	}
	out, err := orderSteps(steps)
	if err != nil {
		t.Fatalf("orderSteps: %v", err)
	}
	pos := map[string]int{}
	for i, s := range out {
		pos[s.ID] = i
	}
	if pos["a"] > pos["b"] || pos["b"] > pos["c"] {
		t.Fatalf("bad order: %v", out)
	}
}

func TestOrderStepsCycle(t *testing.T) {
	steps := []planStepSpec{
		{ID: "x", DependsOn: []string{"y"}},
		{ID: "y", DependsOn: []string{"x"}},
		{ID: "ok"},
	}
	_, err := orderSteps(steps)
	if err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("err = %v, want cycle error", err)
	}
}

func TestBuildPlannerRequest(t *testing.T) {
	lim := testLimits()
	req := buildPlannerRequest("write a poem", lim, "")
	for _, want := range []string{"write a poem", "chat, coder", "find_tools", "Maximum steps: 6"} {
		if !strings.Contains(req, want) {
			t.Errorf("request missing %q:\n%s", want, req)
		}
	}
	if strings.Contains(req, "rejected") {
		t.Errorf("no prevErr but request mentions rejection:\n%s", req)
	}
	req = buildPlannerRequest("g", lim, "bad plan")
	if !strings.Contains(req, "bad plan") || !strings.Contains(req, "rejected") {
		t.Errorf("prevErr not included:\n%s", req)
	}
}
