package viz

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestServiceMap(t *testing.T) {
	s, base := start(t, "../../testdata/fixture/services")
	const mode = "?mode=services"
	for filter, counts := range map[string][3]int{
		"":                    {2, 4, 6},
		"&category=cache":     {2, 1, 2},
		"&category=database":  {1, 2, 2},
		"&category=messaging": {2, 1, 2},
		"&category=http":      {1, 0, 0},
		"&service=example.com/services/cmd/worker.main": {1, 2, 2},
	} {
		a := loadBoard(t, base, mode+filter)
		if got := [3]int{a.Programs, a.Dependencies, len(a.Links)}; got != counts || len(a.Nodes) != counts[0]+counts[1] {
			t.Errorf("%s: got %v, want %v", filter, got, counts)
		}
	}
	if status, _ := get(t, base, "/api/architecture"+mode+"&category=other"); status != 400 {
		t.Errorf("invalid category: %d", status)
	}
	s.EnableSnapshots("127.0.0.1:7777")
	key, png := s.Snapshot(t.Context(), SnapshotInput{View: "services"})
	if len(png) > 0 || !strings.Contains(key, "Kafka") || !strings.Contains(key, "PostgreSQL") || strings.Contains(key, "secret") {
		t.Fatal(key)
	}

	s.limit = 2
	a := loadBoard(t, base, mode+"&list=members&group=tech:Kafka&focus=tech:Redis")
	if len(a.Nodes) != 2 || a.Omitted != 1 || a.Filtered != 3 || a.Nodes[0].ID != "tech:Redis" || a.Total != 4 || len(a.Items) != 4 {
		t.Fatalf("lost hidden sites: %+v", a)
	}
	for _, item := range a.Items {
		if item.Kind != "site" || item.Group != "tech:Kafka" || item.Service == "" || item.Location == "" {
			t.Errorf("invalid choice %+v", item)
		}
	}
	a = loadBoard(t, base, mode+"&list=members&q=WriteMessages")
	if a.Total != 1 || !strings.Contains(a.Items[0].Name, "publish") {
		t.Fatalf("search %+v", a.Items)
	}
}

func TestServiceDispatchCompactionKeepsConfidenceSamples(t *testing.T) {
	b := board{blocks: map[string]*Block{}, links: map[[4]string]*Connection{}, limit: 20}
	b.block("app", "App", "command", "")
	b.block("tool", "Tool", "command", "")
	b.block("prom", "Prometheus", "metrics", "")
	b.block("http", "HTTP", "http", "")
	for i := range maxLinkEvidence + 3 {
		b.connect("app", "prom", "record", "", Evidence{Line: int32(i + 1)})
	}
	b.connect("app", "prom", "record", "dyn", Evidence{Line: 30, Mark: "dyn"})
	b.connect("app", "prom", "record", "iface", Evidence{Line: 31, Mark: "iface"})
	b.connect("tool", "prom", "record", "dyn", Evidence{Mark: "dyn"})
	b.connect("app", "prom", "expose", "dyn", Evidence{Mark: "dyn"})
	b.connect("app", "http", "GET /", "inferred", Evidence{})

	b.compactServiceDispatch()
	if len(b.Links) != 4 {
		t.Fatalf("want 4 links, got %d", len(b.Links))
	}
	for _, k := range [][4]string{
		{"tool", "prom", "record", "dyn"},
		{"app", "prom", "expose", "dyn"},
		{"app", "http", "GET /", "inferred"},
	} {
		if b.links[k] == nil {
			t.Errorf("missing distinct link: %v", k)
		}
	}
	l := b.links[[4]string{"app", "prom", "record", ""}]
	if len(l.Evidence) != maxLinkEvidence || l.More != 5 {
		t.Fatalf("bad evidence cap or omitted count: %+v", l)
	}
	if l.Evidence[0].Mark != "" || l.Evidence[1].Mark != "dyn" || l.Evidence[2].Mark != "iface" {
		t.Fatalf("missing confidence samples: %+v", l.Evidence[:3])
	}
}

func TestServiceFlow(t *testing.T) {
	_, base := start(t, "../../testdata/fixture/services")
	for route, want := range map[string]map[string]string{
		"POST+/orders": {"PostgreSQL": "execute", "Kafka": "publish"},
		"GET+/orders":  {"Redis": "read"},
	} {
		a := loadBoard(t, base, "?mode=flow&route="+route)
		got := map[string]string{}
		for _, n := range a.Nodes {
			if technology(n) {
				got[n.Name] = n.Detail
			}
		}
		if !maps.Equal(got, want) {
			t.Errorf("%s: got %v, want %v", route, got, want)
		}
	}
}

