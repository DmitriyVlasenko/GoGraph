package index

import (
	"slices"
	"strings"
	"testing"

	"github.com/DmitriyVlasenko/GoGraph/internal/graph"
)

// The facts below are the fixture's ground truth, with
// identity QNames. The golden file pins the full graph; these tables say
// which parts of it are required, and what must never appear.

const (
	m    = "example.com/fixture"
	sh   = m + "/shapes"
	xt   = m + "/shapes_test"
	demo = m + "/cmd/demo"
	mlog = m + "/log"
	box  = m + "/boxes"
)

type edgeFact struct {
	kind     graph.EdgeKind
	from, to string
	lines    []int32 // every line must have an edge; nil means one edge with line 0
	flags    string  // exact flags expected on each of those edges
}

var requiredEdges = []edgeFact{
	// Packages and imports
	{graph.EdgeImports, sh, "fmt", nil, ""},
	{graph.EdgeImports, sh, "math", nil, ""},
	{graph.EdgeImports, sh, "sync", nil, ""},
	{graph.EdgeImports, sh, "testing", nil, "test"},
	{graph.EdgeImports, demo, "fmt", nil, ""},
	{graph.EdgeImports, demo, "log", nil, ""},
	{graph.EdgeImports, demo, mlog, nil, ""},
	{graph.EdgeImports, demo, sh, nil, ""},
	{graph.EdgeImports, m, sh, nil, ""},
	{graph.EdgeImports, mlog, "log", nil, ""},
	{graph.EdgeImports, xt, sh, nil, "test"},
	{graph.EdgeImports, xt, "fmt", nil, "test"},

	// Containment
	{graph.EdgeContains, sh + ".Shape", sh + ".Shape.Area", nil, ""},
	{graph.EdgeContains, sh + ".Shape", sh + ".Shape.Perimeter", nil, ""},
	{graph.EdgeContains, sh + ".Circle", sh + ".Circle.R", nil, ""},
	{graph.EdgeContains, sh + ".Circle", sh + ".Circle.Area", nil, ""},
	{graph.EdgeContains, sh + ".Circle", sh + ".Circle.Perimeter", nil, ""},
	{graph.EdgeContains, sh + ".Circle", sh + ".Circle.String", nil, ""},
	{graph.EdgeContains, sh + ".Square", sh + ".Square.Side", nil, ""},
	{graph.EdgeContains, sh + ".Square", sh + ".(*Square).Area", nil, ""},
	{graph.EdgeContains, sh + ".Square", sh + ".(*Square).Perimeter", nil, ""},
	{graph.EdgeContains, sh + ".Square", sh + ".(*Square).Scale", nil, ""},
	{graph.EdgeContains, sh + ".Registry", sh + ".Registry.Mutex", nil, ""},
	{graph.EdgeContains, sh + ".Registry", sh + ".Registry.items", nil, ""},
	{graph.EdgeContains, sh + ".Registry", sh + ".(*Registry).Add", nil, ""},
	{graph.EdgeContains, sh + ".Registry", sh + ".(*Registry).Areas", nil, ""},

	// Embedding
	{graph.EdgeEmbeds, sh + ".Named", sh + ".Shape", []int32{16}, ""},
	{graph.EdgeEmbeds, sh + ".Named", "fmt.Stringer", []int32{17}, ""},
	{graph.EdgeEmbeds, sh + ".Registry", "sync.Mutex", []int32{7}, ""},

	// Implements
	{graph.EdgeImplements, sh + ".Circle", sh + ".Shape", nil, ""},
	{graph.EdgeImplements, sh + ".Circle", sh + ".Named", nil, ""},
	{graph.EdgeImplements, sh + ".Circle", "fmt.Stringer", nil, ""},
	{graph.EdgeImplements, sh + ".Square", sh + ".Shape", nil, "ptr"},
	{graph.EdgeImplements, m + ".Measure", sh + ".Shape", nil, ""},
	{graph.EdgeImplements, sh + ".ErrNegative", "error", nil, "ptr"},
	// Cross-universe: cmd/demo and the test mock see different Shape objects.
	{graph.EdgeImplements, demo + ".printer", sh + ".Visitor", nil, "ptr"},
	{graph.EdgeImplements, sh + ".mockVisitor", sh + ".Visitor", nil, "ptr"},
	{graph.EdgeImplements, xt + ".stamp", sh + ".Shape", nil, ""},
	{graph.EdgeImplements, box + ".IntBox", box + ".Getter", nil, ""},
	{graph.EdgeImplements, box + ".IntBox", box + ".IntGetter", nil, ""},
	{graph.EdgeImplements, box + ".Box", box + ".Getter", nil, ""},
	{graph.EdgeImplements, box + ".Box", box + ".Cell", nil, "ptr"},
	{graph.EdgeImplements, box + ".Box", box + ".IntGetter", nil, "some"},
	{graph.EdgeImplements, box + ".Mixed", box + ".Getter", nil, ""},
	{graph.EdgeImplements, sh + ".List", box + ".Sizer", nil, ""},

	// Static calls
	{graph.EdgeCalls, demo + ".main", sh + ".(*Registry).Add", []int32{12, 15}, ""},
	{graph.EdgeCalls, demo + ".main", sh + ".(*Square).Scale", []int32{14}, ""},
	{graph.EdgeCalls, demo + ".main", sh + ".Total", []int32{16}, ""},
	{graph.EdgeCalls, demo + ".main", sh + ".Map", []int32{17}, ""},
	{graph.EdgeCalls, demo + ".main", sh + ".Shape.Area", []int32{18}, ""},
	{graph.EdgeCalls, demo + ".main", sh + ".(*Registry).Areas", []int32{20}, ""},
	{graph.EdgeCalls, demo + ".main", "fmt.Println", []int32{16, 20}, ""},
	{graph.EdgeCalls, demo + ".main", "fmt.Sprint", []int32{18}, ""},
	{graph.EdgeCalls, sh + ".Total", sh + ".Shape.Area", []int32{24}, ""},
	{graph.EdgeCalls, sh + ".(*Registry).Add", "sync.(*Mutex).Lock", []int32{13}, ""},
	{graph.EdgeCalls, sh + ".(*Registry).Add", "sync.(*Mutex).Unlock", []int32{14}, "defer"},
	{graph.EdgeCalls, sh + ".(*Registry).Areas", "sync.(*Mutex).Lock", []int32{20}, ""},
	{graph.EdgeCalls, sh + ".(*Registry).Areas", "sync.(*Mutex).Unlock", []int32{21}, "defer"},
	{graph.EdgeCalls, sh + ".(*Registry).Areas", sh + ".worker", []int32{24}, "go"},
	{graph.EdgeCalls, sh + ".worker", sh + ".Shape.Area", []int32{34}, ""},
	{graph.EdgeCalls, sh + ".Circle.String", "fmt.Sprintf", []int32{20}, ""},
	{graph.EdgeCalls, sh + ".TestTotal", sh + ".Total", []int32{6}, "test"},
	{graph.EdgeCalls, sh + ".TestTotal", "testing.(*common).Fatalf", []int32{8}, "test"},
	{graph.EdgeCalls, sh + ".Walk", sh + ".Visitor.Visit", []int32{13}, ""},
	{graph.EdgeCalls, sh + ".TestWalk", sh + ".Walk", []int32{17}, "test"},
	{graph.EdgeCalls, xt + ".ExampleTotal", sh + ".Total", []int32{17}, "test"},

	// References
	{graph.EdgeReferences, demo + ".main", sh + ".Registry", []int32{11}, ""},
	{graph.EdgeReferences, demo + ".main", sh + ".Circle", []int32{12, 16, 17}, ""},
	{graph.EdgeReferences, demo + ".main", sh + ".Circle.R", []int32{12, 16, 17}, ""},
	{graph.EdgeReferences, demo + ".main", sh + ".Square", []int32{13}, ""},
	{graph.EdgeReferences, demo + ".main", sh + ".Square.Side", []int32{13}, ""},
	{graph.EdgeReferences, demo + ".main", sh + ".Shape", []int32{16, 17}, ""},
	{graph.EdgeReferences, sh + ".Total", sh + ".Shape", []int32{21}, ""},
	{graph.EdgeReferences, sh + ".worker", sh + ".Shape", []int32{34}, ""},
	{graph.EdgeReferences, sh + ".(*Registry).Add", sh + ".Shape", []int32{12}, ""},
	{graph.EdgeReferences, sh + ".(*Registry).Add", sh + ".Registry.items", []int32{15}, ""},
	{graph.EdgeReferences, sh + ".Registry.items", sh + ".Shape", []int32{8}, ""},
	{graph.EdgeReferences, sh + ".TestTotal", sh + ".Shape", []int32{6}, "test"},
	{graph.EdgeReferences, sh + ".TestTotal", sh + ".Square", []int32{6}, "test"},
	{graph.EdgeReferences, sh + ".TestTotal", sh + ".Square.Side", []int32{6}, "test"},
	{graph.EdgeReferences, sh + ".TestTotal", "testing.T", []int32{5}, "test"},
	{graph.EdgeReferences, sh + ".Circle.Area", "math.Pi", []int32{14}, ""},
	{graph.EdgeReferences, sh + ".Circle.Area", sh + ".Circle.R", []int32{14}, ""},
	{graph.EdgeReferences, sh + ".Circle.Perimeter", "math.Pi", []int32{17}, ""},
	{graph.EdgeReferences, sh + ".Circle.Perimeter", sh + ".Circle.R", []int32{17}, ""},
	{graph.EdgeReferences, sh + ".Circle.String", sh + ".Circle.R", []int32{20}, ""},
	{graph.EdgeReferences, sh + ".(*Square).Area", sh + ".Square.Side", []int32{9}, ""},
	{graph.EdgeReferences, sh + ".(*Square).Perimeter", sh + ".Square.Side", []int32{12}, ""},
	{graph.EdgeReferences, sh + ".(*Square).Scale", sh + ".Square.Side", []int32{15}, ""},
	{graph.EdgeReferences, sh + ".(*Registry).Areas", sh + ".Registry.items", []int32{22, 23, 26, 27}, ""},

	// QName edge cases
	{graph.EdgeReferences, m, sh + ".Shape", []int32{27}, ""},
	{graph.EdgeReferences, m, m + ".Measure", []int32{27}, ""},
	{graph.EdgeReferences, m + ".Default", sh + ".Shape", []int32{12}, ""},
	{graph.EdgeReferences, m + ".Default", sh + ".Circle", []int32{12}, ""},
	{graph.EdgeReferences, m + ".Default", sh + ".Circle.R", []int32{12}, ""},
	{graph.EdgeReferences, m + ".Shape", sh + ".Shape", []int32{15}, ""},
	{graph.EdgeReferences, m + ".registered", m + ".Shape", []int32{29}, ""},
	{graph.EdgeReferences, m + ".init.0", m + ".registered", []int32{31}, ""},
	{graph.EdgeReferences, m + ".init.0", m + ".Default", []int32{31}, ""},
	{graph.EdgeReferences, m + ".init.1", m + ".registered", []int32{33}, ""},
	{graph.EdgeReferences, m + ".init.1", m + ".Measure", []int32{33}, ""},
	// Generic types: uses of instantiations land on origin declarations.
	{graph.EdgeCalls, demo + ".useGenerics", sh + ".(*List).Push", []int32{8}, ""},
	{graph.EdgeCalls, demo + ".useGenerics", sh + ".Map", []int32{9}, ""},
	{graph.EdgeCalls, demo + ".useGenerics", sh + ".List.Len", []int32{10}, ""},
	{graph.EdgeReferences, demo + ".useGenerics", sh + ".List", []int32{7}, ""},
	{graph.EdgeReferences, sh + ".(*List).Push", sh + ".List.items", []int32{10}, ""},
	{graph.EdgeReferences, sh + ".List.Len", sh + ".List.items", []int32{13}, ""},
	{graph.EdgeContains, sh + ".List", sh + ".(*List).Push", nil, ""},
	{graph.EdgeContains, sh + ".List", sh + ".List.Len", nil, ""},
	// Methods of embedded external interfaces: io.Closer gets a node.
	{graph.EdgeCalls, sh + ".Drain", "io.Closer.Close", []int32{27}, ""},
	{graph.EdgeImplements, sh + ".Handle", "io.Closer", nil, "ptr"},
	{graph.EdgeImplements, sh + ".Handle", "io.ReadCloser", nil, "ptr"},
	// Direct recursion is a proven call edge.
	{graph.EdgeCalls, sh + ".Depth", sh + ".Depth", []int32{9}, ""},
	// Funcs used as values are references, never static calls.
	{graph.EdgeCalls, demo + ".smallest", demo + ".pick", []int32{18}, ""},
	{graph.EdgeReferences, demo + ".smallest", demo + ".smaller", []int32{18}, ""},
	// Local types: the call through the local interface z has no static edge.
	{graph.EdgeCalls, sh + ".Largest", sh + ".Shape.Area", []int32{10}, ""},
	{graph.EdgeReferences, sh + ".Largest", sh + ".Shape", []int32{5, 7}, ""},
	{graph.EdgeCalls, mlog + ".Println", "log.Println", []int32{8}, ""},
	{graph.EdgeCalls, demo + ".logBoth", "log.Println", []int32{11}, ""},
	{graph.EdgeCalls, demo + ".logBoth", mlog + ".Println", []int32{12}, ""},

	// Dynamic calls: VTA targets. Calls on []Shape elements reach
	// more types than listed here; these are the
	// required ones.
	{graph.EdgeCalls, sh + ".Total", sh + ".Circle.Area", []int32{24}, "dyn"},
	{graph.EdgeCalls, sh + ".Total", sh + ".(*Square).Area", []int32{24}, "dyn"},
	{graph.EdgeCalls, sh + ".worker", sh + ".Circle.Area", []int32{34}, "dyn"},
	{graph.EdgeCalls, sh + ".worker", sh + ".(*Square).Area", []int32{34}, "dyn"},
	{graph.EdgeCalls, sh + ".Largest", sh + ".Circle.Area", []int32{10}, "dyn"},
	{graph.EdgeCalls, demo + ".main", sh + ".Circle.Area", []int32{18}, "dyn"},
	{graph.EdgeCalls, sh + ".Walk", sh + ".(*mockVisitor).Visit", []int32{13}, "dyn"},
	{graph.EdgeCalls, demo + ".pick", demo + ".smaller", []int32{7}, "dyn"},
	{graph.EdgeCalls, demo + ".unitArea", sh + ".Circle.Area", []int32{10}, "dyn"},
	{graph.EdgeCalls, demo + ".init.0", sh + ".(*Square).Area", []int32{17}, "dyn"},
	{graph.EdgeCalls, sh + ".SumAreas", sh + ".Circle.Area", []int32{9}, "dyn"},
	// ...and the static edges next to them keep no flag.
	{graph.EdgeCalls, demo + ".unitArea", sh + ".Shape.Area", []int32{10}, ""},
	{graph.EdgeCalls, demo + ".init.0", sh + ".Shape.Area", []int32{17}, ""},
	{graph.EdgeCalls, sh + ".SumAreas", sh + ".Shape.Area", []int32{9}, ""},
	{graph.EdgeCalls, demo + ".circleAreas", sh + ".SumAreas", []int32{13}, ""},
}

