package engine

import (
	"context"
	"log"
	"strings"
	"time"
	"unicode"

	"github.com/mae-cli/mae-core/pkg/agent"
	"github.com/mae-cli/mae-core/pkg/placement"
	"github.com/mae-cli/mae-core/pkg/task"
	"github.com/mae-cli/mae-core/pkg/tools"
)

var classifierRequirements = task.StepRequirements{
	TargetRole: agent.RoleClassifier,
	Category:   agent.CategoryChat,

	// TODO: review
	NeedsTools:  false,
	PreferLight: true,
}

// Used when the classifier replies but its output can't be parsed.
var classifyFallback = task.ClassificationResult{
	Category:  agent.CategoryCoding,
	MultiStep: false,
}

// Asks a worker to run the classifier role on the goal.
// It never fails: any problem returns DefaultClassification.
func (e *Engine) classify(ctx context.Context, parentID, goal string, fwd func(*task.Chunk)) task.ClassificationResult {
	// Generous timeout: the smallest model is often cold and needs loading.
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	p := e.nodes.PickWorkerForStep(classifierRequirements)
	if p.Reason != placement.PlacementOK {
		log.Printf("classifier: no worker (reason=%v), using default", p.Reason)
		return task.DefaultClassification
	}

	ts := &task.Spec{
		ID:         parentID + "-classify",
		Goal:       goal,
		Model:      p.ModelName,
		Type:       task.TypeClassify,
		TargetRole: agent.RoleClassifier,
		ToolScope:  tools.ToolScopeNone,
		Format:     classifierSchema(),
	}
	rs, closeStream, err := e.open(ctx, p.Node, ts)
	defer closeStream()
	if err != nil {
		log.Printf("classifier: %v", err)
		return task.DefaultClassification
	}

	ph := phaseSpec{Name: "classify", Input: goal, Node: p.Node, Model: p.ModelName}
	answer, err := e.consume(parentID, ph, rs, fwd)
	if err != nil {
		log.Printf("classifier: %v", err)
		return task.DefaultClassification
	}

	c, perr := task.ParseClassification(answer)
	if perr != nil {
		log.Printf("classifier: %v (raw=%q); using coding fallback", perr, answer)
		return classifyFallback
	}
	return applyMultiStepGate(c, goal)
}

// sequencingPhrases mark a goal as explicitly multi-step.
var sequencingPhrases = []string{
	"then", "after that", "and then", "followed by",
	"step by step", "before that", "afterwards",
}

// looksMultiStep is the code-side gate for multi_step: the classifier may
// suggest a plan, but only an explicitly sequential or long goal gets one.
// (>40 words, or a sequencing phrase)
func looksMultiStep(goal string) bool {
	norm := strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == ' ' {
			return r
		}
		return ' '
	}, strings.ToLower(goal))
	if len(strings.Fields(norm)) > 40 {
		return true
	}
	g := " " + norm + " "
	for _, p := range sequencingPhrases {
		if strings.Contains(g, " "+p+" ") {
			return true
		}
	}
	return false
}

// applyMultiStepGate vetoes multi_step when the goal doesn't look multi-step.
func applyMultiStepGate(c task.ClassificationResult, goal string) task.ClassificationResult {
	if c.MultiStep && !looksMultiStep(goal) {
		c.MultiStep = false
	}
	return c
}
