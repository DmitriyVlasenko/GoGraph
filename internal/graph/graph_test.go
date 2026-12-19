package graph

import (
	"slices"
	"testing"
)

// mod is the fixture module path. QNames are identities, so they carry the
// full import path; display shortening is render's job.
const mod = "example.com/fixture/"

// shapes builds a tiny graph mirroring part of testdata/fixture.
func shapes(t *testing.T) (*Graph, map[string]NodeID) {
	t.Helper()
	g := New("example.com/fixture")
	ids := map[string]NodeID{}
	for _, n := range []Node{
		{Kind: KindPackage, Name: "shapes", QName: mod + "shapes", Pkg: mod + "shapes"},
		{Kind: KindInterface, Name: "Shape", QName: mod + "shapes.Shape", Pkg: mod + "shapes", Exported: true},
		{Kind: KindStruct, Name: "Circle", QName: mod + "shapes.Circle", Pkg: mod + "shapes", Exported: true},
		{Kind: KindMethod, Name: "Area", QName: mod + "shapes.Circle.Area", Pkg: mod + "shapes", Exported: true},
		{Kind: KindFunc, Name: "Total", QName: mod + "shapes.Total", Pkg: mod + "shapes", Exported: true},
		{Kind: KindInterface, Name: "Stringer", QName: "fmt.Stringer", Pkg: "fmt", External: true},
	} {
		ids[n.QName] = g.AddNode(n)
	}
	g.AddEdge(Edge{From: ids[mod+"shapes"], To: ids[mod+"shapes.Circle"], Kind: EdgeContains})
	g.AddEdge(Edge{From: ids[mod+"shapes.Circle"], To: ids[mod+"shapes.Circle.Area"], Kind: EdgeContains})
	g.AddEdge(Edge{From: ids[mod+"shapes.Circle"], To: ids[mod+"shapes.Shape"], Kind: EdgeImplements})
	g.AddEdge(Edge{From: ids[mod+"shapes.Circle"], To: ids["fmt.Stringer"], Kind: EdgeImplements})
	g.AddEdge(Edge{From: ids[mod+"shapes.Total"], To: ids[mod+"shapes.Circle.Area"], Kind: EdgeCalls, Flags: FlagDynamic, Line: 24})
	return g, ids
}

func qnames(g *Graph, es []Edge, to bool) []string {
	var out []string
	for _, e := range es {
		id := e.From
		if to {
			id = e.To
		}
		out = append(out, g.Node(id).QName)
	}
	return out
}

func TestAddNodeIsIdempotentByQName(t *testing.T) {
	g, ids := shapes(t)
	again := g.AddNode(Node{Kind: KindInterface, QName: "fmt.Stringer", External: true})
	if again != ids["fmt.Stringer"] {
		t.Fatalf("re-adding fmt.Stringer: got id %d, want %d", again, ids["fmt.Stringer"])
	}
	if got, want := len(g.Nodes)-1, 6; got != want {
		t.Fatalf("node count = %d, want %d", got, want)
	}
}

// A module package named like a std package must not merge with it: this is
// why identity uses the full import path (fixture log/log.go).
func TestSameDisplayNameDifferentIdentity(t *testing.T) {
	g := New("example.com/fixture")
	std := g.AddNode(Node{Kind: KindFunc, Name: "Println", QName: "log.Println", Pkg: "log", External: true})
	own := g.AddNode(Node{Kind: KindFunc, Name: "Println", QName: mod + "log.Println", Pkg: mod + "log"})
	if std == own {
		t.Fatal("module log.Println merged with std log.Println")
	}
}

