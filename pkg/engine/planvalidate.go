package engine

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/mae-cli/mae-core/pkg/tools"
)

// One step as the planner writes it.
type planStepSpec struct {
	ID        string   `json:"id"`
	Goal      string   `json:"goal"`
	Role      string   `json:"role"`
	Tools     []string `json:"tools"`
	DependsOn []string `json:"depends_on"`
}

type planSpec struct {
	Steps []planStepSpec `json:"steps"`
}

// What the planner is allowed to use. Passed in so it can
// come from config and the real tool registry, not hardcoded here.
type planLimits struct {
	MaxSteps int
	Roles    map[string]bool // e.g. chat, coder
	Tools    map[string]bool // real tool names; "*" is never allowed
}

// Extracts, validates and orders the planner's output.
// Errors list every problem found, so they can go straight back to the
// model as retry feedback.
func parsePlan(raw string, lim planLimits) ([]planStepSpec, error) {
	start := strings.Index(raw, "{")
	if start == -1 {
		return nil, fmt.Errorf("no JSON object found in output")
	}
	var p planSpec
	if err := json.NewDecoder(strings.NewReader(raw[start:])).Decode(&p); err != nil {
		return nil, fmt.Errorf("invalid JSON: %w", err)
	}
	steps := p.Steps
	if len(steps) == 0 {
		return nil, fmt.Errorf(`plan has no steps; expected {"steps": [...]}`)
	}
	if lim.MaxSteps > 0 && len(steps) > lim.MaxSteps {
		return nil, fmt.Errorf("plan has %d steps, maximum is %d; merge or drop steps", len(steps), lim.MaxSteps)
	}

	var problems []string
	ids := make(map[string]bool, len(steps))

	// Pass 1: per-step fields and id uniqueness.
	for i := range steps {
		s := &steps[i]
		s.ID = strings.TrimSpace(s.ID)
		s.Goal = strings.TrimSpace(s.Goal)
		s.Role = strings.ToLower(strings.TrimSpace(s.Role))
		s.Tools = tools.CleanTools(s.Tools)

		label := fmt.Sprintf("step %d", i+1)
		if s.ID != "" {
			label = fmt.Sprintf("step %q", s.ID)
		}

		switch {
		case s.ID == "":
			problems = append(problems, fmt.Sprintf("%s has no id", label))
		case ids[s.ID]:
			problems = append(problems, fmt.Sprintf("duplicate step id %q", s.ID))
		default:
			ids[s.ID] = true
		}
		if s.Goal == "" {
			problems = append(problems, fmt.Sprintf("%s has no goal", label))
		}
		if !lim.Roles[s.Role] {
			problems = append(problems, fmt.Sprintf("%s has unknown role %q", label, s.Role))
		}
		for _, t := range s.Tools {
			if !lim.Tools[t] {
				problems = append(problems, fmt.Sprintf("%s uses unknown or disallowed tool %q", label, t))
			}
		}
	}

	// Pass 2: dependencies (needs the full id set from pass 1).
	for i := range steps {
		s := &steps[i]
		seen := make(map[string]bool, len(s.DependsOn))
		deps := make([]string, 0, len(s.DependsOn))
		for _, d := range s.DependsOn {
			d = strings.TrimSpace(d)
			switch {
			case d == "" || seen[d]:
				continue
			case d == s.ID:
				problems = append(problems, fmt.Sprintf("step %q depends on itself", s.ID))
			case !ids[d]:
				problems = append(problems, fmt.Sprintf("step %q depends on unknown step %q", s.ID, d))
			default:
				seen[d] = true
				deps = append(deps, d)
			}
		}
		s.DependsOn = deps
	}

	if len(problems) > 0 {
		return nil, fmt.Errorf("%s", strings.Join(problems, "; "))
	}

	return orderSteps(steps)
}

// Returns steps in dependency order, or an error naming the
// steps stuck in a cycle.
func orderSteps(steps []planStepSpec) ([]planStepSpec, error) {
	done := make(map[string]bool, len(steps))
	out := make([]planStepSpec, 0, len(steps))
	remaining := steps

	for len(remaining) > 0 {
		var next []planStepSpec
		for _, s := range remaining {
			ready := true
			for _, d := range s.DependsOn {
				if !done[d] {
					ready = false
					break
				}
			}
			if ready {
				out = append(out, s)
				done[s.ID] = true
			} else {
				next = append(next, s)
			}
		}
		if len(next) == len(remaining) {
			ids := make([]string, len(next))
			for i, s := range next {
				ids[i] = s.ID
			}
			return nil, fmt.Errorf("dependency cycle involving steps: %s", strings.Join(ids, ", "))
		}
		remaining = next
	}
	return out, nil
}

// The user message sent to the planner. The real roles
// and tools are injected here so the model can't invent names.
func buildPlannerRequest(goal string, lim planLimits, prevErr string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Request:\n%s\n\n", goal)
	fmt.Fprintf(&b, "Roles: %s\n", strings.Join(sortedKeys(lim.Roles), ", "))
	fmt.Fprintf(&b, "Tools: %s\n", strings.Join(sortedKeys(lim.Tools), ", "))
	fmt.Fprintf(&b, "Maximum steps: %d\n", lim.MaxSteps)
	if prevErr != "" {
		fmt.Fprintf(&b, "\nYour previous plan was rejected: %s\nReturn a corrected plan.\n", prevErr)
	}
	return b.String()
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
