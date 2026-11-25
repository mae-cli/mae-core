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

func TestToolsForRole(t *testing.T) {
	coder := ToolsForRole(RoleCoder)
	for _, want := range []string{tools.NameRunCode, tools.NameWriteFile, tools.NameFindTools} {
		found := false
		for _, n := range coder {
			if n == want {
				found = true
			}
		}
		if !found {
			t.Errorf("coder tools missing %s: %v", want, coder)
		}
	}
	for _, n := range coder {
		if n == tools.NameGitCommit {
			t.Fatal("coder tools must not include git_commit")
		}
	}

	chat := ToolsForRole(RoleChat)
	if !contains(chat, tools.NameReadFile) || !contains(chat, tools.NameFindTools) {
		t.Errorf("chat tools = %v", chat)
	}
	if contains(chat, tools.NameRunCode) || contains(chat, tools.NameWriteFile) {
		t.Errorf("chat tools must stay read-only: %v", chat)
	}

	// unknown role falls back to chat-safe tools
	if got := ToolsForRole("wizard"); !contains(got, tools.NameReadFile) {
		t.Errorf("unknown role = %v", got)
	}
}

func contains(list []string, s string) bool {
	for _, n := range list {
		if n == s {
			return true
		}
	}
	return false
}
