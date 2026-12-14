package viz

import (
	"context"
	"encoding/json"
	"flag"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DmitriyVlasenko/GoGraph/internal/live"
)

var update = flag.Bool("update", false, "rewrite golden files in testdata/")

// start serves the viewer for the module in dir and returns its base URL.
func start(t *testing.T, dir string) (*Server, string) {
	t.Helper()
	idx := live.New(dir, t.TempDir(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	idx.Start()
	s := New(idx)
	ts := httptest.NewUnstartedServer(nil)
	ts.Config.Handler = s.Handler(LoopbackHosts(ts.Listener.Addr().String())...)
	ts.Start()
	t.Cleanup(ts.Close)
	return s, ts.URL
}

func get(t *testing.T, base, path string) (int, string) {
	t.Helper()
	resp, err := http.Get(base + path)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body)
}

var apiCases = []struct {
	dir, file, path string
	status          int
}{
	{"../../testdata/fixture", "fixture_packages", "/api/graph?view=packages", 200},
	{"../../testdata/fixture", "fixture_symbols_shapes", "/api/graph?view=symbols&pkg=shapes", 200},
	{"../../testdata/fixture", "fixture_node_circle", "/api/node?id=" + url.QueryEscape("example.com/fixture/shapes.Circle"), 200},
	{"../../testdata/fixture", "fixture_node_name", "/api/node?q=Total", 200},
	{"../../testdata/fixture", "fixture_node_ambiguous", "/api/node?q=Area", 404},
	{"../../testdata/fixture", "fixture_search", "/api/search?q=shape", 200},
	{"../../testdata/fixture", "fixture_badpkg", "/api/graph?view=symbols&pkg=nope", 404},
	{"../../examples/bookshop", "bookshop_packages", "/api/graph?view=packages", 200},
	{"../../examples/bookshop", "bookshop_symbols_orders", "/api/graph?view=symbols&pkg=orders", 200},
	{"../../testdata/fixture/services", "services_map", "/api/architecture?mode=services", 200},
	{"../../examples/bookshop", "bookshop_overview", "/api/architecture?mode=overview", 200},
	{"../../examples/bookshop", "bookshop_post", "/api/architecture?mode=flow&route=POST+/orders", 200},
	{"../../examples/login", "login_overview", "/api/architecture?mode=overview", 200},
	{"../../examples/login", "login_system", "/api/architecture", 200},
	{"../../examples/bookshop", "bookshop_service", "/api/architecture?service=example.com/bookshop/cmd/bookshop.main", 200},
}

func TestAPIGolden(t *testing.T) {
	bases := map[string]string{}
	for _, c := range apiCases {
		if bases[c.dir] == "" {
			_, bases[c.dir] = start(t, c.dir) // on the parent t: shared by the subtests
		}
	}
	for _, c := range apiCases {
		t.Run(c.file, func(t *testing.T) {
			status, body := get(t, bases[c.dir], c.path)
			if status != c.status {
				t.Fatalf("status %d, want %d: %s", status, c.status, body)
			}
			if strings.Contains(body, `:\\`) || strings.Contains(body, "/Users/") || strings.Contains(body, `\r`) {
				t.Errorf("response leaks an absolute path or \\r:\n%s", body)
			}
			if status == 200 && !json.Valid([]byte(body)) {
				t.Fatalf("invalid JSON:\n%s", body)
			}
			golden := filepath.Join("testdata", c.file+".golden.json")
			if *update {
				os.MkdirAll("testdata", 0o755)
				if err := os.WriteFile(golden, []byte(body), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatalf("%v (run: go test ./internal/viz -update)", err)
			}
			if body != string(want) {
				t.Errorf("response differs from %s\n--- got\n%s\n--- want\n%s", golden, body, want)
			}
		})
	}
}

// The API serves source code: a page on another origin that resolves to
// 127.0.0.1 (DNS rebinding) must be refused by its Host header.
func TestRefusesForeignHost(t *testing.T) {
	_, base := start(t, "../../testdata/fixture")
	req, _ := http.NewRequest("GET", base+"/api/node?q=Total", nil)
	req.Host = "evil.example:80"
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status %d for a foreign Host, want 403", resp.StatusCode)
	}
	if resp.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Error("the API must not send CORS headers")
	}
}

// Views are capped and say how much they left out.
func TestViewsAreCapped(t *testing.T) {
	s, base := start(t, "../../testdata/fixture")
	s.limit = 3
	_, body := get(t, base, "/api/graph?view=symbols&pkg=shapes")
	var v View
	if err := json.Unmarshal([]byte(body), &v); err != nil {
		t.Fatal(err)
	}
	e, _, err := s.use.Engine(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	decls := 0
	for i := range e.G.Nodes[1:] {
		if n := &e.G.Nodes[i+1]; !n.External && drawable(n) {
			decls++
		}
	}
	if v.Omitted+len(v.Nodes) > decls {
		t.Errorf("%d omitted + %d shown > %d declarations: neighbours must be counted once each, not once per edge", v.Omitted, len(v.Nodes), decls)
	}
	if len(v.Nodes) > 3 || v.Omitted == 0 {
		t.Fatalf("%d nodes, %d omitted; want at most 3 and some omitted", len(v.Nodes), v.Omitted)
	}
	ids := map[string]bool{}
	for _, n := range v.Nodes {
		ids[n.ID] = true
	}
	for _, l := range v.Links {
		if !ids[l.Source] || !ids[l.Target] {
			t.Errorf("link %s -> %s points outside the view", l.Source, l.Target)
		}
	}
}

func TestServesFrontEnd(t *testing.T) {
	_, base := start(t, "../../testdata/fixture")
	// Explicit types: on Windows the registry can map .js to text/plain.
	for path, want := range map[string]string{"/": "text/html", "/app.js": "text/javascript", "/style.css": "text/css", "/board.js": "text/javascript", "/board.css": "text/css"} {
		resp, err := http.Get(base + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), want) {
			t.Errorf("GET %s = %d %s, want %s", path, resp.StatusCode, resp.Header.Get("Content-Type"), want)
		}
	}
	if status, _ := get(t, base, "/nope.js"); status != 404 {
		t.Errorf("GET /nope.js = %d, want 404", status)
	}
}

// With room for exactly the package's own declarations, every neighbour is
// cut: omitted must equal the number of distinct neighbours, however many
// edges lead to each.
func TestOmittedCountsNeighboursOnce(t *testing.T) {
	s, _ := start(t, "../../testdata/fixture")
	e, _, err := s.use.Engine(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	pkg, ok := e.FindPackage("shapes")
	if !ok {
		t.Fatal("no shapes package")
	}
	full := symbolsView(e, pkg, false, maxNodes)
	own, outer := 0, 0
	for _, n := range full.Nodes {
		if n.Outer {
			outer++
		} else {
			own++
		}
	}
	capped := symbolsView(e, pkg, false, own)
	if capped.Omitted != outer || len(capped.Nodes) != own {
		t.Fatalf("capped at %d: %d nodes, %d omitted; want %d nodes, %d omitted (distinct neighbours)",
			own, len(capped.Nodes), capped.Omitted, own, outer)
	}
}
