package viz

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func loadBoard(t *testing.T, base, params string) Architecture {
	t.Helper()
	path := "/api/architecture" + params
	status, body := get(t, base, path)
	var a Architecture
	if status != 200 || json.Unmarshal([]byte(body), &a) != nil {
		t.Fatalf("bad board %d: %s", status, body)
	}
	if _, second := get(t, base, path); second != body {
		t.Fatal("board changed across repeated requests")
	}
	for _, forbidden := range []string{"secret", "example.invalid", "token=", "#hidden", "test-only", "fakeRepo", "/ignore", "_test.go"} {
		if strings.Contains(body, forbidden) {
			t.Errorf("unexpected content %q", forbidden)
		}
	}
	ids := make(map[string]bool)
	for _, n := range a.Nodes {
		if ids[n.ID] || n.ID == "" || len(n.Evidence) == 0 || len(n.Evidence) > 24 {
			t.Errorf("invalid block %+v", n)
		}
		ids[n.ID] = true
	}
	for _, l := range a.Links {
		if !ids[l.Source] || !ids[l.Target] || len(l.Evidence) == 0 || len(l.Evidence) > 12 {
			t.Errorf("invalid connection %+v", l)
		}
	}
	return a
}

func TestArchitectureAmbiguity(t *testing.T) {
	s, base := start(t, "../../testdata/fixture/architecture")
	a := loadBoard(t, base, "")
	got := map[string]int{}
	for _, n := range a.Nodes {
		got[n.Name]++
		if n.Kind == "http" && n.Name == "GET /health" {
			if n.Detail != "Unresolved destination" || len(n.Evidence) != 3 ||
				!strings.Contains(n.Evidence[1].Detail, "cmd/a.main") || !strings.Contains(n.Evidence[2].Detail, "cmd/b.main") {
				t.Fatalf("missing alternatives: %+v", n)
			}
		}
	}
	for name, want := range map[string]int{"GET /health": 3, "POST /health": 1, "GET (computed)": 1, "(computed)": 1, "sqlite": 2} {
		if got[name] != want {
			t.Fatalf("want %d %s, got %v", want, name, got)
		}
	}
	var possibleSQL bool
	for _, l := range a.Links {
		if l.Mark == "inferred" {
			t.Errorf("unexpected inferred target: %+v", l)
		}
		if strings.HasSuffix(l.Source, "cmd/client.main") && l.Label == "SQL" && l.Mark == "dyn" {
			possibleSQL = true
		}
	}
	if !possibleSQL {
		t.Error("lost dynamic dispatch on grouped SQL dependency")
	}
	for params, want := range map[string]int{"?expand=wrong": 400, "?service=wrong": 404, "?service=example.com/architecture/cmd/a.main&expand=wrong": 404} {
		if status, _ := get(t, base, "/api/architecture"+params); status != want {
			t.Errorf("%s: got %d, want %d", params, status, want)
		}
	}
	s.limit = 2
	capped := loadBoard(t, base, "")
	if len(capped.Nodes) != 2 || capped.Omitted != len(a.Nodes)-2 || len(capped.Links)+capped.MoreLinks != len(a.Links) {
		t.Fatalf("incorrect omissions: %+v", capped)
	}
}

func TestArchitectureOrderFlow(t *testing.T) {
	_, base := start(t, "../../examples/bookshop")
	system := loadBoard(t, base, "")
	if len(system.Nodes) != 3 || system.Nodes[0].Kind != "service" || len(system.Links) != 2 {
		t.Fatalf("want one service and two routes: %+v", system)
	}
	const mod = "example.com/bookshop/"
	const order = mod + "orders.(*Service).PlaceOrder"
	a := loadBoard(t, base, "?service="+mod+"cmd/bookshop.main&expand="+mod+"orders")
	want := map[string]string{mod + "orders.(*Service).notifyAsync": "go", mod + "store": "calls", mod + "store/cached": "dyn"}
	for _, l := range a.Links {
		if l.Source != order {
			continue
		}
		if l.Mark == "iface" || l.Target == mod+"store/memory" {
			t.Errorf("spurious dispatch: %+v", l)
		}
		if v, ok := want[l.Target]; ok && (v == l.Label && l.Mark == "" || v == l.Mark) {
			delete(want, l.Target)
		}
	}
	if len(want) != 0 {
		t.Errorf("missing order dependencies: %v", want)
	}
}

func TestArchitectureLibrary(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "core"), 0755); err != nil {
		t.Fatal(err)
	}
	for name, src := range map[string]string{
		"go.mod":       "module example.org/lib\n\ngo 1.22\n",
		"lib.go":       "package lib\n\nimport _ \"example.org/lib/core\"\n",
		"core/core.go": "package core\n",
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(src), 0644); err != nil {
			t.Fatal(err)
		}
	}
	_, base := start(t, root)
	a := loadBoard(t, base, "")
	if len(a.Nodes) != 2 || len(a.Links) != 1 || a.Links[0].Label != "imports" {
		t.Fatalf("expected library map, got %+v", a)
	}
	if ev := a.Links[0].Evidence[0]; ev.File != "lib.go" || ev.Line != 3 {
		t.Fatalf("import location: %+v", ev)
	}
}