// forbiddenEdge matches edges of kind (any kind if 0) from (any node if "")
// to (any node if ""). A static rule matches only edges without FlagDynamic.
type forbiddenEdge struct {
	kind     graph.EdgeKind
	from, to string
	why      string
	static   bool
}

var forbiddenEdges = []forbiddenEdge{
	{graph.EdgeImplements, sh + ".Square", sh + ".Named", "*Square has no String", false},
	{graph.EdgeImplements, box + ".Mixed", box + ".Cell", "Get needs T = int, Set needs T = string", false},
	{graph.EdgeImplements, "", box + ".Keyed", "func() is not comparable", false},
	{graph.EdgeImplements, sh + ".Named", "", "interface→interface is embeds, not implements", false},
	{0, sh + ".Registry", "sync.Locker", "sync.Locker is never referenced by the module", false},
	{graph.EdgeCalls, "", m + ".Measure", "conversions are not calls", false},
	{graph.EdgeContains, sh + ".Named", "", "Named declares no methods of its own", false},
	{graph.EdgeCalls, sh + ".Map", "", "f has no static target, and its dynamic targets are closures", false},
	{graph.EdgeCalls, m + ".Measure.Area", "", "m() calls a func value; its only target is a closure", false},
	{graph.EdgeReferences, "", "error", "uses of error are not recorded", false},
	{graph.EdgeCalls, "", demo + ".smaller", "smaller is only passed as a value; pick calls it dynamically", true},
	// Dynamic precision checks.
	{graph.EdgeCalls, sh + ".Walk", demo + ".(*printer).Visit", "no printer value ever reaches Walk; CHA reports it, because visitors holds a *printer", false},
	{graph.EdgeCalls, sh + ".SumAreas", sh + ".(*Square).Area", "SumAreas is instantiated with Circle only", false},
	{graph.EdgeCalls, demo + ".init.0", sh + ".Circle.Area", "s only ever holds a *Square", false},
	{graph.EdgeCalls, demo + ".unitArea", sh + ".(*Square).Area", "the converted value is a Circle", false},
}

