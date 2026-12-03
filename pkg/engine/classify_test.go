package engine

import (
	"strings"
	"testing"

	"github.com/mae-cli/mae-core/pkg/task"
)

func TestLooksMultiStep(t *testing.T) {
	cases := map[string]bool{
		"write a file and then run it":      true,  // "then"
		"run it, then commit the change.":   true,  // punctuation normalised
		"step by step, refactor the module": true,  // "step by step"
		"list the files after that":         true,  // "after that"
		"what is the capital of France":     false, // plain question
		"fix the login bug":                 false,
		"create a readme":                   false,
		strings.Repeat("word ", 41):         true,  // >40 words
		strings.Repeat("word ", 40):         false, // exactly 40 is not over
	}
	for goal, want := range cases {
		if got := looksMultiStep(strings.TrimSpace(goal)); got != want {
			t.Errorf("looksMultiStep(%q) = %v, want %v", goal, got, want)
		}
	}
}

func TestApplyMultiStepGate(t *testing.T) {
	// classifier says multi-step, but the goal doesn't look like it: vetoed
	c := applyMultiStepGate(task.ClassificationResult{MultiStep: true}, "what is 2+2")
	if c.MultiStep {
		t.Fatal("short goal must veto multi_step")
	}
	// classifier says multi-step and the goal is sequential: kept
	c = applyMultiStepGate(task.ClassificationResult{MultiStep: true}, "write a file and then run it")
	if !c.MultiStep {
		t.Fatal("sequential goal must keep multi_step")
	}
	// classifier says single-step on a merely long goal (no sequencing):
	// left to the classifier, stays false
	long := strings.Repeat("word ", 50)
	c = applyMultiStepGate(task.ClassificationResult{MultiStep: false}, long)
	if c.MultiStep {
		t.Fatal("long non-sequential goal: classifier false stays false")
	}
	// ...but kept when the classifier says true
	c = applyMultiStepGate(task.ClassificationResult{MultiStep: true}, long)
	if !c.MultiStep {
		t.Fatal("long goal: classifier true stays true")
	}
	// classifier says single-step, but the goal explicitly sequences steps:
	// promoted to multi_step
	c = applyMultiStepGate(task.ClassificationResult{MultiStep: false}, "first list the files, then create report.txt, then read it")
	if !c.MultiStep {
		t.Fatal("sequencing goal must force multi_step even when the classifier said false")
	}
	// punctuation/case must not hide sequencing
	c = applyMultiStepGate(task.ClassificationResult{MultiStep: false}, "Step 1: list files. After that, write report.txt.")
	if !c.MultiStep {
		t.Fatal("sequencing with punctuation/case must force multi_step")
	}
}
