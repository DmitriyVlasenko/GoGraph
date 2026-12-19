package mcpserver

import (
	"context"
	"encoding/json"
	"flag"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/DmitriyVlasenko/GoGraph/internal/gitdiff"
	"github.com/DmitriyVlasenko/GoGraph/internal/render"
	"github.com/DmitriyVlasenko/GoGraph/internal/viz"
)

var update = flag.Bool("update", false, "rewrite golden files in testdata/")

const fixtureDir = "../../testdata/fixture"

// connect starts a server for the module in dir and returns a connected
// in-memory client session: every test goes over the real MCP wire format.
func connect(t *testing.T, dir string) (*Server, *mcp.ClientSession) {
	t.Helper()
	return connectMode(t, dir, false)
}
func connectMode(t *testing.T, dir string, viewer bool) (*Server, *mcp.ClientSession) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)
	s := New(dir, t.TempDir(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	s.diff = fakeDiff
	s.Start()
	if viewer {
		s.Snapshot = viz.New(s.idx).Snapshot
	}
	st, ct := mcp.NewInMemoryTransports()
	if _, err := s.MCP().Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return s, cs
}

// fakeDiff stands in for git in impact diff=: any base gets the canned
// diff in testdata/impact_diff.patch against the fixture, plus shapes/depth.go
// as an untracked file. gitdiff's own tests run the real git.
func fakeDiff(_ context.Context, _, base string) (gitdiff.Result, error) {
	data, err := os.ReadFile(filepath.Join("testdata", "impact_diff.patch"))
	if err != nil {
		return gitdiff.Result{}, err
	}
	files, err := gitdiff.Parse(strings.ReplaceAll(string(data), "\r\n", "\n"))
	if err != nil {
		return gitdiff.Result{}, err
	}
	files = append(files, gitdiff.File{Path: "shapes/depth.go", New: true})
	return gitdiff.Result{Base: base, Commit: "0123abcd4", Files: files}, nil
}

// call invokes a tool and returns its text, checking the result shape: one
// text block, no structured content.
func call(t *testing.T, cs *mcp.ClientSession, tool string, args map[string]any) string {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatalf("%s(%v): %v", tool, args, err)
	}
	if res.StructuredContent != nil {
		t.Errorf("%s returned structured content; results must be text only", tool)
	}
	if len(res.Content) != 1 {
		t.Fatalf("%s returned %d content blocks, want 1", tool, len(res.Content))
	}
	tc, ok := res.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("%s returned %T, want text", tool, res.Content[0])
	}
	return tc.Text
}

var budgets = map[string]int{
	"overview":   render.BudgetOverview,
	"search":     render.BudgetSearch,
	"symbol":     render.BudgetSymbol,
	"trace":      render.BudgetTrace,
	"implements": render.BudgetImplements,
	"refs":       render.BudgetRefs,
	"package":    render.BudgetPackage,
	"impact":     render.BudgetImpact,
}

