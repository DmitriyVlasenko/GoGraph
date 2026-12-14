package store

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/DmitriyVlasenko/GoGraph/internal/graph"
	"github.com/DmitriyVlasenko/GoGraph/internal/version"
)

func sampleGraph() *graph.Graph {
	g := graph.New("example.com/m")
	a := g.AddNode(graph.Node{Kind: graph.KindFunc, Name: "A", QName: "example.com/m.A", File: "a.go", Line: 3, EndLine: 5})
	b := g.AddNode(graph.Node{Kind: graph.KindFunc, Name: "B", QName: "example.com/m.B", File: "a.go", Line: 7, EndLine: 9})
	g.AddEdge(graph.Edge{From: a, To: b, Kind: graph.EdgeCalls, Flags: graph.FlagGo, Line: 4})
	return g
}

// module writes a tiny module tree and returns its root.
func module(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"go.mod":            "module example.com/m\n",
		"go.sum":            "",
		"a.go":              "package m\n",
		"_scratch.go":       "package m\n", // ignored by the go command: not tracked
		".#a.go":            "package m\n", // editor lock file: not tracked
		"sub/b.go":          "package sub\n",
		"sub/b_windows.go":  "package sub\n",
		"sub/notes_test.go": "package sub\n",
		"tools/tools.go":    "//go:build tools\n\npackage tools\n", // go list skips it; we track it
		"testdata/x.go":     "package x\n",
		".hidden/y.go":      "package y\n",
		"_dir/w.go":         "package w\n",
		"vendor/v/v.go":     "package v\n",
		"nested/go.mod":     "module other\n",
		"nested/z.go":       "package z\n",
		"README.md":         "non-Go files are not tracked\n",
	}
	for name, body := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestScan(t *testing.T) {
	root := module(t)
	got, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"a.go", "go.mod", "go.sum", "sub/b.go", "sub/b_windows.go", "sub/notes_test.go", "tools/tools.go"}
	if !slices.Equal(got, want) {
		t.Fatalf("Scan = %v, want %v", got, want)
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	dir := t.TempDir()
	g := sampleGraph()
	g.Sites = []graph.Site{{Kind: "client", Owner: 1, Line: 4, Product: "Kafka", Action: "publish", API: "github.com/segmentio/kafka-go.(*Writer).WriteMessages"}}
	m := &Meta{Module: "example.com/m", Root: "/r", Tool: version.String(), IndexedAt: time.Unix(1700000000, 0).UTC()}
	if err := Save(dir, g, m); err != nil {
		t.Fatal(err)
	}
	got, meta, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(g.Sites, got.Sites) {
		t.Fatalf("client sites after Load = %+v", got.Sites)
	}
	if meta.Format != Format || meta.Nodes != 2 || meta.Edges != 1 || meta.Module != "example.com/m" {
		t.Fatalf("meta = %+v", meta)
	}
	id, ok := got.Lookup("example.com/m.A") // lookup indexes were rebuilt
	if !ok {
		t.Fatal("Lookup after Load failed")
	}
	var calls []graph.Edge
	for e := range got.Out(id, graph.EdgeCalls) {
		calls = append(calls, e)
	}
	if len(calls) != 1 || got.Node(calls[0].To).Name != "B" || !calls[0].Has(graph.FlagGo) {
		t.Fatalf("edges after Load = %+v", calls)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 2 {
		t.Fatalf("temporary files left behind: %v", entries)
	}
}

func TestLoadMissingAndWrongFormat(t *testing.T) {
	dir := t.TempDir()
	if _, _, err := Load(dir); err != ErrNotFound {
		t.Fatalf("Load(empty) = %v, want ErrNotFound", err)
	}
	if err := os.WriteFile(filepath.Join(dir, metaFile), []byte(`{"format": 999}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadMeta(dir); err == nil || !strings.Contains(err.Error(), "reindex") {
		t.Fatalf("LoadMeta(format 999) = %v, want a reindex error", err)
	}
}

func TestChanged(t *testing.T) {
	root := module(t)
	files, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	stamps, err := Stamp(root, files)
	if err != nil {
		t.Fatal(err)
	}
	m := &Meta{Root: root, Files: stamps}

	if got, err := Changed(m); err != nil || len(got) != 0 {
		t.Fatalf("fresh index: Changed = %v, %v; want nothing", got, err)
	}

	later := time.Now().Add(time.Hour)
	must(t, os.Chtimes(filepath.Join(root, "a.go"), later, later))                            // modified
	must(t, os.WriteFile(filepath.Join(root, "sub", "c.go"), []byte("package sub\n"), 0o644)) // added
	must(t, os.Remove(filepath.Join(root, "sub", "notes_test.go")))                           // removed
	must(t, os.Chtimes(filepath.Join(root, "tools", "tools.go"), later, later))               // build-tagged, still tracked
	// None of these can change the build:
	must(t, os.WriteFile(filepath.Join(root, "_new.go"), []byte("package m\n"), 0o644))
	must(t, os.WriteFile(filepath.Join(root, "testdata", "new.go"), []byte("package x\n"), 0o644))
	must(t, os.WriteFile(filepath.Join(root, "nested", "new.go"), []byte("package z\n"), 0o644))
	must(t, os.WriteFile(filepath.Join(root, "README.md"), []byte("edited\n"), 0o644))

	got, err := Changed(m)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"a.go", "sub/c.go", "sub/notes_test.go", "tools/tools.go"}; !slices.Equal(got, want) {
		t.Fatalf("Changed = %v, want %v", got, want)
	}
}

func TestDefaultDirIsStablePerRoot(t *testing.T) {
	root := t.TempDir()
	a, err := DefaultDir(root)
	if err != nil {
		t.Skip("no user cache dir:", err)
	}
	b, _ := DefaultDir(root + string(filepath.Separator))
	c, _ := DefaultDir(filepath.Join(root, "other"))
	if a != b || a == c {
		t.Fatalf("DefaultDir: %q %q %q", a, b, c)
	}
	if filepath.Base(filepath.Dir(a)) != version.Name {
		t.Fatalf("DefaultDir %q is not under %s/", a, version.Name)
	}
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		// go list echoes the path in the case it was given; the index must not care.
		if u, _ := DefaultDir(strings.ToUpper(root)); u != a {
			t.Fatalf("DefaultDir is case-sensitive: %q vs %q", u, a)
		}
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