type nodeFact struct {
	qname string
	kind  graph.Kind
	file  string
	line  int32
	test  bool
}

var requiredNodes = []nodeFact{
	{m, graph.KindPackage, ".", 0, false},
	{xt, graph.KindPackage, "shapes", 0, true},
	{sh + ".TestTotal", graph.KindFunc, "shapes/shape_test.go", 5, true},
	{sh + ".Total", graph.KindFunc, "shapes/shape.go", 21, false},
	{sh + ".Map", graph.KindFunc, "shapes/registry.go", 37, false},
	{sh + ".worker", graph.KindFunc, "shapes/registry.go", 34, false},
	{demo + ".main", graph.KindFunc, "cmd/demo/main.go", 10, false},
	{m + ".Version", graph.KindConst, "fixture.go", 9, false},
	{m + ".Default", graph.KindVar, "fixture.go", 12, false},
	{m + ".Shape", graph.KindAlias, "fixture.go", 15, false},
	{m + ".Measure", graph.KindType, "fixture.go", 18, false},
	{m + ".Measure.Area", graph.KindMethod, "fixture.go", 21, false},
	{m + ".Measure.Perimeter", graph.KindMethod, "fixture.go", 24, false},
	{m + ".registered", graph.KindVar, "fixture.go", 29, false},
	{m + ".init.0", graph.KindFunc, "fixture.go", 31, false},
	{m + ".init.1", graph.KindFunc, "fixture.go", 33, false},
	{m + ".init.2", graph.KindFunc, "a_test.go", 5, true}, // test inits are numbered last
	{mlog + ".Println", graph.KindFunc, "log/log.go", 8, false},
	{demo + ".logBoth", graph.KindFunc, "cmd/demo/logging.go", 10, false},
	{demo + ".init.0", graph.KindFunc, "cmd/demo/hooks.go", 15, false},
	{demo + ".unitArea", graph.KindVar, "cmd/demo/hooks.go", 10, false},
	{sh + ".SumAreas", graph.KindFunc, "shapes/sum.go", 6, false},
	{xt + ".stamp", graph.KindStruct, "shapes/example_test.go", 11, true},
	{sh + ".mockVisitor", graph.KindStruct, "shapes/visit_test.go", 6, true},
	{"error", graph.KindInterface, "", 0, false},
	{"log.Println", graph.KindFunc, "", 0, false},
}

