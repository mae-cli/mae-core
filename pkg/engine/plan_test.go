package engine

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/mae-cli/mae-core/pkg/agent"
	"github.com/mae-cli/mae-core/pkg/config"
	"github.com/mae-cli/mae-core/pkg/models"
	"github.com/mae-cli/mae-core/pkg/node"
)

func TestResolvePlannerThink(t *testing.T) {
	n := &node.Node{ID: "n1", Snapshot: &node.Snapshot{
		AvailableModels: []*node.ModelInfo{
			{Name: "thinker", SupportsThinking: true},
			{Name: "plain"},
		},
	}}
	cases := []struct {
		policy string
		model  string
		want   bool
	}{
		{config.PlannerThinkAuto, "thinker", true},
		{config.PlannerThinkAuto, "plain", false},
		{"", "thinker", true},                  // empty = auto
		{config.PlannerThinkOn, "plain", true}, // forced on even if unsupported
		{config.PlannerThinkOff, "thinker", false},
		{"ON", "plain", true}, // case-insensitive
	}
	for _, c := range cases {
		if got := resolvePlannerThink(c.policy, n, c.model); got != c.want {
			t.Errorf("resolvePlannerThink(%q, %q) = %v, want %v", c.policy, c.model, got, c.want)
		}
	}
	if !resolvePlannerThink(config.PlannerThinkOn, nil, "thinker") {
		t.Error("policy on forces think even without a node snapshot")
	}
	if resolvePlannerThink(config.PlannerThinkAuto, nil, "thinker") {
		t.Error("nil node under auto must not think")
	}
}

func TestGatherReady(t *testing.T) {
	byID := map[string]models.PlanStep{
		"a": {ID: "a", Status: models.StepDone},
		"b": {ID: "b", Status: models.StepPending},                           // no deps -> ready
		"c": {ID: "c", Status: models.StepPending, DependsOn: []string{"a"}}, // dep done -> ready
		"d": {ID: "d", Status: models.StepPending, DependsOn: []string{"b"}}, // dep pending -> blocked
		"e": {ID: "e", Status: models.StepPending, DependsOn: []string{"f"}}, // dep failed -> skipped
		"f": {ID: "f", Status: models.StepFailed},
		"g": {ID: "g", Status: models.StepDone}, // not pending -> ignored
	}
	order := []string{"a", "b", "c", "d", "e", "f", "g"}
	ready, skipped := gatherReady(order, byID)
	if fmt.Sprint(ready) != "[b c]" {
		t.Fatalf("ready = %v, want [b c] (order preserved)", ready)
	}
	if fmt.Sprint(skipped) != "[e]" {
		t.Fatalf("skipped = %v, want [e]", skipped)
	}

	// everything done -> nothing ready
	all := map[string]models.PlanStep{
		"a": {ID: "a", Status: models.StepDone},
		"b": {ID: "b", Status: models.StepDone, DependsOn: []string{"a"}},
	}
	ready, skipped = gatherReady([]string{"a", "b"}, all)
	if len(ready) != 0 || len(skipped) != 0 {
		t.Fatalf("all done: ready=%v skipped=%v, want both empty", ready, skipped)
	}
}

func TestClipText(t *testing.T) {
	if got := clipText("short", 10); got != "short" {
		t.Fatalf("clipText short = %q", got)
	}
	long := strings.Repeat("x", 100)
	got := clipText(long, 10)
	if !strings.HasPrefix(got, strings.Repeat("x", 10)) || !strings.Contains(got, "…[truncated]") {
		t.Fatalf("clipText long = %q", got)
	}
}

func TestClipRunes(t *testing.T) {
	s := strings.Repeat("é", 10) // 2 bytes per rune
	if got := clipRunes(s, 20); got != s {
		t.Fatalf("clipRunes within limit changed string: %q", got)
	}
	got := clipRunes(s, 3)
	if got != "ééé…" {
		t.Fatalf("clipRunes = %q, want ééé…", got)
	}
}

