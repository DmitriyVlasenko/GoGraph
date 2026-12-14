package viz

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DmitriyVlasenko/GoGraph/internal/live"
)

// startLens serves a viewer whose lens is on, as in mcp --viz. The index is
// never started: the event stream does not need a graph.
func startLens(t *testing.T) (*live.Lens, *Server, string) {
	t.Helper()
	idx := live.New("../../testdata/fixture", t.TempDir(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	idx.Lens().Enable()
	s := New(idx)
	ts := httptest.NewUnstartedServer(nil)
	ts.Config.Handler = s.Handler(LoopbackHosts(ts.Listener.Addr().String())...)
	ts.Start()
	t.Cleanup(ts.Close)
	return idx.Lens(), s, ts.URL
}

// stream opens /api/events and returns a function reading the next event
// (id and data), skipping comments and the retry line.
func stream(t *testing.T, base, lastID string) func() (string, live.Event) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	req, _ := http.NewRequestWithContext(ctx, "GET", base+"/api/events", nil)
	if lastID != "" {
		req.Header.Set("Last-Event-ID", lastID)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("status %d, content type %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	lines := make(chan string)
	go func() {
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()
	return func() (string, live.Event) {
		t.Helper()
		var id string
		for {
			select {
			case l, ok := <-lines:
				if !ok {
					t.Fatal("stream closed")
				}
				switch {
				case strings.HasPrefix(l, "id: "):
					id = l[4:]
				case strings.HasPrefix(l, "data: "):
					var ev live.Event
					if err := json.Unmarshal([]byte(l[6:]), &ev); err != nil {
						t.Fatalf("bad data line %q: %v", l, err)
					}
					return id, ev
				}
			case <-time.After(10 * time.Second):
				t.Fatal("no event within 10s")
			}
		}
	}
}

// A late viewer gets the kept history, then live events; a reconnecting
// one resumes after its Last-Event-ID, unless the ID is from another
// process.
func TestEventStream(t *testing.T) {
	lens, s, base := startLens(t)
	lens.Publish(live.Event{Tool: "search", Args: json.RawMessage(`{"query":"area"}`), OK: true,
		Nodes: []live.LensNode{{ID: "example.com/fixture/shapes.Circle.Area", Name: "shapes.Circle.Area", Pkg: "shapes"}}})

	next := stream(t, base, "")
	id, ev := next()
	if id != s.epoch+".1" || ev.Tool != "search" || len(ev.Nodes) != 1 || ev.Nodes[0].Pkg != "shapes" {
		t.Fatalf("replayed event: id %q, %+v", id, ev)
	}
	lens.Publish(live.Event{Tool: "trace", OK: true})
	if id, ev := next(); id != s.epoch+".2" || ev.Tool != "trace" || ev.Nodes == nil {
		t.Fatalf("live event: id %q, %+v (nodes must be [] not null)", id, ev)
	}

	if _, ev := stream(t, base, s.epoch+".1")(); ev.Seq != 2 {
		t.Errorf("resume after .1 started at seq %d, want 2", ev.Seq)
	}
	if _, ev := stream(t, base, "previousprocess.2")(); ev.Seq != 1 {
		t.Errorf("an ID from another process skipped history: started at seq %d", ev.Seq)
	}
}

// Without an agent in the process (plain serve), the stream is absent, so
// the page hides the lens instead of waiting forever.
func TestEventStreamNeedsAnAgent(t *testing.T) {
	_, base := start(t, "../../testdata/fixture")
	if status, body := get(t, base, "/api/events"); status != 404 || !strings.Contains(body, "mcp --viz") {
		t.Errorf("status %d: %s", status, body)
	}
}