func TestTelemetryServices(t *testing.T) {
	_, base := start(t, "../../testdata/fixture/telemetry")
	for filter, want := range map[string]map[string]string{
		"database": {"Cassandra": "execute · query"},
		"metrics":  {"Prometheus": "expose · record · register"},
		"logging":  {"slog": "log", "Zap": "log", "Zerolog": "log", "Logrus": "log"},
	} {
		a := loadBoard(t, base, "?mode=services&category="+filter)
		got := map[string]string{}
		for _, n := range a.Nodes {
			if technology(n) {
				if n.Kind != filter {
					t.Errorf("unexpected category %s for %s", n.Kind, n.Name)
				}
				got[n.Name] = n.Detail
			}
		}
		if !maps.Equal(got, want) || a.Dependencies != len(want) {
			t.Errorf("%s: got %v, want %v", filter, got, want)
		}
	}
	status, body := get(t, base, "/api/architecture?mode=services&list=members&group=tech:Cassandra")
	if status != 200 || !strings.Contains(body, "ExecContext") || strings.Contains(body, "fixture-secret") || strings.Contains(body, "fixture_secret") {
		t.Fatalf("unexpected Cassandra evidence: HTTP %d %s", status, body)
	}
	status, body = get(t, base, "/api/architecture?mode=flow&route=GET+/items")
	if status != 200 || strings.Contains(body, "fixture-secret") || strings.Contains(body, "fixture_secret") {
		t.Fatalf("unexpected flow evidence: HTTP %d %s", status, body)
	}
	for _, api := range []string{"Counter", "InfoContext", "Infow", ".Msg", ".Debugf", ".Scan"} {
		if !strings.Contains(body, api) {
			t.Errorf("flow missing %s", api)
		}
	}
}

func TestIntegrationServices(t *testing.T) {
	_, base := start(t, "../../testdata/fixture/integrations")
	for category, want := range map[string]map[string]string{
		"observability": {"OpenTelemetry": "export · trace", "Sentry": "report"},
		"rpc":           {"gRPC": "invoke · register", "ConnectRPC": "invoke · register"},
		"storage":       {"Amazon S3": "delete · read · write", "MinIO": "read · write", "Google Cloud Storage": "read · write", "Azure Blob Storage": "read · write"},
		"tasks":         {"Temporal": "register · run activity · start workflow", "Asynq": "enqueue · register", "cron": "run scheduler · schedule"},
		"search":        {"Elasticsearch": "query", "OpenSearch": "query"},
	} {
		board := loadBoard(t, base, "?mode=services&category="+category)
		got := map[string]string{}
		for _, node := range board.Nodes {
			if node.Kind == category {
				got[node.Name] = node.Detail
			}
		}
		if !maps.Equal(got, want) || board.Dependencies != len(want) {
			t.Errorf("%s: got %v, want %v", category, got, want)
		}
	}
	for query, want := range map[string][]string{
		"mode=services&list=members&group=tech:OpenTelemetry": {"otlptracehttp.New", "Tracer.Start"},
		"mode=services&list=members&group=tech:gRPC":          {"RegisterService · /fixture.Catalog/Lookup", "RegisterService · /fixture.Catalog/Watch", "Invoke · /fixture.Catalog/Lookup", "NewStream · /fixture.Catalog/Watch"},
		"mode=services&list=members&group=tech:ConnectRPC":    {"NewUnaryHandler · /fixture.Catalog/Lookup", "NewClient · /fixture.Catalog/Lookup", "CallUnary"},
		"mode=flow&route=GET+/lookup":                         {"OpenTelemetry", "Sentry", "gRPC", "ConnectRPC", "Invoke · /fixture.Catalog/Lookup"},
		"mode=flow&route=GET+/jobs":                           {"ExecuteWorkflow →", "RegisterWorkflow →", "HandleFunc →", "AddFunc →", "refreshCatalog"},
	} {
		status, body := get(t, base, "/api/architecture?"+query)
		if status != 200 || strings.Contains(body, "fixture-private") {
			t.Fatalf("%s: HTTP %d %s", query, status, body)
		}
		for _, evidence := range want {
			if !strings.Contains(body, evidence) {
				t.Errorf("%s: missing %q", query, evidence)
			}
		}
	}
}

