package agent

import (
	"encoding/json"
	"fmt"
)

// Detects loops where the model repeats the same call verbatim.
// The 2nd identical call (same tool + same args) is answered with a nudge
// instead of executing again; the 3rd identical call fails the step.
type progressTracker struct {
	seen  map[string]int // tool+args fingerprint -> times observed
	stuck int
	limit int
}

func newProgressTracker(limit int) *progressTracker {
	return &progressTracker{seen: make(map[string]int), limit: limit}
}

// Records one tool call and returns how many times this exact call (same
// tool + same args) has been seen. The 3rd identical call returns an error
// that fails the step; the 2nd is the caller's cue to nudge instead of
// executing. Every call is counted, including ones that needed no approval
// (read-only tools never ask).
func (p *progressTracker) observe(name string, args []byte) (int, error) {
	key := name + "\x00" + canonicalArgs(args)
	p.seen[key]++
	n := p.seen[key]
	if n >= 3 {
		return n, fmt.Errorf("repeated identical call to %q with the same arguments (call #%d): change your approach or report the failure plainly", name, n)
	}
	return n, nil
}

// canonicalArgs normalises JSON argument key order so semantically identical
// calls fingerprint identically ({"a":1,"b":2} == {"b":2,"a":1}).
func canonicalArgs(args []byte) string {
	var v any
	if err := json.Unmarshal(args, &v); err != nil {
		return string(args)
	}
	b, err := json.Marshal(v)
	if err != nil {
		return string(args)
	}
	return string(b)
}

// Updates the stuck counter and errors once the limit is hit
func (p *progressTracker) endTurn(progressed bool) error {
	if progressed {
		p.stuck = 0
		return nil
	}
	p.stuck++
	if p.stuck >= p.limit {
		return fmt.Errorf("agent stuck: %d consecutive turns with no new tool calls", p.stuck)
	}
	return nil
}