var forbiddenNodes = []string{
	"sync.Locker", // never referenced
	m + ".init",   // inits are numbered, never merged
	m + "._",      // blank declarations are not nodes
	sh + "._",
	sh + ".sized", // local types and their methods are not nodes
	sh + ".sized.Area",
}

func TestFixtureFacts(t *testing.T) {
	g, _ := loadFixture(t)
	id := func(q string) graph.NodeID {
		n, ok := g.Lookup(q)
		if !ok {
			t.Errorf("missing node %s", q)
		}
		return n
	}

	for _, f := range requiredEdges {
		from, to := id(f.from), id(f.to)
		if from == 0 || to == 0 {
			continue
		}
		lines := f.lines
		if lines == nil {
			lines = []int32{0}
		}
		for _, line := range lines {
			found := false
			for e := range g.Out(from, f.kind) {
				if e.To == to && e.Line == line {
					found = true
					if got := e.Flags.String(); got != f.flags {
						t.Errorf("%s %s -> %s @%d: flags [%s], want [%s]", f.kind, f.from, f.to, line, got, f.flags)
					}
				}
			}
			if !found {
				t.Errorf("missing %s %s -> %s @%d", f.kind, f.from, f.to, line)
			}
		}
	}

	for _, f := range forbiddenEdges {
		for _, e := range g.Edges {
			if (f.kind == 0 || e.Kind == f.kind) && !(f.static && e.Has(graph.FlagDynamic)) &&
				(f.from == "" || g.Node(e.From).QName == f.from) &&
				(f.to == "" || g.Node(e.To).QName == f.to) {
				t.Errorf("forbidden %s %s -> %s @%d: %s", e.Kind, g.Node(e.From).QName, g.Node(e.To).QName, e.Line, f.why)
			}
		}
	}

	for _, f := range requiredNodes {
		nid := id(f.qname)
		if nid == 0 {
			continue
		}
		n := g.Node(nid)
		if n.Kind != f.kind || n.File != f.file || n.Line != f.line || n.Test != f.test {
			t.Errorf("node %s = %s %s:%d test=%v, want %s %s:%d test=%v",
				f.qname, n.Kind, n.File, n.Line, n.Test, f.kind, f.file, f.line, f.test)
		}
	}

	for _, q := range forbiddenNodes {
		if _, ok := g.Lookup(q); ok {
			t.Errorf("forbidden node %s exists", q)
		}
	}
	for _, n := range g.Nodes[1:] {
		if strings.Contains(n.QName, "[") {
			t.Errorf("node %s names an instantiation; uses must land on the origin", n.QName)
		}
	}
}

