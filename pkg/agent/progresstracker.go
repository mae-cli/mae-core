package agent

import "fmt"

// Detects loops where the model repeats the same call verbatim.
// The 2nd identical call (same tool + same args) fails the step.
type progressTracker struct {
	seen  map[string]int // tool+args fingerprint -> times observed
	stuck int
	limit int
}

func newProgressTracker(limit int) *progressTracker {
	return &progressTracker{seen: make(map[string]int), limit: limit}
}

// Records one executed tool call. A repeated identical call (same tool,
// same args) is a loop: the 2nd occurrence returns an error that fails the
// step. This counts every executed call, including ones that needed no
// approval (read-only tools never ask).
func (p *progressTracker) observe(name string, args []byte) error {
	key := name + "\x00" + string(args)
	p.seen[key]++
	if p.seen[key] >= 2 {
		return fmt.Errorf("repeated identical call to %q with the same arguments (call #%d): change your approach or report the failure plainly", name, p.seen[key])
	}
	return nil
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
