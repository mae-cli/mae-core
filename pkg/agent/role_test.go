package agent

import (
	"strings"
	"testing"

	"github.com/mae-cli/mae-core/pkg/tools"
)

func TestCoderToolsExcludeGitCommit(t *testing.T) {
	for _, list := range [][]string{ChatSafeTools, CoderTools} {
		for _, name := range list {
			if name == tools.NameGitCommit {
				t.Fatalf("git_commit must not be a default route tool (list=%v)", list)
			}
		}
	}
	// read-only git inspection stays available
	for _, want := range []string{tools.NameGitStatus, tools.NameGitDiff, tools.NameGitLog} {
		found := false
		for _, name := range CoderTools {
			if name == want {
				found = true
			}
		}
		if !found {
			t.Errorf("%s missing from CoderTools", want)
		}
	}
}

func TestSystemPromptGuardrailLines(t *testing.T) {
	coder := BuildSystemPrompt(RoleCoder)
	if !strings.Contains(coder, "Don't create extra files or directories unless the task requires them.") {
		t.Error("coder prompt missing the no-extra-files guardrail")
	}

	planner := BuildSystemPrompt(RolePlanner)
	if !strings.Contains(planner, "fewest steps possible") || !strings.Contains(planner, "never commit, push, or run code") {
		t.Error("planner prompt missing the fewest-steps / no-commit-push-run line")
	}

	classifier := BuildSystemPrompt(RoleClassifier)
	if !strings.Contains(classifier, "two or more separate deliverables") {
		t.Error("classifier prompt missing the multi_step deliverables line")
	}
}