// Docs and signatures feed the symbol tool; spot-check that they survive.
func TestDocsAndSignatures(t *testing.T) {
	g, _ := loadFixture(t)
	for _, c := range []struct{ qname, sig, doc string }{
		{sh + ".Total", "(shapes []Shape) float64", "Total sums areas through the interface: a dynamic call site."},
		{sh + ".Map", "[T, U any](xs []T, f func(T) U) []U", "Map is generic; the call through f is a dynamic call to a func value."},
		{sh + ".Registry.Mutex", "sync.Mutex", ""},
		{m + ".Shape", "= shapes.Shape", "Shape is an alias, not a new type."},
		{m + ".Version", `untyped string = "0.1.0"`, "Version is a package-level constant."},
		{"fmt.Stringer", "", ""},
	} {
		nid, ok := g.Lookup(c.qname)
		if !ok {
			t.Errorf("missing node %s", c.qname)
			continue
		}
		n := g.Node(nid)
		if n.Sig != c.sig || n.Doc != c.doc {
			t.Errorf("%s: sig %q doc %q, want sig %q doc %q", c.qname, n.Sig, n.Doc, c.sig, c.doc)
		}
	}
	pkg, _ := g.Lookup(sh)
	if doc := g.Node(pkg).Doc; !slices.Contains([]string{
		"Package shapes is a fixture: every construct here is asserted by gograph's golden tests.",
	}, doc) {
		t.Errorf("package doc = %q", doc)
	}
}
