package query

import (
	"testing"

	"github.com/DmitriyVlasenko/GoGraph/internal/graph"
)

func TestDispatchConfidenceAlongPaths(t *testing.T) {
	const pkg = "example.com/dispatch"
	g := graph.New(pkg)
	g.AddNode(graph.Node{Kind: graph.KindPackage, QName: pkg, Pkg: pkg, Name: "main"})
	function := func(name string) graph.NodeID {
		return g.AddNode(graph.Node{Kind: graph.KindFunc, QName: pkg + "." + name, Pkg: pkg, Name: name})
	}
	main := function("main")
	resolved := function("resolved")
	unresolved := function("unresolved")
	leaf := function("leaf")
	alternative := function("alternative")
	shared := function("shared")
	call := func(from, to graph.NodeID, flags graph.EdgeFlag) {
		g.AddEdge(graph.Edge{From: from, To: to, Kind: graph.EdgeCalls, Flags: flags})
	}
	call(main, resolved, graph.FlagDynamic)
	call(resolved, unresolved, graph.FlagHeuristic)
	call(unresolved, leaf, 0)
	call(resolved, shared, graph.FlagHeuristic)
	call(main, alternative, graph.FlagDynamic)
	call(alternative, shared, 0)

	e := New(g, "")
	p := e.Programs()[0]
	for _, marks := range []map[graph.NodeID]graph.EdgeFlag{p.Possible, e.RequestCalls(p, main).Mark} {
		for id, want := range map[graph.NodeID]graph.EdgeFlag{
			resolved: graph.FlagDynamic, unresolved: graph.FlagHeuristic, leaf: graph.FlagHeuristic, shared: graph.FlagDynamic,
		} {
			if got, ok := marks[id]; !ok || got != want {
				t.Errorf("%s reached=%v mark=%v, want %v", g.Node(id).Name, ok, got, want)
			}
		}
	}
}
