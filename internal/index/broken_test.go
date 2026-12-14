package index

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/DmitriyVlasenko/GoGraph/internal/graph"
)

// brokenModule is code mid-edit, as an agent or a file watcher will see
// it. It is generated at test time rather than committed under testdata/,
// because gofmt -l . would report the syntax error.
var brokenModule = map[string]string{
	"go.mod": "module example.com/broken\n\ngo 1.22\n",
	"clean.go": `package broken

// Clean calls helper; both must survive the errors elsewhere.
func Clean() int { return helper() }

func helper() int { return 1 }
`,
	"syntax.go": `package broken

func Half( {
	return
`,
	"undefined.go": `package broken

import "example.com/broken/missing"

func UsesUndefined() int { return notDeclared + missing.Value }

func (u *Undefined) Method() {}

type Holder struct {
	Field Unknown
	Embedded
	ok    int
}

type Iface interface {
	AlsoUnknown
	Do(x Missing) error
}
`,
	"sub/sub.go": `package sub

import "example.com/broken"

// UsesClean is in a package that imports the broken one.
func UsesClean() int { return broken.Clean() }
`,
}

func TestBuildBrokenModule(t *testing.T) {
	root := t.TempDir()
	for name, body := range brokenModule {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	g, rep, err := Build(root) // must not panic or fail
	if err != nil {
		t.Fatalf("Build on broken code failed: %v", err)
	}
	if rep.ErrorCount == 0 || len(rep.Errors) == 0 {
		t.Fatalf("broken module reported no errors")
	}
	t.Logf("%d errors, first: %s", rep.ErrorCount, rep.Errors[0])
	// Ill-typed packages get no SSA bodies, so the dynamic pass finds
	// nothing here; it must still run without failing.
	if rep.Dynamic.Err != "" {
		t.Errorf("dynamic pass failed on broken code: %s", rep.Dynamic.Err)
	}
	checkInvariants(t, g)

	const b = "example.com/broken"
	for _, q := range []string{b + ".Clean", b + ".helper", b + ".UsesUndefined", b + ".Holder", b + ".Holder.ok", b + ".Iface.Do", b + "/sub.UsesClean"} {
		if _, ok := g.Lookup(q); !ok {
			t.Errorf("node %s is missing", q)
		}
	}
	for _, c := range []struct{ from, to string }{
		{b + ".Clean", b + ".helper"},
		{b + "/sub.UsesClean", b + ".Clean"},
	} {
		from, _ := g.Lookup(c.from)
		to, _ := g.Lookup(c.to)
		found := false
		for e := range g.Out(from, graph.EdgeCalls) {
			found = found || e.To == to
		}
		if !found {
			t.Errorf("missing calls %s -> %s", c.from, c.to)
		}
	}
	if _, ok := g.Lookup(b + ".Undefined.Method"); ok {
		t.Error("a method on an undefined type got a node")
	}
}

// The example modules must keep indexing cleanly: they are what users try
// first, and what the token comparisons are measured on.
func TestBuildExamples(t *testing.T) {
	for _, dir := range []string{"../../examples/bookshop"} {
		g, rep, err := Build(dir)
		if err != nil {
			t.Fatalf("Build(%s): %v", dir, err)
		}
		if rep.ErrorCount != 0 || rep.Unresolved != 0 {
			t.Errorf("%s: %d errors %v, %d unresolved %v", dir, rep.ErrorCount, rep.Errors, rep.Unresolved, rep.UnresolvedSample)
		}
		if rep.Dynamic.Err != "" || rep.Dynamic.Edges == 0 {
			t.Errorf("%s: dynamic pass: %d edges, err %q", dir, rep.Dynamic.Edges, rep.Dynamic.Err)
		}
		checkInvariants(t, g)
	}
}