var goldenCases = []struct {
	file string
	tool string
	args map[string]any
}{
	{"overview", "overview", nil},
	{"search_area", "search", map[string]any{"query": "area"}},
	{"search_camel", "search", map[string]any{"query": "en"}},
	{"search_interfaces", "search", map[string]any{"query": "e", "kind": "interface"}},
	{"search_page", "search", map[string]any{"query": "a", "limit": 3, "offset": 2}},
	{"search_badkind", "search", map[string]any{"query": "x", "kind": "class"}},
	{"symbol_struct", "symbol", map[string]any{"name": "shapes.Circle"}},
	{"symbol_interface", "symbol", map[string]any{"name": "shapes.Shape"}},
	{"symbol_source", "symbol", map[string]any{"name": "Total", "source": true}},
	{"symbol_ptr_method", "symbol", map[string]any{"name": "Square.Area"}},
	{"symbol_ambiguous", "symbol", map[string]any{"name": "Area"}},
	{"symbol_notfound", "symbol", map[string]any{"name": "Sqare"}},
	{"trace_in_iface", "trace", map[string]any{"name": "shapes.Circle.Area"}},
	{"trace_out_main", "trace", map[string]any{"name": "cmd/demo.main", "direction": "out"}},
	{"trace_out_iface", "trace", map[string]any{"name": "shapes.Total", "direction": "out"}},
	{"trace_in_tests", "trace", map[string]any{"name": "shapes.Total", "tests": true}},
	{"trace_baddir", "trace", map[string]any{"name": "shapes.Total", "direction": "up"}},
	{"trace_in_ext_iface", "trace", map[string]any{"name": "Handle.Close"}},
	{"search_past_end", "search", map[string]any{"query": "a", "offset": 500}},
	{"implements_iface", "implements", map[string]any{"name": "shapes.Shape"}},
	{"implements_generic_iface", "implements", map[string]any{"name": "boxes.Getter"}},
	{"implements_generic_some", "implements", map[string]any{"name": "boxes.IntGetter"}},
	{"implements_generic_type", "implements", map[string]any{"name": "boxes.Box"}},
	{"impact_generic_iface", "impact", map[string]any{"names": []string{"boxes.IntGetter.Get"}}},
	{"trace_in_generic", "trace", map[string]any{"name": "boxes.Box.Get"}},
	{"symbol_generic_method", "symbol", map[string]any{"name": "boxes.Box.Get"}},
	{"implements_type", "implements", map[string]any{"name": "shapes.Circle"}},
	{"implements_error", "implements", map[string]any{"name": "error"}},
	{"implements_func", "implements", map[string]any{"name": "shapes.Total"}},
	{"refs_type", "refs", map[string]any{"name": "shapes.Square"}},
	{"refs_page", "refs", map[string]any{"name": "shapes.Shape", "limit": 4}},
	{"package_shapes", "package", map[string]any{"path": "shapes"}},
	{"package_demo", "package", map[string]any{"path": "cmd/demo"}},
	{"package_missing", "package", map[string]any{"path": "nope"}},
	{"impact_method", "impact", map[string]any{"names": []string{"shapes.(*Square).Area"}}},
	{"impact_iface", "impact", map[string]any{"names": []string{"shapes.Visitor"}}},
	{"impact_mixed", "impact", map[string]any{"names": []string{"Nope", "shapes.worker"}}},
	{"impact_iface_method", "impact", map[string]any{"names": []string{"shapes.Visitor.Visit"}}},
	{"trace_in_ref", "trace", map[string]any{"name": "smaller"}},
	{"trace_recursive", "trace", map[string]any{"name": "Depth"}},
	{"trace_out_ref", "trace", map[string]any{"name": "smallest", "direction": "out"}},
	// Dynamic calls: VTA resolved Walk's call site to the mock only, so printer.Visit
	// has no caller, not "Walk [iface]"; a [dyn] call does not name its
	// target, so refs leaves it to trace; impact of the interface's other
	// implementation, likewise, has no [iface] hit from Walk.
	{"trace_in_dyn_precise", "trace", map[string]any{"name": "printer.Visit"}},
	{"refs_method_dyn", "refs", map[string]any{"name": "shapes.Circle.Area"}},
	{"impact_dyn_precise", "impact", map[string]any{"names": []string{"printer.Visit"}}},
	{"symbol_dyn_precise", "symbol", map[string]any{"name": "printer.Visit"}},
	// impact diff=: a canned diff (fakeDiff): a field, a method body, a deletion inside
	// Total and one between declarations, an import, a changed test, an
	// untracked file, a deleted file, a file of another module, a README.
	{"impact_diff", "impact", map[string]any{"diff": "HEAD"}},
}

func TestToolsGolden(t *testing.T) {
	_, cs := connect(t, fixtureDir)
	for _, c := range goldenCases {
		t.Run(c.file, func(t *testing.T) { checkGolden(t, cs, "testdata", c.file, c.tool, c.args) })
	}
}

// The questions examples/bookshop/compare.sh measures, plus the cases that
// bookshop exposed (self-dispatch through an interface, smart case, field
// order). These outputs are what the example's README describes.
var bookshopCases = []struct {
	file string
	tool string
	args map[string]any
}{
	{"implements_repository", "implements", map[string]any{"name": "store.Repository"}},
	{"trace_placeorder", "trace", map[string]any{"name": "PlaceOrder", "depth": 3}},
	{"impact_save", "impact", map[string]any{"names": []string{"store.Repository.Save"}}},
	{"implements_handler", "implements", map[string]any{"name": "net/http.Handler"}},
	{"package_orders", "package", map[string]any{"path": "orders"}},
	{"refs_errnotfound", "refs", map[string]any{"name": "catalog.ErrNotFound"}},
	{"symbol_placeorder", "symbol", map[string]any{"name": "PlaceOrder"}},
	{"trace_lru_put", "trace", map[string]any{"name": "lru.Cache.Put"}},
	{"search_notif", "search", map[string]any{"query": "notif", "limit": 6}},
	{"symbol_cached", "symbol", map[string]any{"name": "Cached"}},
	{"trace_handler_ref", "trace", map[string]any{"name": "handlePlaceOrder"}},
}

