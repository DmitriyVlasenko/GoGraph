package query

import (
	"cmp"
	"slices"

	"github.com/DmitriyVlasenko/GoGraph/internal/graph"
)

// RequestCalls keeps the declaration of an interface method alongside
// site-specific dispatch. Program membership alone includes references,
// constructors and initializers and is insufficient for handler traversal.
type RequestCalls struct {
	Out   map[graph.NodeID][]graph.Edge
	Mark  map[graph.NodeID]graph.EdgeFlag
	Reach map[string]int // distinct handlers reaching each package statically
}

func (e *Engine) RequestCalls(p Program, handlers ...graph.NodeID) RequestCalls {
	c := RequestCalls{map[graph.NodeID][]graph.Edge{}, map[graph.NodeID]graph.EdgeFlag{}, map[string]int{}}
	bridges := map[graph.NodeID][]graph.NodeID{}
	roots := map[graph.NodeID]bool{}
	for _, h := range handlers {
		if _, ok := p.Possible[h]; !ok || roots[h] {
			continue
		}
		roots[h] = true
		seen := map[graph.NodeID]bool{}
		packages := map[string]bool{}
		queue := []graph.NodeID{h}
		for i := 0; i < len(queue); i++ {
			id := queue[i]
			if seen[id] {
				continue
			}
			seen[id] = true
			packages[e.Node(id).Pkg] = true
			for ed := range e.G.Out(id, graph.EdgeCalls) {
				if _, ok := p.Possible[ed.To]; ok && ed.Flags&(graph.FlagDynamic|graph.FlagHeuristic|graph.FlagTest) == 0 {
					queue = append(queue, ed.To)
				}
			}
		}
		for pkg := range packages {
			c.Reach[pkg]++
		}
		c.Mark[h] = 0
	}
	var work []graph.NodeID
	for id := range roots {
		work = append(work, id)
	}
	e.sortByName(work)
	for i := 0; i < len(work); i++ {
		id := work[i]
		if _, ok := c.Out[id]; !ok {
			c.Out[id] = nil
			e.ProgramEdges(id, bridges, func(ed graph.Edge) {
				if _, ok := p.Possible[ed.To]; ok && ed.Kind == graph.EdgeCalls {
					c.Out[id] = append(c.Out[id], ed)
				}
			})
			slices.SortFunc(c.Out[id], func(a, b graph.Edge) int {
				return cmp.Or(cmp.Compare(pathMark(0, a.Flags), pathMark(0, b.Flags)), cmp.Compare(a.Line, b.Line), cmp.Compare(e.Node(a.To).QName, e.Node(b.To).QName))
			})
		}
		for _, ed := range c.Out[id] {
			mark := pathMark(c.Mark[id], ed.Flags)
			if old, ok := c.Mark[ed.To]; ok && old <= mark {
				continue
			}
			c.Mark[ed.To] = mark
			work = append(work, ed.To)
		}
	}
	return c
}
