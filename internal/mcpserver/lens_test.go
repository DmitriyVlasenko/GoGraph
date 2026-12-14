package mcpserver

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DmitriyVlasenko/GoGraph/internal/live"
)

// With the agent lens on, every tool answers exactly as with it off (the
// goldens are the same files), and each call publishes one event naming
// the nodes it touched. testdata/lens.golden lists those events, one line
// each: tool, args, ok, the focus nodes (*) and the rest.
func TestLensEvents(t *testing.T) {
	const calls = 2 // besides the golden cases
	if n := len(goldenCases) + calls; n > 64 {
		t.Fatalf("%d calls, but the lens keeps only the last 64 events (live.histSize): split this test", n)
	}
	s, cs := connect(t, fixtureDir)
	s.idx.Lens().Enable()
	for _, c := range goldenCases {
		// Compare only: -update must never re-bless tool output produced
		// with the lens on, which is what this test is here to check.
		got := call(t, cs, c.tool, c.args)
		want, err := os.ReadFile(filepath.Join("testdata", c.file+".golden"))
		if err != nil {
			t.Fatal(err)
		}
		if got != string(want) {
			t.Errorf("%s: output with the lens on differs from %s.golden\n--- got\n%s--- want\n%s", c.file, c.file, got, want)
		}
	}
	call(t, cs, "symbol", map[string]any{"name": "net/http.Handler"}) // not in the fixture: a miss
	call(t, cs, "implements", map[string]any{"name": "error"})

	past, _, cancel := s.idx.Lens().Subscribe(0)
	cancel()
	if len(past) != len(goldenCases)+calls {
		t.Fatalf("%d events for %d calls", len(past), len(goldenCases)+calls)
	}
	var b strings.Builder
	for i, ev := range past {
		if ev.Seq != int64(i+1) || ev.Time == 0 {
			t.Errorf("event %d: seq %d, time %d", i, ev.Seq, ev.Time)
		}
		fmt.Fprintf(&b, "%s %s ok=%v:", ev.Tool, string(ev.Args), ev.OK)
		for _, n := range ev.Nodes {
			b.WriteByte(' ')
			if n.Focus {
				b.WriteByte('*')
			}
			b.WriteString(n.Name)
			if n.Ext {
				b.WriteString("(ext)")
			}
		}
		if ev.More > 0 {
			fmt.Fprintf(&b, " +%d", ev.More)
		}
		b.WriteByte('\n')
	}
	got := b.String()
	golden := filepath.Join("testdata", "lens.golden")
	if *update {
		if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	} else if want, err := os.ReadFile(golden); err != nil {
		t.Fatalf("%v (run: go test ./internal/mcpserver -run Lens -update)", err)
	} else if got != string(want) {
		t.Errorf("lens events differ from %s\n--- got\n%s--- want\n%s", golden, got, want)
	}

	// Nodes carry identity QNames, so the viewer can match them after a
	// reindex, and the display path of their package for the galaxy.
	find := func(tool, args string) live.Event {
		for _, ev := range past {
			if ev.Tool == tool && string(ev.Args) == args {
				return ev
			}
		}
		t.Fatalf("no %s %s event", tool, args)
		return live.Event{}
	}
	ev := find("trace", `{"name":"shapes.Total","direction":"out"}`)
	if n := ev.Nodes[0]; n.ID != "example.com/fixture/shapes.Total" || n.Pkg != "shapes" || !n.Focus {
		t.Errorf("trace focus = %+v", n)
	}
	ev = find("package", `{"path":"cmd/demo"}`)
	if n := ev.Nodes[0]; n.ID != "example.com/fixture/cmd/demo" || n.Pkg != "cmd/demo" || n.Name != n.Pkg {
		t.Errorf("package node = %+v: a package's pkg is itself", n)
	}
	if ev := find("symbol", `{"name":"Sqare"}`); ev.OK || len(ev.Nodes) != 0 || ev.Tokens == 0 {
		t.Errorf("a miss = %+v: want ok=false, no nodes, the answer's size", ev)
	}
}
