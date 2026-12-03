package tools

import (
	"math"
	"sort"
	"strings"
)

var serverFiller = map[string]bool{"mcp": true, "server": true}

// Generic read-action verbs: on score ties, tools named search/list/query/
// fetch/read rank above meta or mutation tools, so a server-wide listing
// surfaces the tools you'd actually use to inspect data first.
var readVerbs = map[string]bool{
	"search": true, "list": true, "query": true, "fetch": true, "read": true, "find": true,
}

func isReadTool(nameTokens map[string]bool) bool {
	for w := range nameTokens {
		if readVerbs[w] {
			return true
		}
	}
	return false
}

func tokens(s string) []string {
	f := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9')
	})
	out := make([]string, 0, len(f))
	for _, w := range f {
		w = strings.TrimSuffix(w, "s") // crude stem, applied to both sides
		if len(w) >= 3 {
			out = append(out, w)
		}
	}
	return out
}

func set(ws []string, skip map[string]bool) map[string]bool {
	m := make(map[string]bool, len(ws))
	for _, w := range ws {
		if !skip[w] {
			m[w] = true
		}
	}
	return m
}

func rank(query string, ts []Tool) []Tool {
	q := tokens(query)
	if len(q) == 0 || len(ts) == 0 {
		return nil
	}

	type entry struct {
		t      Tool
		server map[string]bool
		name   map[string]bool
		desc   string
	}
	df := map[string]int{} // how many tools' names contain each word
	es := make([]entry, 0, len(ts))
	for _, t := range ts {
		server, name, _ := strings.Cut(t.Name(), "__")
		e := entry{
			t:      t,
			server: set(tokens(server), serverFiller),
			name:   set(tokens(name), nil),
			desc:   strings.ToLower(t.Description()),
		}
		for w := range e.name {
			df[w]++
		}
		es = append(es, e)
	}
	// Words shared by many tools (create, list, get) get a low weight.
	idf := func(w string) float64 {
		return math.Log(1 + float64(len(ts))/float64(1+df[w]))
	}

	type scored struct {
		t  Tool
		s  float64
		d  bool // destructive: sorts last on score ties
		rv bool // read-verb name: sorts above meta/mutation tools on ties
	}
	var hits []scored
	for _, e := range es {
		score, distinct, serverHit := 0.0, 0, false
		for _, w := range q {
			// Additive, not exclusive: a server hit qualifies the tool, and
			// name/description matches still break ties so e.g. "github
			// database" ranks the matching tools above the rest.
			if e.server[w] {
				score += 5
				serverHit = true
				distinct++
			}
			if e.name[w] {
				score += idf(w)
				distinct++
			}
			if len(w) >= 4 && strings.Contains(e.desc, w) {
				score += 0.3 * idf(w)
			}
		}
		// A server hit is a strong signal alone; otherwise require two
		// distinct name matches so a lone "create" can't pull anything in.
		if serverHit || distinct >= 2 {
			hits = append(hits, scored{e.t, score, e.t.Destructive(), isReadTool(e.name)})
		}
	}
	// Score first; on ties, read-only tools outrank destructive ones, and
	// read-verb tools outrank meta ones, so discovery never leads with
	// create/delete-style tools.
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].s != hits[j].s {
			return hits[i].s > hits[j].s
		}
		if hits[i].d != hits[j].d {
			return !hits[i].d
		}
		return hits[i].rv && !hits[j].rv
	})

	out := make([]Tool, len(hits))
	for i, h := range hits {
		out[i] = h.t
	}
	return out
}
