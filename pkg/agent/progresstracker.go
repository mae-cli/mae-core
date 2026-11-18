package agent

import "fmt"

// Detects loops where the model repeats the same call and
// gets the same result.
type progressTracker struct {
	seen  map[string]int // call+result fingerprint -> times observed
	stuck int
	limit int
}

func newProgressTracker(limit int) *progressTracker {
	return &progressTracker{seen: make(map[string]int), limit: limit}
}

// Records a call/result pair. Same call AND same result as before is
// no progress (same call with a different result, e.g. re-running tests after
// an edit, is legitimate). Repeats get a nudge appended to the result.
func (p *progressTracker) observe(name string, args []byte, result string) (string, bool) {
	key := name + "\x00" + string(args) + "\x00" + result
	p.seen[key]++
	if p.seen[key] == 1 {
		return result, true
	}
	return result + "\n\nnote: this identical call already returned this identical result. Change your approach or report the failure.", false
}

// Updates the stuck counter and errors once the limit is hit.
func (p *progressTracker) endTurn(progressed bool) error {
	if progressed {
		p.stuck = 0
		return nil
	}
	p.stuck++
	if p.stuck >= p.limit {
		return fmt.Errorf("agent stuck: %d consecutive turns with no new tool results", p.stuck)
	}
	return nil
}
