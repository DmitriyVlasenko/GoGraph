package query

import (
	"slices"
	"strings"

	"github.com/DmitriyVlasenko/GoGraph/internal/graph"
)

// Program describes source dependencies of a main function, including
// callbacks. Membership is not a claim about execution or deployment.
type Program struct {
	Main     graph.NodeID
	Symbols  []graph.NodeID
	Sites    []graph.Site
	Packages []string
	// Possible records the weakest dispatch on the strongest known path.
	Possible map[graph.NodeID]graph.EdgeFlag
}

// Dispatch confidence degrades along a path: static (0), resolved dynamic,
// then unresolved interface fallback. A later fallback must not be hidden
// behind an earlier resolved dispatch.
func pathMark(mark, flags graph.EdgeFlag) graph.EdgeFlag {
	combined := mark | flags
	if combined&graph.FlagHeuristic != 0 {
		return graph.FlagHeuristic
	}
	return combined & graph.FlagDynamic
}

// Programs returns the module's commands in display order. Restrict each
// walk to production imports: VTA sees tests and other binaries too.
func (e *Engine) Programs() []Program {
	var roots []graph.NodeID
	initial := make(map[string][]graph.NodeID)
	for i := range e.G.Nodes[1:] {
		n := &e.G.Nodes[i+1]
		if n.Test || n.External {
			continue
		}
		if n.Kind == graph.KindFunc && n.Name == "main" {
			if pkg, ok := e.G.Lookup(n.Pkg); ok && e.Node(pkg).Name == "main" {
				roots = append(roots, n.ID)
			}
		}
		if n.Kind == graph.KindVar || n.Kind == graph.KindFunc && strings.HasPrefix(n.QName, n.Pkg+".init.") {
			initial[n.Pkg] = append(initial[n.Pkg], n.ID)
		}
	}
	e.sortByName(roots)
	var programs []Program
	bridges := map[graph.NodeID][]graph.NodeID{}
	for _, root := range roots {
		p := Program{Main: root, Possible: make(map[graph.NodeID]graph.EdgeFlag)}
		var work []graph.NodeID
		add := func(id graph.NodeID, mark graph.EdgeFlag) {
			if prev, seen := p.Possible[id]; !seen {
				p.Symbols = append(p.Symbols, id)
			} else if prev <= mark {
				return
			}
			// A later stronger path upgrades this node and its descendants.
			p.Possible[id] = mark
			work = append(work, id)
		}
		add(root, 0)
		imports := map[string]bool{}
		pkg, _ := e.G.Lookup(e.Node(root).Pkg)
		queue := []graph.NodeID{pkg}
		for i := 0; i < len(queue); i++ {
			n := e.Node(queue[i])
			if imports[n.Pkg] || n.External || n.Test {
				continue
			}
			imports[n.Pkg] = true
			for _, id := range initial[n.Pkg] {
				add(id, 0)
			}
			for ed := range e.G.Out(n.ID, graph.EdgeImports) {
				if !ed.Has(graph.FlagTest) {
					queue = append(queue, ed.To)
				}
			}
		}
		reached := map[string]bool{}
		for i := 0; i < len(work); i++ {
			id := work[i]
			reached[e.Node(id).Pkg] = true
			e.ProgramEdges(id, bridges, func(ed graph.Edge) {
				if imports[e.Node(ed.To).Pkg] {
					add(ed.To, pathMark(p.Possible[id], ed.Flags))
				}
			})
		}
		for _, s := range e.G.Sites {
			if _, seen := p.Possible[s.Owner]; seen {
				p.Sites = append(p.Sites, s)
			}
		}
		for path := range reached {
			p.Packages = append(p.Packages, e.PkgName(path))
		}
		slices.Sort(p.Packages)
		programs = append(programs, p)
	}
	return programs
}

// ProgramEdges visits production calls, references and registrations. A
// modeled gRPC handler is reached from its registration, not from merely
// importing its descriptor or from the union of all registered receivers.
// Interface fallback is local to this walk, not persisted in the graph.
func (e *Engine) ProgramEdges(id graph.NodeID, bridges map[graph.NodeID][]graph.NodeID, visit func(graph.Edge)) {
	for ed := range e.G.Out(id, graph.EdgeCalls, graph.EdgeReferences, graph.EdgeRegisters) {
		n := e.Node(ed.To)
		if ed.Has(graph.FlagTest) || n.External || n.Test || (n.Kind != graph.KindFunc && n.Kind != graph.KindMethod) {
			continue
		}
		if ed.Kind == graph.EdgeReferences && ed.Has(graph.FlagRPCWiring) ||
			ed.Has(graph.FlagDynamic) && e.rpcWired[siteKey{id, ed.Line, n.Name}] {
			continue
		}
		visit(ed)
		if ed.Kind != graph.EdgeCalls || ed.Has(graph.FlagDynamic) || !e.IsInterfaceMethod(ed.To) || e.Resolved(ed) {
			continue
		}
		impl, ok := bridges[ed.To]
		if !ok {
			impl = e.Implementations(ed.To)
			bridges[ed.To] = impl
		}
		for _, to := range impl {
			if to != id && !e.Node(to).Test && !e.Node(to).External {
				possible := ed
				possible.To = to
				possible.Flags |= graph.FlagHeuristic
				visit(possible)
			}
		}
	}
}
