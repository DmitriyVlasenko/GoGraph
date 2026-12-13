package viz

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestPartialRouteAndHTTPClientEvidence(t *testing.T) {
	_, base := start(t, "../../testdata/fixture/routers")
	routes := loadBoard(t, base, "?mode=overview&list=routes&q=joined%2F")
	if len(routes.Items) != 1 {
		t.Fatalf("want one matched route: %+v", routes.Items)
	}
	item := routes.Items[0]
	if item.Name != "GET …/joined/{id}" || !strings.HasSuffix(item.ID, ":GET (computed)") {
		t.Fatalf("route suffix was lost, treated as exact, or changed the old ID: %+v", item)
	}
	flow := loadBoard(t, base, "?mode=flow&route="+url.QueryEscape(item.ID))
	if len(flow.Nodes) == 0 || flow.Nodes[0].Name != item.Name {
		t.Fatalf("partial route does not open its flow: %+v", flow)
	}
	status, body := get(t, base, "/api/architecture?mode=services&category=http&list=members&q=report")
	if status != 200 || !strings.Contains(body, "POST /report") || strings.Contains(body, "fixture-secret") || strings.Contains(body, "fixture-private") {
		t.Fatalf("unexpected HTTP metadata: HTTP %d %s", status, body)
	}
}

func TestOverviewAndFlow(t *testing.T) {
	_, base := start(t, "../../examples/bookshop")
	a := loadBoard(t, base, "?mode=overview")
	if len(a.Nodes) != 4 || len(a.Links) != 4 || a.RouteCount != 2 || a.Startup != 9 {
		t.Fatalf("overview: %+v", a)
	}
	if d := loadBoard(t, base, "?mode=detailed&service="+a.Service); len(d.Nodes) != 10 || len(d.Links) != 17 {
		t.Fatal("Detailed changed")
	}
	for _, n := range a.Nodes {
		if n.Name == "store" && len(n.Packages) != 3 {
			t.Errorf("implementations lost: %+v", n)
		}
		for _, ev := range n.Evidence {
			if strings.Contains(ev.Detail, "startup") {
				t.Fatal(ev)
			}
		}
	}
	const prefix = "?mode=flow&route="
	for route, want := range map[string]string{
		"POST /orders": "POST /orders,handlePlaceOrder,PlaceOrder,Repository.Get,Repository.Save,Book.Price,notifyAsync,Notifier.Notify",
		"GET /books":   "GET /books,handleListBooks,Repository.List",
	} {
		path := prefix + url.QueryEscape(route)
		a := loadBoard(t, base, path)
		var names []string
		for _, n := range a.Nodes {
			names = append(names, n.Name)
		}
		if strings.Join(names, ",") != want || a.Hidden != 2 {
			t.Fatalf("%v hidden=%d", names, a.Hidden)
		}
		expanded := loadBoard(t, base, path+"&possible=1&more=1")
		var async, cached, helper bool
		for _, l := range expanded.Links {
			if strings.HasSuffix(l.Target, ".notifyAsync") && l.Label == "go" {
				async = true
			}
			if strings.HasSuffix(l.Target, ".writeError") {
				helper = true
			}
			if strings.HasSuffix(l.Source, ".PlaceOrder") {
				if strings.Contains(l.Target, "Memory") || l.Mark == "iface" {
					t.Error("spurious dispatch", l)
				}
				if strings.Contains(l.Target, "Cached") && l.Mark == "dyn" {
					cached = true
				}
			}
			if strings.Contains(l.Source, "Cached") && l.Mark == "" {
				t.Error("lost downstream uncertainty", l)
			}
		}
		if !helper || route == "POST /orders" && (!async || !cached) {
			t.Fatal("missing branch")
		}
	}
	for _, path := range []string{"?mode=unknown", prefix + "unknown", prefix + "GET+/books&focus=example.com/bookshop/orders.(*Service).PlaceOrder", "?mode=overview&focus=bad"} {
		if status, _ := get(t, base, "/api/architecture"+path); status < 400 {
			t.Error(path)
		}
	}
}