func TestServicesUseCommandRPCRegistrations(t *testing.T) {
	_, base := start(t, "../../testdata/fixture/integrations")
	const prefix = "example.com/integrations/cmd/rpc-"
	for _, tt := range []struct {
		command string
		api     string
	}{{"primary", "Info"}, {"alternative", "Warn"}, {"client", ""}} {
		t.Run(tt.command, func(t *testing.T) {
			pkg := prefix + tt.command
			board := loadBoard(t, base, "?mode=services&service="+pkg+".main&list=members&group=tech:slog")
			got := map[string]bool{}
			for _, item := range board.Items {
				_, api, ok := strings.Cut(item.Name, "log/slog.")
				if !ok {
					t.Fatalf("unexpected evidence: %+v", item)
				}
				got[api] = true
			}
			want := map[string]bool{}
			if tt.api != "" {
				want[tt.api], want["Debug"], want["Error · possible iface"] = true, true, true
			}
			if !maps.Equal(got, want) {
				t.Fatalf("want %v, got %v", want, got)
			}
			if tt.api == "" {
				rpc := loadBoard(t, base, "?mode=services&service="+pkg+".main&list=members&group=tech:gRPC")
				if len(rpc.Items) != 1 || !strings.Contains(rpc.Items[0].Name, "NewStream · /fixture.Dispatch/Watch") {
					t.Fatalf("client lost its own RPC operation: %+v", rpc.Items)
				}
				return
			}
			var loggingLinks int
			for _, l := range board.Links {
				if l.Target != "tech:slog" {
					continue
				}
				loggingLinks++
				if l.Mark != "" || len(l.Evidence) != 3 || l.Evidence[1].Mark != "iface" ||
					!strings.Contains(l.Evidence[1].Detail, "possible iface") {
					t.Errorf("mixed sources lost their marks: %+v", l)
				}
			}
			if loggingLinks != 1 {
				t.Fatalf("want 1 logging link, got %d", loggingLinks)
			}
			detailed := loadBoard(t, base, "?mode=detailed&service="+pkg+".main&expand="+pkg)
			for _, l := range detailed.Links {
				if l.Source == pkg+".main" && l.Target == "example.com/integrations/rpcfixture" && l.Label == "registers" &&
					l.Mark == "" && l.Evidence[0].File == "cmd/rpc-"+tt.command+"/main.go" && l.Evidence[0].Line > 0 {
					return
				}
			}
			t.Fatal("missing source registration in Detailed")
		})
	}
}

func TestLibraryServiceMap(t *testing.T) {
	dir := t.TempDir()
	for file, src := range map[string]string{
		"go.mod": "module example.com/lib\n\ngo 1.22\n",
		"lib.go": `package lib
import "database/sql"
func Open() { _, _ = sql.Open("postgres","secret") }`,
	} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(src), 0644); err != nil {
			t.Fatal(err)
		}
	}
	_, base := start(t, dir)
	a := loadBoard(t, base, "?mode=services")
	if a.Programs != 0 || a.Dependencies != 1 || len(a.Links) != 1 || a.Links[0].Target != "tech:PostgreSQL" || a.Links[0].Source != "example.com/lib" {
		t.Fatalf("%+v", a)
	}
}

func TestServicesHTTPMatch(t *testing.T) {
	_, base := start(t, "../../examples/login")
	a := loadBoard(t, base, "?mode=services&category=http&list=members&q=POST+/login")
	if a.Programs != 2 || len(a.Links) != 1 || a.Links[0].Mark != "inferred" || len(a.Items) != 1 || a.Items[0].Kind != "site" || !strings.Contains(a.Items[0].Name, "possible") {
		t.Fatalf("HTTP evidence: %+v", a)
	}
}

func TestServiceDetails(t *testing.T) {
	_, base := start(t, "../../testdata/fixture/services")
	a := loadBoard(t, base, "?mode=detailed&service=example.com/services/cmd/api.main&expand=example.com/services/cmd/api")
	for _, l := range a.Links {
		if strings.HasSuffix(l.Source, ".broker") && strings.HasPrefix(l.Target, "tech:Kafka:") && l.Label == "setup" {
			return
		}
	}
	t.Fatal("missing Kafka writer literal in expanded package")
}