func TestBookshopGolden(t *testing.T) {
	_, cs := connect(t, "../../examples/bookshop")
	for _, c := range bookshopCases {
		t.Run(c.file, func(t *testing.T) {
			checkGolden(t, cs, filepath.Join("testdata", "bookshop"), c.file, c.tool, c.args)
		})
	}
}

func TestRPCDispatchGolden(t *testing.T) {
	_, cs := connect(t, fixtureDir+"/integrations")
	for _, handler := range []string{"watch", "unknownLookup"} {
		t.Run(handler, func(t *testing.T) {
			checkGolden(t, cs, "testdata", "trace_rpc_"+handler, "trace", map[string]any{
				"name": "rpcfixture." + handler, "direction": "out", "depth": 2,
			})
		})
	}
}

// checkGolden calls a tool and compares its output with dir/file.golden,
// after checking the output's budget and that it leaks no absolute paths.
func checkGolden(t *testing.T, cs *mcp.ClientSession, dir, file, tool string, args map[string]any) {
	t.Helper()
	got := call(t, cs, tool, args)
	if strings.ContainsAny(got, "\r") || strings.Contains(got, `:\`) || strings.Contains(got, "/Users/") {
		t.Errorf("output leaks \\r or an absolute path:\n%s", got)
	}
	budget := budgets[tool]
	if args["source"] == true {
		budget += render.BudgetSource
	}
	if n := render.EstimateTokens(got); n > budget {
		t.Errorf("%d tokens, budget %d", n, budget)
	}
	golden := filepath.Join(dir, file+".golden")
	if *update {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("%v (run: go test ./internal/mcpserver -update)", err)
	}
	if got != string(want) {
		t.Errorf("output differs from %s\n--- got\n%s--- want\n%s", golden, got, want)
	}
}

// Tool schemas and the instructions are paid for on every agent turn.
func TestToolListCost(t *testing.T) {
	for _, viewer := range []bool{false, true} {
		checkTools(t, viewer)
	}
}
func checkTools(t *testing.T, viewer bool) {
	_, cs := connectMode(t, fixtureDir, viewer)
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(res.Tools)
	if err != nil {
		t.Fatal(err)
	}
	cost := render.EstimateTokens(string(data)) + render.EstimateTokens(Instructions)
	t.Logf("tools/list + instructions ≈ %d tokens for %d tools", cost, len(res.Tools))
	if cost > 1500 {
		t.Errorf("tools/list + instructions ≈ %d tokens; budget 1500", cost)
	}

	wantRequired := map[string][]string{
		"overview": nil, "reindex": nil,
		"search": {"query"}, "symbol": {"name"}, "trace": {"name"}, "implements": {"name"},
		"refs": {"name"}, "package": {"path"}, "impact": nil,
	}
	if viewer {
		wantRequired["architecture_snapshot"] = nil
	}
	var names []string
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
		if tool.OutputSchema != nil {
			t.Errorf("%s has an output schema; results are text", tool.Name)
		}
		schema, _ := tool.InputSchema.(map[string]any)
		var req []string
		if r, ok := schema["required"].([]any); ok {
			for _, x := range r {
				req = append(req, x.(string))
			}
		}
		slices.Sort(req)
		if want, ok := wantRequired[tool.Name]; !ok {
			t.Errorf("unexpected tool %s", tool.Name)
		} else if !slices.Equal(req, want) {
			t.Errorf("%s requires %v, want %v", tool.Name, req, want)
		}
	}
	if len(names) != len(wantRequired) {
		t.Errorf("tools = %v, want these %d", names, len(wantRequired))
	}
}

func TestSnapshotGolden(t *testing.T) {
	_, cs := connectMode(t, fixtureDir, true)
	got := call(t, cs, "architecture_snapshot", map[string]any{"view": "overview", "image": false})
	if render.EstimateTokens(got) > 800 {
		t.Fatal("snapshot over budget")
	}
	const file = "testdata/architecture_snapshot.golden"
	if *update {
		if err := os.WriteFile(file, []byte(got), 0644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(file)
	if err != nil || got != string(want) {
		t.Fatalf("snapshot differs: %v\n%s", err, got)
	}
}

// After a file changes, the next call reindexes before answering.
func TestReindexesWhenFilesChange(t *testing.T) {
	dir := t.TempDir()
	copyTree(t, fixtureDir, dir)
	s, cs := connect(t, dir)
	if out := call(t, cs, "search", map[string]any{"query": "Hexagon"}); !strings.Contains(out, "no matches") {
		t.Fatalf("Hexagon exists before it was written:\n%s", out)
	}
	s.idx.SetRecheck(0)

	src := "package shapes\n\n// Hexagon is added while the server runs.\ntype Hexagon struct{ Side float64 }\n"
	if err := os.WriteFile(filepath.Join(dir, "shapes", "hexagon.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	out := call(t, cs, "search", map[string]any{"query": "Hexagon"})
	if !strings.HasPrefix(out, "reindexed: 1 files changed") || !strings.Contains(out, "struct shapes.Hexagon  shapes/hexagon.go:4") {
		t.Fatalf("the new file was not picked up:\n%s", out)
	}
	if out := call(t, cs, "search", map[string]any{"query": "Hexagon"}); strings.HasPrefix(out, "reindexed") {
		t.Fatalf("reindexed again without changes:\n%s", out)
	}
	if out := call(t, cs, "reindex", nil); !strings.HasPrefix(out, "indexed example.com/fixture in") {
		t.Fatalf("reindex = %q", out)
	}
}

// impact diff= maps a diff's line numbers onto the graph, so it looks at the
// files at once, inside the recheck interval that other tools honour.
func TestImpactDiffIgnoresRecheckInterval(t *testing.T) {
	dir := t.TempDir()
	copyTree(t, fixtureDir, dir)
	s, cs := connect(t, dir)
	call(t, cs, "overview", nil)
	s.idx.SetRecheck(time.Hour)
	src := "package shapes\n\ntype Hexagon struct{ Side float64 }\n"
	if err := os.WriteFile(filepath.Join(dir, "shapes", "hexagon.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	if out := call(t, cs, "search", map[string]any{"query": "Hexagon"}); !strings.Contains(out, "no matches") {
		t.Fatalf("search checked the files inside the interval; this test needs it not to:\n%s", out)
	}
	out := call(t, cs, "impact", map[string]any{"diff": "HEAD"})
	if !strings.HasPrefix(out, "reindexed: 1 files changed") {
		t.Fatalf("impact diff= answered from the old graph:\n%s", out)
	}
}

func copyTree(t *testing.T, from, to string) {
	t.Helper()
	err := filepath.WalkDir(from, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, path)
		dst := filepath.Join(to, rel)
		if d.IsDir() {
			return os.MkdirAll(dst, 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(dst, data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Code mid-edit does not type-check. The server still answers from what did,
// says so once, and keeps absolute paths out of the message.
func TestWarnsWhenCodeIsBroken(t *testing.T) {
	dir := t.TempDir()
	copyTree(t, fixtureDir, dir)
	s, cs := connect(t, dir)
	call(t, cs, "overview", nil)
	s.idx.SetRecheck(0)

	if err := os.WriteFile(filepath.Join(dir, "shapes", "broken.go"), []byte("package shapes\n\nfunc Half( {\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := call(t, cs, "symbol", map[string]any{"name": "shapes.Total"})
	first, rest, _ := strings.Cut(out, "\n")
	if !strings.HasPrefix(first, "reindexed: 1 files changed") || !strings.Contains(first, "load/type errors, results may be incomplete; first: shapes/broken.go:3") {
		t.Errorf("note = %q", first)
	}
	if strings.Contains(first, dir) || strings.Contains(first, `:\`) {
		t.Errorf("note leaks an absolute path: %q", first)
	}
	if !strings.HasPrefix(rest, "func shapes.Total") {
		t.Errorf("no answer after the note:\n%s", out)
	}
	if again := call(t, cs, "symbol", map[string]any{"name": "shapes.Total"}); strings.Contains(again, "errors") {
		t.Errorf("the error note repeats without a change:\n%s", again)
	}
}
