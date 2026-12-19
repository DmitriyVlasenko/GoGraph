package index

import (
	"flag"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/DmitriyVlasenko/GoGraph/internal/graph"
)

var update = flag.Bool("update", false, "rewrite golden files in testdata/")

const fixtureDir = "../../testdata/fixture"

var fixture struct {
	once sync.Once
	g    *graph.Graph
	rep  *Report
	err  error
}

// loadFixture indexes testdata/fixture once per test binary.
func loadFixture(t *testing.T) (*graph.Graph, *Report) {
	t.Helper()
	fixture.once.Do(func() { fixture.g, fixture.rep, fixture.err = Build(fixtureDir) })
	if fixture.err != nil {
		t.Fatalf("Build(%s): %v", fixtureDir, fixture.err)
	}
	return fixture.g, fixture.rep
}

func TestGolden(t *testing.T) {
	g, _ := loadFixture(t)
	got := Dump(g)
	golden := filepath.Join("testdata", "fixture.golden")
	if *update {
		if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("%v (run: go test ./internal/index -run TestGolden -update)", err)
	}
	if got != string(want) {
		gl, wl := strings.Split(got, "\n"), strings.Split(string(want), "\n")
		var missing, extra []string
		for _, l := range wl {
			if !slices.Contains(gl, l) {
				missing = append(missing, l)
			}
		}
		for _, l := range gl {
			if !slices.Contains(wl, l) {
				extra = append(extra, l)
			}
		}
		t.Fatalf("graph differs from %s\nmissing:\n  %s\nunexpected:\n  %s\nIf the change is intended, check each line against the fixture source, then rerun with -update.",
			golden, strings.Join(missing, "\n  "), strings.Join(extra, "\n  "))
	}
}

func TestReport(t *testing.T) {
	_, rep := loadFixture(t)
	if rep.Module != "example.com/fixture" {
		t.Errorf("Module = %q", rep.Module)
	}
	if filepath.Base(rep.Root) != "fixture" {
		t.Errorf("Root = %q", rep.Root)
	}
	if rep.ErrorCount != 0 || rep.Unresolved != 0 {
		t.Errorf("fixture must load cleanly: %d errors %v, %d unresolved", rep.ErrorCount, rep.Errors, rep.Unresolved)
	}
	// shapes, shapes_test, boxes, the root package, log, cmd/demo
	if rep.Packages != 6 {
		t.Errorf("Packages = %d, want 6", rep.Packages)
	}
	for _, f := range []string{"go.mod", "shapes/shape_test.go", "shapes/example_test.go", "fixture.go"} {
		if !slices.Contains(rep.Files, f) {
			t.Errorf("Files lacks %s: %v", f, rep.Files)
		}
	}
}

func TestInvariants(t *testing.T) {
	g, _ := loadFixture(t)
	checkInvariants(t, g)
}

// checkInvariants asserts structural properties every built graph must have.
func checkInvariants(t *testing.T, g *graph.Graph) {
	t.Helper()
	type key struct {
		from, to graph.NodeID
		kind     graph.EdgeKind
		line     int32
	}
	seen := map[key]bool{}
	for _, e := range g.Edges {
		k := key{e.From, e.To, e.Kind, e.Line}
		if seen[k] {
			t.Errorf("duplicate edge %s %s -> %s @%d", e.Kind, g.Node(e.From).QName, g.Node(e.To).QName, e.Line)
		}
		seen[k] = true
		if g.Node(e.From).External {
			t.Errorf("edge leaves an external node: %s %s -> %s", e.Kind, g.Node(e.From).QName, g.Node(e.To).QName)
		}
	}
	for _, n := range g.Nodes[1:] {
		switch {
		case n.External && (n.File != "" || n.Line != 0):
			t.Errorf("external node %s has a location %s:%d", n.QName, n.File, n.Line)
		case !n.External && n.Kind != graph.KindPackage && (n.File == "" || n.Line <= 0 || n.EndLine < n.Line):
			t.Errorf("module node %s has a bad location %s:%d-%d", n.QName, n.File, n.Line, n.EndLine)
		}
	}
}