func TestLookupAndNode(t *testing.T) {
	g, ids := shapes(t)
	id, ok := g.Lookup(mod + "shapes.Circle.Area")
	if !ok || id != ids[mod+"shapes.Circle.Area"] {
		t.Fatalf("Lookup = %d,%v", id, ok)
	}
	if n := g.Node(id); n.Name != "Area" || n.ID != id {
		t.Fatalf("Node(%d) = %+v", id, n)
	}
	if g.Node(0) != nil || g.Node(999) != nil {
		t.Fatal("Node must return nil for invalid IDs")
	}
	if _, ok := g.Lookup("shapes.Circle.Area"); ok {
		t.Fatal("Lookup must not match the display form; resolution is query's job")
	}
}

func TestOutInFilterByKind(t *testing.T) {
	g, ids := shapes(t)
	circle := ids[mod+"shapes.Circle"]

	impl := qnames(g, slices.Collect(g.Out(circle, EdgeImplements)), true)
	slices.Sort(impl)
	if want := []string{mod + "shapes.Shape", "fmt.Stringer"}; !slices.Equal(impl, want) {
		t.Fatalf("Circle implements %v, want %v", impl, want)
	}
	if all := slices.Collect(g.Out(circle)); len(all) != 3 {
		t.Fatalf("Circle has %d outgoing edges, want 3", len(all))
	}
	callers := slices.Collect(g.In(ids[mod+"shapes.Circle.Area"], EdgeCalls))
	if len(callers) != 1 || !callers[0].Has(FlagDynamic) || callers[0].Line != 24 {
		t.Fatalf("callers of Circle.Area = %+v", callers)
	}
	if got := slices.Collect(g.In(0)); got != nil {
		t.Fatalf("In(0) = %v, want nothing", got)
	}
}

func TestBuildIndexesRestoresDecodedGraph(t *testing.T) {
	g, ids := shapes(t)
	// Simulate a decode: only exported fields survive.
	d := &Graph{Module: g.Module, Nodes: slices.Clone(g.Nodes), Edges: slices.Clone(g.Edges)}
	d.BuildIndexes()
	if id, ok := d.Lookup(mod + "shapes.Total"); !ok || id != ids[mod+"shapes.Total"] {
		t.Fatalf("Lookup after BuildIndexes = %d,%v", id, ok)
	}
	if n := len(slices.Collect(d.In(ids[mod+"shapes.Shape"], EdgeImplements))); n != 1 {
		t.Fatalf("implementers of Shape after BuildIndexes = %d, want 1", n)
	}
}

func TestStats(t *testing.T) {
	g, _ := shapes(t)
	s := g.Stats()
	if s.Nodes != 6 || s.Edges != 5 {
		t.Fatalf("Stats = %d nodes %d edges, want 6, 5", s.Nodes, s.Edges)
	}
	if s.Symbols != 4 { // Shape, Circle, Circle.Area, Total; not the package, not fmt.Stringer
		t.Fatalf("Symbols = %d, want 4", s.Symbols)
	}
	if s.ByEdge[EdgeImplements] != 2 || s.ByKind[KindInterface] != 2 {
		t.Fatalf("ByEdge/ByKind wrong: %+v", s)
	}
}

func TestEdgeFlagString(t *testing.T) {
	if got := (FlagGo | FlagTest).String(); got != "go,test" {
		t.Fatalf("(FlagGo|FlagTest).String() = %q", got)
	}
	if got := EdgeFlag(0).String(); got != "" {
		t.Fatalf("EdgeFlag(0).String() = %q", got)
	}
	all := FlagDynamic | FlagGo | FlagDefer | FlagPointer | FlagHeuristic | FlagTest | FlagRPCWiring | FlagSomeArgs
	if got := all.String(); got != "dyn,go,defer,ptr,guess,test,rpc,some" {
		t.Fatalf("all flags = %q; flagNames out of sync with constants", got)
	}
}

func TestKindStrings(t *testing.T) {
	if KindInterface.String() != "interface" || EdgeImplements.String() != "implements" {
		t.Fatal("kind names out of sync with constants")
	}
	if Kind(200).String() != "Kind(200)" || EdgeKind(200).String() != "EdgeKind(200)" {
		t.Fatal("out-of-range kinds must not panic")
	}
}