func TestStepPrompt(t *testing.T) {
	byID := map[string]models.PlanStep{
		"a": {ID: "a", Result: "result of a"},
	}
	st := models.PlanStep{ID: "b", Goal: "do b", DependsOn: []string{"a"}}
	p := stepPrompt(st, byID)
	if !strings.Contains(p, "[a] result of a") || !strings.Contains(p, "Your task: do b") {
		t.Fatalf("prompt = %q", p)
	}

	// A step never sees the original request: only its own goal + dep results.
	stNoDeps := models.PlanStep{ID: "c", Goal: "solo"}
	p = stepPrompt(stNoDeps, byID)
	if p != "Your task: solo" {
		t.Fatalf("prompt = %q", p)
	}
}

func TestStepPromptClipsDepResults(t *testing.T) {
	big := strings.Repeat("r", maxDepResultChars+500)
	byID := map[string]models.PlanStep{"a": {ID: "a", Result: big}}
	st := models.PlanStep{ID: "b", Goal: "g", DependsOn: []string{"a"}}
	p := stepPrompt(st, byID)
	if !strings.Contains(p, "…[truncated]") {
		t.Fatalf("dep result not clipped, len=%d", len(p))
	}
	if !utf8.ValidString(p) {
		t.Fatal("prompt is not valid UTF-8")
	}
}

func TestStepRequirements(t *testing.T) {
	st := models.PlanStep{ID: "s", Role: agent.RoleCoder, AllowedTools: []string{"fs__read", "fs__*", "read_file"}}
	req := stepRequirements(st)
	if !req.NeedsTools {
		t.Error("NeedsTools should be true when tools are allowed")
	}
	if !req.PreferCapable {
		t.Error("coder steps should prefer capable models")
	}
	// exact MCP names become required; globs must not
	if len(req.RequiredTools) != 1 || req.RequiredTools[0] != "fs__read" {
		t.Errorf("RequiredTools = %v, want [fs__read]", req.RequiredTools)
	}

	st = models.PlanStep{ID: "s", Role: agent.RoleChat}
	req = stepRequirements(st)
	if req.NeedsTools {
		t.Error("NeedsTools should be false with no tools")
	}
	if !req.PreferLight || req.PreferCapable {
		t.Errorf("chat steps should prefer light: %+v", req)
	}
}

func TestFinalPlanResult(t *testing.T) {
	byID := func(steps ...models.PlanStep) map[string]models.PlanStep {
		m := map[string]models.PlanStep{}
		for _, s := range steps {
			m[s.ID] = s
		}
		return m
	}
	order := []string{"a", "b", "c"}

	// final step done: its result, status done
	res, status, err := finalPlanResult(byID(
		models.PlanStep{ID: "a", Status: models.StepDone, Result: "ra"},
		models.PlanStep{ID: "b", Status: models.StepDone, Result: "rb"},
		models.PlanStep{ID: "c", Status: models.StepDone, Result: "rc"},
	), order, "c")
	if err != nil || status != "done" || res != "rc" {
		t.Fatalf("all done: res=%q status=%q err=%v", res, status, err)
	}

	// final step failed but an earlier step produced a result: partial answer with caveat
	res, status, err = finalPlanResult(byID(
		models.PlanStep{ID: "a", Status: models.StepDone, Result: "ra"},
		models.PlanStep{ID: "b", Status: models.StepDone, Result: "rb"},
		models.PlanStep{ID: "c", Status: models.StepFailed, Error: "boom"},
	), order, "c")
	if err != nil || status != "partial" {
		t.Fatalf("partial: status=%q err=%v", status, err)
	}
	if res != "(plan incomplete: step c failed: boom — showing the last completed step's result)\n\nrb" {
		t.Fatalf("partial result = %q", res)
	}

	// nothing produced anything: hard error, status failed
	_, status, err = finalPlanResult(byID(
		models.PlanStep{ID: "a", Status: models.StepFailed, Error: "x"},
		models.PlanStep{ID: "c", Status: models.StepSkipped},
	), order, "c")
	if err == nil || status != "failed" {
		t.Fatalf("no results: status=%q err=%v", status, err)
	}

	// final step skipped, earlier done result is empty string: still error
	_, status, err = finalPlanResult(byID(
		models.PlanStep{ID: "a", Status: models.StepDone, Result: "  "},
		models.PlanStep{ID: "c", Status: models.StepSkipped},
	), order, "c")
	if err == nil || status != "failed" {
		t.Fatalf("blank results: status=%q err=%v", status, err)
	}
}
