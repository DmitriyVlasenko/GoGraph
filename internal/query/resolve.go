package query

import (
	"slices"
	"strings"

	"github.com/DmitriyVlasenko/GoGraph/internal/graph"
)

// maxCandidates caps the candidates listed for an ambiguous name.
const maxCandidates = 10

// Resolution is the outcome of resolving user input to one node.
type Resolution struct {
	Input     string
	ID        graph.NodeID   // the node, when the input is unambiguous
	Ambiguous []graph.NodeID // candidates, when it is not (at most maxCandidates, sorted)
	Total     int            // number of ambiguous candidates before capping
	Suggest   []graph.NodeID // near misses, when nothing matched (at most 3)
}

// OK reports whether the input named exactly one node.
func (r Resolution) OK() bool { return r.ID != 0 }

// Resolve maps a name typed by an agent to a node. In order:
//  1. identity QName ("example.com/fixture/shapes.Total", "file:shapes/shape.go");
//  2. display name ("shapes.Total");
//  3. normalized name, ignoring pointer-receiver punctuation ("shapes.Square.Area");
//  4. a unique suffix on a segment boundary ("Square.Area", "Total", "demo.main").
//
// Several matches at the first step that has any yield an ambiguity, never a
// guess.
func (e *Engine) Resolve(input string) Resolution {
	in := strings.TrimSpace(input)
	r := Resolution{Input: in}
	if in == "" {
		return r
	}
	if id, ok := e.G.Lookup(in); ok {
		r.ID = id
		return r
	}
	if id, ok := e.byDisplay[in]; ok {
		r.ID = id
		return r
	}
	n := normalize(in)
	var exact, suffix []graph.NodeID
	for i := 1; i < len(e.norm); i++ {
		id := graph.NodeID(i)
		if e.Node(id).Kind == graph.KindFile {
			continue
		}
		d := e.norm[i]
		switch {
		case d == n:
			exact = append(exact, id)
		case strings.HasSuffix(d, n) && (d[len(d)-len(n)-1] == '.' || d[len(d)-len(n)-1] == '/'):
			suffix = append(suffix, id)
		}
	}
	for _, set := range [][]graph.NodeID{exact, suffix} {
		switch len(set) {
		case 0:
			continue
		case 1:
			r.ID = set[0]
		default:
			e.sortByName(set)
			r.Total = len(set)
			r.Ambiguous = set[:min(len(set), maxCandidates)]
		}
		return r
	}
	r.Suggest = e.suggest(in)
	return r
}

// suggest returns up to 3 module symbols whose names are close to in.
func (e *Engine) suggest(in string) []graph.NodeID {
	want := strings.ToLower(in)
	if i := strings.LastIndexAny(want, "./"); i >= 0 {
		want = want[i+1:]
	}
	type scored struct {
		id   graph.NodeID
		dist int
	}
	var best []scored
	for i := 1; i < len(e.G.Nodes); i++ {
		n := &e.G.Nodes[i]
		if n.External || !isSymbol(n) {
			continue
		}
		name := strings.ToLower(n.Name)
		d := editDistance(name, want, 2)
		if d > 2 && !strings.Contains(name, want) {
			continue
		}
		best = append(best, scored{graph.NodeID(i), d})
	}
	slices.SortFunc(best, func(a, b scored) int {
		if a.dist != b.dist {
			return a.dist - b.dist
		}
		return e.compare(a.id, b.id)
	})
	var out []graph.NodeID
	for _, s := range best[:min(3, len(best))] {
		out = append(out, s.id)
	}
	return out
}

// editDistance is the Levenshtein distance between a and b, or limit+1 once
// it is known to exceed limit.
func editDistance(a, b string, limit int) int {
	if d := len(a) - len(b); d > limit || -d > limit {
		return limit + 1
	}
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		rowMin := cur[0]
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
			rowMin = min(rowMin, cur[j])
		}
		if rowMin > limit {
			return limit + 1
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}