func TestRegistrationBoundaries(t *testing.T) {
	_, base := start(t, "../../testdata/fixture/flows")
	a := loadBoard(t, base, "?mode=overview")
	if len(a.Routes) != 4 {
		t.Fatal(a.Routes)
	}
	if code, _ := get(t, base, "/api/architecture?mode=flow&route=GET+/shared"); code != 409 {
		t.Fatal(code)
	}
	ids := map[string]bool{}
	for _, r := range a.Routes {
		if ids[r.ID] {
			t.Fatal("duplicate", r)
		}
		ids[r.ID] = true
		f := loadBoard(t, base, "?mode=flow&route="+url.QueryEscape(r.ID))
		if r.Name != "GET /shared" {
			if f.Gap == "" || len(f.Nodes) != 1 || len(f.Links) != 0 {
				t.Fatal("fabricated path", r, f)
			}
			continue
		}
		if len(f.Nodes) != 5 || f.Nodes[2].Name != "shared" || f.Nodes[4].Kind != "return" {
			t.Fatalf("bad recursion or reference path %+v", f.Nodes)
		}
	}
}

func TestOverviewIntegrations(t *testing.T) {
	_, base := start(t, "../../testdata/fixture/architecture")
	a := loadBoard(t, base, "?mode=overview")
	if a.RouteCount != 3 {
		t.Fatal(a)
	}
	found := false
	for _, n := range a.Nodes {
		if n.Kind == "http" && n.Name == "GET /health" && len(n.Evidence) == 3 {
			found = true
		}
	}
	if !found {
		t.Fatal("lost competing HTTP sites")
	}
	_, login := start(t, "../../examples/login")
	a = loadBoard(t, login, "?mode=overview")
	if len(a.Nodes) != 2 || len(a.Links) != 1 || a.Links[0].Mark != "inferred" || len(a.Links[0].Evidence) != 2 {
		t.Fatal(a)
	}
	f := loadBoard(t, login, "?mode=flow&route=POST+/session")
	if len(f.Nodes) != 3 || f.Nodes[2].Kind != "http" {
		t.Fatal("expected terminal HTTP site")
	}
}

func TestOverviewScale(t *testing.T) {
	root := t.TempDir()
	write := func(name, body string) {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.org/scale\n\ngo 1.22\n")
	pkg := func(i int) string { return fmt.Sprintf("area%02d/pkg%02d", i/5, i) }
	for i := range 75 {
		body := "package item\n"
		if i > 0 {
			body += fmt.Sprintf("import _ %q\n", "example.org/scale/"+pkg(i-1))
		}
		write(pkg(i)+"/file.go", body)
	}
	s, base := start(t, root)
	const path = "?mode=overview"
	a := loadBoard(t, base, path)
	if len(a.Nodes) != 12 || len(a.Links) > 16 || a.Collapsed != 60 || a.Omitted != 3 || len(a.Links)+a.MoreLinks != 14 {
		t.Fatal(a)
	}
	page := loadBoard(t, base, path+"&list=members&offset=72")
	if page.Total != 149 || len(page.Items) != 24 {
		t.Fatalf("members+links: %+v", page)
	}
	last := loadBoard(t, base, path+"&list=members&q=pkg74")
	if len(last.Items) == 0 || last.Items[0].ID != "example.org/scale/area14/pkg74" {
		t.Fatal(last.Items)
	}
	if f := loadBoard(t, base, path+"&focus="+last.Items[0].ID); len(f.Nodes) != 2 || f.Filtered != 73 {
		t.Fatal(f)
	}
	if _, _, err := s.use.Engine(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	second := loadBoard(t, base, path)
	if a.Revision == second.Revision {
		t.Fatal("no new revision")
	}
	a.Revision = second.Revision
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(second)
	if string(x) != string(y) {
		t.Fatal("unstable grouping")
	}
	var times []time.Duration
	for range 40 {
		start := time.Now()
		get(t, base, "/api/architecture"+path)
		times = append(times, time.Since(start))
	}
	slices.Sort(times)
	t.Log("warm API p95", times[37])
}
