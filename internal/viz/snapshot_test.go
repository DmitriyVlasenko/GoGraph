package viz

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DmitriyVlasenko/GoGraph/internal/render"
)

func TestSnapshotBoundary(t *testing.T) {
	s, base := start(t, "../../examples/bookshop")
	if code, _ := get(t, base, "/api/board-session"); code != 404 {
		t.Fatal("capture exposed by serve")
	}
	s.EnableSnapshots("127.0.0.1:7777")
	h := s.snapshots
	w := httptest.NewRecorder()
	h.listen(w, httptest.NewRequest("GET", "http://localhost/api/board-session", nil))
	if w.Code != 403 {
		t.Fatal("foreign stream")
	}
	testImage := func(width int) []byte {
		var buf bytes.Buffer
		if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, width, 3))); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	good := testImage(3)
	for _, bad := range [][]byte{nil, good[:len(good)-1], testImage(1601), make([]byte, maxPNG+1)} {
		if validPNG(bad) {
			t.Fatal("invalid PNG accepted")
		}
	}
	if !validPNG(good) {
		t.Fatal("valid image rejected")
	}
	const host = "127.0.0.1:7777"
	v := &viewer{host, make(chan *captureRequest), make(chan struct{})}
	h.boards["first"] = v
	h.boards["second"] = v
	ctx := context.Background()
	key, data := s.Snapshot(ctx, SnapshotInput{})
	if !strings.Contains(key, "Choose viewer") || len(data) > 0 {
		t.Fatal(key)
	}
	delete(h.boards, "second")
	h.timeout = 5 * time.Millisecond
	key, data = s.Snapshot(ctx, SnapshotInput{View: "flow", Route: "POST /orders"})
	if !strings.Contains(key, "timed out") || !strings.Contains(key, "notifyAsync") || render.EstimateTokens(key) > 800 || data != nil {
		t.Fatal(key)
	}
	h.timeout = 5 * time.Second

	post := func(result captureResult, origin string, want int) {
		body, _ := json.Marshal(result)
		r := httptest.NewRequest("POST", "http://"+host+"/api/board-capture", bytes.NewReader(body))
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.receive(w, r)
		if w.Code != want {
			t.Fatalf("got %d, want %d", w.Code, want)
		}
	}
	for _, stale := range []bool{false, true} {
		type answer struct {
			key  string
			data []byte
		}
		done := make(chan answer, 1)
		go func() { k, d := s.Snapshot(ctx, SnapshotInput{}); done <- answer{k, d} }()
		var req *captureRequest
		select {
		case req = <-v.send:
		case <-time.After(time.Second):
			t.Fatal("no request")
		}
		const origin = "http://" + host
		res := captureResult{ID: req.ID, Viewer: "wrong", Revision: req.Revision, Scope: map[string]string{"mode": "overview", "search": "SENSITIVE_SENTINEL", "possible": "SENSITIVE_SENTINEL"}, Visible: []int{0, 4}, Selected: 1, PNG: good}
		post(res, origin, 409)
		res.Viewer = req.Viewer
		post(res, "https://foreign.invalid", 403)
		res.Revision++
		post(res, origin, 409)
		res.Revision--
		if stale {
			if _, _, err := s.use.Engine(ctx, true); err != nil {
				t.Fatal(err)
			}
		}
		post(res, origin, 204)
		post(res, origin, 409)
		a := <-done
		if stale {
			if a.data != nil || !strings.Contains(a.key, "Stale") {
				t.Fatal("stale image delivered")
			}
		} else if !bytes.Equal(a.data, good) || !strings.Contains(a.key, "1 httpapi") || !strings.Contains(a.key, "2 httpapi → store") || strings.Contains(a.key, "catalog") || strings.Contains(a.key, "SENSITIVE_SENTINEL") {
			t.Fatal(a.key)
		}
	}
}

func TestSnapshotAmbiguous(t *testing.T) {
	s, _ := start(t, "../../testdata/fixture/flows")
	key, data := s.Snapshot(context.Background(), SnapshotInput{View: "flow", Route: "GET /shared"})
	if strings.Count(key, "GET /shared") != 2 || len(data) > 0 || !strings.Contains(key, "Choose route") {
		t.Fatal(key)
	}
}
