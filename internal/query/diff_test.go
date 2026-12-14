package query

import (
	"reflect"
	"slices"
	"testing"

	"github.com/DmitriyVlasenko/GoGraph/internal/gitdiff"
	"github.com/DmitriyVlasenko/GoGraph/internal/graph"
)

// a.go, by line:
//
//	 1 package p
//	 3 type S struct {      S 3-6
//	 4     A int            S.A 4
//	 5     B int            S.B 5
//	 6 }
//	 8 type P struct{ X int }   P 8, P.X 8
//	10 func (S) M() {       S.M 10-12
//	12 }
//	14 func F() {           F 14-18
//	18 }
//
// a_test.go: TestF 3-5, calling F.
func TestChanges(t *testing.T) {
	const pkg = "example.com/p"
	g := graph.New(pkg)
	p := g.AddNode(graph.Node{Kind: graph.KindPackage, QName: pkg, Pkg: pkg, Name: "p"})
	file := func(name string, end int32) graph.NodeID {
		id := g.AddNode(graph.Node{Kind: graph.KindFile, QName: "file:" + name, Pkg: pkg, File: name, Line: 1, EndLine: end})
		g.AddEdge(graph.Edge{From: p, To: id, Kind: graph.EdgeContains})
		return id
	}
	decl := func(parent graph.NodeID, kind graph.Kind, qname, f string, line, end int32) graph.NodeID {
		id := g.AddNode(graph.Node{Kind: kind, QName: pkg + "." + qname, Name: qname, Pkg: pkg, File: f, Line: line, EndLine: end, Test: f == "a_test.go"})
		g.AddEdge(graph.Edge{From: parent, To: id, Kind: graph.EdgeContains})
		return id
	}
	a, at := file("a.go", 18), file("a_test.go", 5)
	s := decl(a, graph.KindStruct, "S", "a.go", 3, 6)
	sa := decl(s, graph.KindField, "S.A", "a.go", 4, 4)
	decl(s, graph.KindField, "S.B", "a.go", 5, 5)
	// The field comes first, so that only the tie rule, not the order, picks P.
	px := g.AddNode(graph.Node{Kind: graph.KindField, QName: pkg + ".P.X", Name: "X", Pkg: pkg, File: "a.go", Line: 8, EndLine: 8})
	pp := decl(a, graph.KindStruct, "P", "a.go", 8, 8)
	g.AddEdge(graph.Edge{From: pp, To: px, Kind: graph.EdgeContains})
	decl(s, graph.KindMethod, "S.M", "a.go", 10, 12)
	f := decl(a, graph.KindFunc, "F", "a.go", 14, 18)
	tf := decl(at, graph.KindFunc, "TestF", "a_test.go", 3, 5)
	g.AddEdge(graph.Edge{From: tf, To: f, Kind: graph.EdgeCalls, Line: 4})
	e := New(g, "")
	h := func(start, count int) gitdiff.Hunk { return gitdiff.Hunk{Start: start, Count: count} }

	names := func(ids []graph.NodeID) []string {
		var out []string
		for _, id := range ids {
			out = append(out, e.Name(id))
		}
		return out
	}
	for _, c := range []struct {
		name    string
		hunks   []gitdiff.Hunk
		want    []string
		outside []string
	}{
		{"a field, not its struct", []gitdiff.Hunk{h(4, 1)}, []string{"p.S.A"}, nil},
		{"a one-line struct, not its field", []gitdiff.Hunk{h(8, 1)}, []string{"p.P"}, nil},
		{"the struct header folds its field and method", []gitdiff.Hunk{h(3, 2), h(11, 1)}, []string{"p.S"}, nil},
		{"a deletion inside F", []gitdiff.Hunk{h(15, 0)}, []string{"p.F"}, nil},
		{"a deletion between M and F", []gitdiff.Hunk{h(12, 0)}, nil, []string{"a.go:12"}},
		{"a blank line between declarations", []gitdiff.Hunk{h(13, 1)}, nil, []string{"a.go:13"}},
		{"a hunk across M's end and F's start", []gitdiff.Hunk{h(12, 3)}, []string{"p.F", "p.S.M"}, nil},
	} {
		got := e.Changes([]gitdiff.File{{Path: "a.go", Hunks: c.hunks}})
		if !slices.Equal(names(got.Targets), c.want) || !slices.Equal(got.Outside, c.outside) || got.Files != 1 {
			t.Errorf("%s: targets %v outside %v files %d, want %v %v 1", c.name, names(got.Targets), got.Outside, got.Files, c.want, c.outside)
		}
	}

	got := e.Changes([]gitdiff.File{
		{Path: "a.go", New: true},
		{Path: "a_test.go", Hunks: []gitdiff.Hunk{h(4, 1)}},
		{Path: "b.go", Hunks: []gitdiff.Hunk{h(1, 1)}},
		{Path: "c.go", Deleted: true},
		{Path: "go.mod", Hunks: []gitdiff.Hunk{h(3, 1)}},
		{Path: "mode.go"}, // not in the graph either way
	})
	want := Changes{
		Targets:   []graph.NodeID{f, pp, s, tf}, // untracked a.go: every top-level declaration
		Files:     2,
		Deleted:   []string{"c.go"},
		Unindexed: []string{"b.go", "mode.go"},
		Other:     1,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("mixed files:\ngot  %+v %v\nwant %+v %v", got, names(got.Targets), want, names(want.Targets))
	}

	// A changed test is a test to run; what it calls is not affected by it.
	im := e.Impact([]graph.NodeID{tf, sa}, 3)
	if !slices.Equal(im.Tests, []graph.NodeID{tf}) || len(im.Direct) != 0 {
		t.Errorf("impact of TestF and S.A: tests %v direct %v", names(im.Tests), im.Direct)
	}
}
