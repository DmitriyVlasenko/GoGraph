package index

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
)

func TestArchitectureSites(t *testing.T) {
	for _, dir := range []string{fixtureDir + "/architecture", "../../examples/login", "../../examples/bookshop"} {
		g, r, err := Build(dir)
		if err != nil {
			t.Fatal(err)
		}
		if r.ErrorCount != 0 || r.Unresolved != 0 || r.Dynamic.Err != "" {
			t.Fatalf("%s: %+v", dir, r)
		}
		checkInvariants(t, g)
		if dir != fixtureDir+"/architecture" {
			continue
		}
		if len(g.Sites) != 8 {
			t.Fatalf("unexpected integration sites: %+v", g.Sites)
		}
		for _, s := range g.Sites {
			owner := g.Node(s.Owner)
			if (owner.Name != "main" && owner.Name != "check") || owner.Test || s.Line <= 0 {
				t.Errorf("bad owner: %+v", s)
			}
			switch s.Kind {
			case "route":
				if s.Path != "" && (s.Path != "/health" || s.Method != "GET") {
					t.Errorf("bad route: %+v", s)
				}
				if owner.Pkg == g.Module+"/cmd/a" && (s.Handler == 0 || g.Node(s.Handler).Name != "handle") {
					t.Errorf("bad handler: %+v", s)
				}
			case "http":
				if s.Path != "" && s.Path != "/health" {
					t.Errorf("unsafe path: %+v", s)
				}
			case "sql":
				if s.Driver != "sqlite" {
					t.Errorf("bad driver: %+v", s)
				}
			default:
				t.Errorf("unexpected site: %+v", s)
			}
		}
	}
}

func TestClientSites(t *testing.T) {
	g, r, err := Build(fixtureDir + "/services")
	if err != nil || r.ErrorCount != 0 || r.Unresolved != 0 {
		t.Fatalf("%v: %+v", err, r)
	}
	checkInvariants(t, g)
	got := map[string]int{}
	for _, s := range g.Sites {
		if s.Kind == "route" {
			continue
		}
		if s.API == "" || s.Line <= 0 || g.Node(s.Owner).Test || strings.Contains(fmt.Sprint(s), "secret") || strings.Contains(s.API, "Options") {
			t.Errorf("unsafe or invalid client site %+v", s)
		}
		got[s.Product+"/"+s.Action]++
	}
	want := map[string]int{
		"Redis/setup": 2, "Redis/read": 1, "Redis/write": 1,
		"Kafka/setup": 2, "Kafka/publish": 1, "Kafka/consume": 1,
		"PostgreSQL/setup": 2, "PostgreSQL/execute": 1, "/setup": 1, "MySQL/setup": 1,
	}
	if !maps.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestRouterSites(t *testing.T) {
	g, report, err := Build(fixtureDir + "/routers")
	if err != nil || report.ErrorCount != 0 || report.Unresolved != 0 {
		t.Fatalf("%v: %+v", err, report)
	}
	checkInvariants(t, g)
	got := map[string]string{}
	for _, site := range g.Sites {
		if site.Kind != "route" {
			continue
		}
		if site.Handler == 0 || site.Line == 0 {
			t.Fatalf("missing source or handler: %+v", site)
		}
		pattern := site.Path
		if site.PathSuffix != "" {
			if site.Path != "" {
				t.Fatalf("partial route also has an exact path: %+v", site)
			}
			pattern = "…" + site.PathSuffix
		}
		key := strings.TrimSpace(site.Method + " " + pattern)
		if _, ok := got[key]; ok {
			t.Errorf("duplicate route %q", key)
		}
		got[key] = g.Node(site.Handler).Name
	}
	want := map[string]string{
		"GET /health":              "health",
		"GET /api/cross-package":   "health",
		"POST /api/write/entries":  "save",
		"GET /catalog/{id:[0-9]+}": "health",
		"GET /catalog/files/*":     "health",
		"HEAD …/unknown":           "health", // computed chi mount prefix
		"GET /v2/items":            "health",
		"POST /v2/items":           "health",
		"DELETE /v2/items/{id}":    "health",
		"DELETE …/tail":            "health",
		"PUT /v2/save":             "health",
		"/v2/any":                  "health",
		"/v2/computed":             "health", // method cannot be resolved
		"…/unknown":                "health", // computed mux subrouter prefix
		"GET …/joined/{id}":        "health",
		"POST /fixed/joined":       "health",
		"PUT":                      "health", // computed final segment
		"PATCH …/router-local":     "health",
	}
	if !maps.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestHTTPRequestEvidence(t *testing.T) {
	g, report, err := Build(fixtureDir + "/routers")
	if err != nil || report.ErrorCount != 0 || report.Unresolved != 0 {
		t.Fatalf("%v: %+v", err, report)
	}
	var got []string
	for _, s := range g.Sites {
		if s.Kind == "http" && g.Node(s.Owner).Name == "pathRequests" {
			got = append(got, strings.TrimSpace(s.Method+" "+s.Path))
		}
	}
	want := []string{"POST /report", "GET", ""}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestSQLProduct(t *testing.T) {
	for driver, want := range map[string]string{
		"pgx/v5": "PostgreSQL", "postgres": "PostgreSQL", "sqlite3": "SQLite", "mysql": "MySQL",
		"mssql": "SQL Server", "clickhouse": "ClickHouse", "custom": "", "postgres://secret": "", "": "",
	} {
		if got := sqlProduct(driver); got != want {
			t.Errorf("%q: got %q, want %q", driver, got, want)
		}
	}
}
