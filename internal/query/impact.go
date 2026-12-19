package query

import (
	"cmp"
	"slices"
	"strings"
	"unicode"

	"github.com/DmitriyVlasenko/GoGraph/internal/graph"
)

// Hit is a symbol affected by a change, at its distance from the targets.
type Hit struct {
	ID    graph.NodeID
	Depth int
	Iface bool // reached only through an interface method at an unresolved site ([iface])
	Dyn   bool // reached only through a [dyn] call (possible, by data flow), not [iface]
}

// Impact is the blast radius of changing a set of symbols.
type Impact struct {
	Targets    []graph.NodeID
	Direct     []Hit          // depth 1, non-test
	Transitive []Hit          // depth 2+, non-test
	Packages   []string       // display paths of packages with affected non-test code
	Tests      []graph.NodeID // runnable: Test*, Example*, Benchmark*, Fuzz* funcs
	TestCode   []graph.NodeID // other affected declarations in test files (fakes, helpers)
	Depth      int
}

// Impact walks callers and users (calls and references, in reverse) from
// the targets up to depth (1..5, default 3), along with types that embed an
// affected type and types that implement an affected interface.
//
// The walk also starts from what a target brings along: the fields and
// methods of a type, and the interface methods a method implements, so that
// callers through an interface count ([iface]) where VTA did not resolve the
// call site; resolved sites reach the method through [dyn] calls edges. A
// changed interface method directly affects every method implementing it.
// A target that is itself a test function is listed among the tests to run.
func (e *Engine) Impact(targets []graph.NodeID, depth int) Impact {
	depth = ImpactDepth(depth)
	r := Impact{Targets: targets, Depth: depth}
	dist := map[graph.NodeID]int{}
	// How sure a hit is: proven (static edges only), dyn (a [dyn] edge on
	// the way) or iface (an [iface] bridge on the way). Lower is surer; a
	// hit keeps the surest way found at its distance.
	const (
		proven = iota
		dyn
		iface
	)
	how := map[graph.NodeID]int{}
	bridged := map[graph.NodeID]bool{} // interface methods seeded only to reach their callers
	var frontier []graph.NodeID
	seed := func(id graph.NodeID, viaIface bool) {
		if _, ok := dist[id]; !ok {
			dist[id] = 0
			if viaIface {
				how[id] = iface
			}
			bridged[id] = viaIface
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
	// Changing an interface method changes every method implementing it:
	// those are direct hits, and certain ones, not [iface], unless a generic
	// type implements the interface only for some type arguments.
	var implementations []Link
	for _, id := range slices.Clone(frontier) {
		for _, im := range e.InterfaceMethods(id) {
			seed(im, true)
		}
		if e.IsInterfaceMethod(id) {
			implementations = append(implementations, e.implementations(id)...)
		}
	}
	for d := 1; d <= depth && len(frontier) > 0; d++ {
		var next []graph.NodeID
		if d == 1 {
			for _, m := range implementations {
				if _, ok := dist[m.ID]; !ok {
					dist[m.ID] = 1
					if m.Flags&graph.FlagSomeArgs != 0 {
						how[m.ID] = iface
					}
					next = append(next, m.ID)
				}
			}
		}
		for _, id := range frontier {
			for ed := range e.G.In(id) {
				switch ed.Kind {
				case graph.EdgeCalls, graph.EdgeReferences:
				case graph.EdgeEmbeds: // a type embedding a changed type changes with it
				case graph.EdgeImplements: // implementations of a changed interface
				default:
					continue
				}
				if bridged[id] && e.Resolved(ed) {
					continue // VTA resolved this site; it reaches the target as [dyn] or not at all
				}
				h := how[id]
				if ed.Has(graph.FlagDynamic) {
					h = max(h, dyn)
				}
				if ed.Has(graph.FlagSomeArgs) {
					h = max(h, iface) // the instantiations in use may not implement it
				}
				if prev, ok := dist[ed.From]; ok {
					if prev == d && h < how[ed.From] {
						how[ed.From] = h // a surer way at the same distance
					}
					continue
				}
				dist[ed.From] = d
				how[ed.From] = h
				next = append(next, ed.From)
			}
		}
		frontier = next
	}

	pkgs := map[string]bool{}
	for id, d := range dist {
		n := e.Node(id)
		if d == 0 && isTestFunc(n) {
			r.Tests = append(r.Tests, id) // a changed test is a test to run
			continue
		}
		if d == 0 || n.Kind == graph.KindPackage {
			if d > 0 {
				pkgs[e.PkgName(n.QName)] = true
			}
			continue
		}
		if n.Test {
			if isTestFunc(n) {
				r.Tests = append(r.Tests, id)
			} else {
				r.TestCode = append(r.TestCode, id)
			}
			continue
		}
		pkgs[e.PkgName(n.Pkg)] = true
		h := Hit{id, d, how[id] == iface, how[id] == dyn}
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
	e.sortByName(r.TestCode)
	for p := range pkgs {
		r.Packages = append(r.Packages, p)
	}
	slices.Sort(r.Packages)
	return r
}

// ImpactDepth returns the depth Impact walks for a requested one: 1..5,
// 3 when unset.
func ImpactDepth(depth int) int {
	if depth <= 0 {
		return 3
	}
	return min(depth, 5)
}

// isTestFunc reports whether n is a function the go test tool runs:
// TestXxx, ExampleXxx, BenchmarkXxx or FuzzXxx in a _test.go file.
func isTestFunc(n *graph.Node) bool {
	if n.Kind != graph.KindFunc || !strings.HasSuffix(n.File, "_test.go") {
		return false
	}
	for _, p := range []string{"Test", "Example", "Benchmark", "Fuzz"} {
		if rest, ok := strings.CutPrefix(n.Name, p); ok && (rest == "" || !unicode.IsLower(rune(rest[0]))) {
			return true
		}
	}
	return false
}
