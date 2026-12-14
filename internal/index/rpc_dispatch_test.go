package index

import (
	"strings"
	"testing"

	"github.com/DmitriyVlasenko/GoGraph/internal/graph"
	"github.com/DmitriyVlasenko/GoGraph/internal/query"
)

func TestRPCDispatch(t *testing.T) {
	g, report, err := Build(fixtureDir + "/integrations")
	if err != nil || report.ErrorCount != 0 || report.Unresolved != 0 || report.Dynamic.Err != "" {
		t.Fatalf("%v: %+v", err, report)
	}
	checkInvariants(t, g)
	e := query.New(g, report.Root)
	pkg := g.Module + "/rpcfixture."
	for _, tt := range []struct {
		handler, method string
		lines, targets  int
	}{
		{"lookup", "Lookup", 2, 1},
		{"watch", "Watch", 1, 1},
		{"directLookup", "Lookup", 1, 1},
		{"inlineWatch", "Watch", 1, 1},
		{"sharedWatch", "Watch", 1, 2},
		{"unknownLookup", "Lookup", 1, 0},
		{"mutableLookup", "Lookup", 1, 0},
		{"reassignedLookup", "Lookup", 1, 0},
	} {
		t.Run(tt.handler, func(t *testing.T) {
			from, _ := g.Lookup(pkg + tt.handler)
			iface, _ := g.Lookup(pkg + "Catalog." + tt.method)
			primary, _ := g.Lookup(pkg + "(*Primary)." + tt.method)
			alt, _ := g.Lookup(pkg + "(*Alternative)." + tt.method)
			lines := map[int32]bool{}
			targets := map[int32]map[graph.NodeID]bool{}
			for ed := range g.Out(from, graph.EdgeCalls) {
				if ed.To == iface && !ed.Has(graph.FlagDynamic) {
					lines[ed.Line] = true
					if e.Resolved(ed) != (tt.targets > 0) {
						t.Errorf("line %d resolution disagrees with registration", ed.Line)
					}
				}
				if ed.Has(graph.FlagDynamic) && strings.HasPrefix(g.Node(ed.To).QName, pkg) {
					if targets[ed.Line] == nil {
						targets[ed.Line] = map[graph.NodeID]bool{}
					}
					targets[ed.Line][ed.To] = true
				}
			}
			if len(lines) != tt.lines || tt.targets == 0 && len(targets) != 0 || tt.targets > 0 && len(targets) != len(lines) {
				t.Fatalf("invoke lines %v, targets %v", lines, targets)
			}
			for line := range lines {
				got := targets[line]
				if len(got) != tt.targets || got[primary] != (tt.targets > 0) || got[alt] != (tt.targets > 1) {
					t.Errorf("line %d: unexpected targets %v", line, got)
				}
			}
		})
	}
}
