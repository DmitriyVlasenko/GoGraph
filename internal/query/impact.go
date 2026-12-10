package query

import (
	"cmp"
	"slices"

	"gograph/internal/graph"
)

// Hit is a symbol affected by a change, at its distance from the targets.
type Hit struct {
	ID    graph.NodeID
	Depth int
	Iface bool // reached only through an interface method
}

// Impact is the blast radius of changing a set of symbols.
type Impact struct {
	Targets    []graph.NodeID
	Direct     []Hit    // depth 1, non-test
	Transitive []Hit    // depth 2+, non-test
	Packages   []string // display paths of packages with affected non-test code
	Tests      []graph.NodeID
	Depth      int
}

// Impact walks callers and users (calls and references, in reverse) from
// the targets up to depth (1..5, default 3), along with types that embed an
// affected type and types that implement an affected interface.
//
// The walk also starts from what a target brings along: the fields and
// methods of a type, and the interface methods a method implements, so that
// callers through an interface count ([iface]).
func (e *Engine) Impact(targets []graph.NodeID, depth int) Impact {
	if depth <= 0 {
		depth = 3
	}
	depth = min(depth, 5)
	r := Impact{Targets: targets, Depth: depth}
	dist := map[graph.NodeID]int{}
	iface := map[graph.NodeID]bool{}
	var frontier []graph.NodeID
	seed := func(id graph.NodeID, viaIface bool) {
		if _, ok := dist[id]; !ok {
			dist[id] = 0
			iface[id] = viaIface
			frontier = append(frontier, id)
		}
	}
	for _, t := range targets {
		seed(t, false)
		for _, m := range e.children(t) {
			if k := e.Node(m).Kind; k == graph.KindMethod || k == graph.KindField {
				seed(m, false)
			}
		}
	}
	for _, id := range slices.Clone(frontier) {
		for _, im := range e.InterfaceMethods(id) {
			seed(im, true)
		}
	}
	for d := 1; d <= depth && len(frontier) > 0; d++ {
		var next []graph.NodeID
		for _, id := range frontier {
			for ed := range e.G.In(id) {
				switch ed.Kind {
				case graph.EdgeCalls, graph.EdgeReferences:
				case graph.EdgeEmbeds: // a type embedding a changed type changes with it
				case graph.EdgeImplements: // implementations of a changed interface
				default:
					continue
				}
				if _, ok := dist[ed.From]; ok {
					continue
				}
				dist[ed.From] = d
				iface[ed.From] = iface[id]
				next = append(next, ed.From)
			}
		}
		frontier = next
	}

	pkgs := map[string]bool{}
	for id, d := range dist {
		n := e.Node(id)
		if d == 0 || n.Kind == graph.KindPackage {
			if d > 0 {
				pkgs[e.PkgName(n.QName)] = true
			}
			continue
		}
		if n.Test {
			r.Tests = append(r.Tests, id)
			continue
		}
		pkgs[e.PkgName(n.Pkg)] = true
		h := Hit{id, d, iface[id]}
		if d == 1 {
			r.Direct = append(r.Direct, h)
		} else {
			r.Transitive = append(r.Transitive, h)
		}
	}
	byDepth := func(a, b Hit) int {
		if c := cmp.Compare(a.Depth, b.Depth); c != 0 {
			return c
		}
		return e.compare(a.ID, b.ID)
	}
	slices.SortFunc(r.Direct, byDepth)
	slices.SortFunc(r.Transitive, byDepth)
	e.sortByName(r.Tests)
	for p := range pkgs {
		r.Packages = append(r.Packages, p)
	}
	slices.Sort(r.Packages)
	return r
}
