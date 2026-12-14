package viz

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/DmitriyVlasenko/GoGraph/internal/query"
	"github.com/DmitriyVlasenko/GoGraph/internal/render"
)

type SnapshotInput struct {
	View    string `json:"view,omitempty"`
	Service string `json:"service,omitempty"`
	Route   string `json:"route,omitempty" jsonschema:"registration ID or method and path"`
	Focus   string `json:"focus,omitempty"`
	Viewer  string `json:"viewer,omitempty" jsonschema:"board ID if several are open"`
	Image   *bool  `json:"image,omitempty"`
}

// Only the active Architecture tab subscribes. Unlike the lens this
// rendezvous has no history or replay and never transports source text.
type snapshotHub struct {
	mu      sync.Mutex
	boards  map[string]*viewer
	pending map[string]*captureRequest
	base    string
	timeout time.Duration
}
type viewer struct {
	host string
	send chan *captureRequest
	done chan struct{}
}
type captureRequest struct {
	Epoch    string        `json:"epoch"`
	ID       string        `json:"id"`
	Viewer   string        `json:"viewer"`
	Revision int           `json:"revision"`
	Image    bool          `json:"image"`
	Board    *Architecture `json:"board,omitempty"`
	result   chan captureResult
}
type captureResult struct {
	Stale    bool              `json:"stale"`
	ID       string            `json:"id"`
	Viewer   string            `json:"viewer"`
	Revision int               `json:"revision"`
	Scope    map[string]string `json:"scope"`
	Visible  []int             `json:"visible"`
	Selected int               `json:"selected"`
	PNG      []byte            `json:"png"`
	Small    bool              `json:"small"`
}

func (s *Server) EnableSnapshots(addr string) {
	s.snapshots = &snapshotHub{boards: map[string]*viewer{}, pending: map[string]*captureRequest{}, base: "http://" + addr + "/", timeout: 4 * time.Second}
}

func (h *snapshotHub) listen(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Sec-Fetch-Site") != "same-origin" || r.Header.Get("Origin") != "" && r.Header.Get("Origin") != "http://"+r.Host {
		w.WriteHeader(403)
		return
	}
	id := rand.Text()
	v := &viewer{r.Host, make(chan *captureRequest), make(chan struct{})}
	h.mu.Lock()
	h.boards[id] = v
	h.mu.Unlock()
	defer func() { h.mu.Lock(); delete(h.boards, id); close(v.done); h.mu.Unlock() }()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	rc := http.NewResponseController(w)
	tick := time.NewTicker(15 * time.Second)
	defer tick.Stop()
	io.WriteString(w, ": connected\n\n")
	for rc.Flush() == nil {
		select {
		case <-r.Context().Done():
			return
		case <-tick.C:
			io.WriteString(w, ": ping\n\n")
		case req := <-v.send:
			data, _ := json.Marshal(req)
			if _, err := fmt.Fprintf(w, "data: %s\n\n", data); err != nil {
				return
			}
		}
	}
}

const maxPNG = 1 << 20

func validPNG(data []byte) bool {
	if len(data) == 0 || len(data) > maxPNG {
		return false
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width > 1600 || cfg.Height > 1000 {
		return false
	}
	r := bytes.NewReader(data)
	_, err = png.Decode(r)
	return err == nil && r.Len() == 0
}

func (h *snapshotHub) receive(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Origin") != "http://"+r.Host || r.Header.Get("Content-Type") != "application/json" {
		w.WriteHeader(403)
		return
	}
	var result captureResult
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1500000))
	dec.DisallowUnknownFields()
	if dec.Decode(&result) != nil || dec.Decode(new(any)) != io.EOF || len(result.Visible) > 192 {
		w.WriteHeader(400)
		return
	}
	h.mu.Lock()
	req := h.pending[result.ID]
	v := h.boards[result.Viewer]
	if req == nil || req.Viewer != result.Viewer || v == nil || v.host != r.Host || req.Revision != result.Revision {
		h.mu.Unlock()
		w.WriteHeader(409)
		return
	}
	delete(h.pending, result.ID)
	h.mu.Unlock()
	if len(result.PNG) > 0 && (!req.Image || !validPNG(result.PNG)) {
		result.PNG = nil
		w.WriteHeader(400)
	} else {
		w.WriteHeader(204)
	}
	req.result <- result
}

func (h *snapshotHub) capture(ctx context.Context, req *captureRequest) (captureResult, string) {
	var empty captureResult
	h.mu.Lock()
	if req.Viewer == "" {
		var ids []string
		for id := range h.boards {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		if len(ids) > 1 {
			h.mu.Unlock()
			return empty, "Choose viewer: " + strings.Join(ids[:min(len(ids), 12)], ", ")
		}
		if len(ids) == 1 {
			req.Viewer = ids[0]
		}
	}
	v := h.boards[req.Viewer]
	if v == nil {
		h.mu.Unlock()
		return empty, "No connected board. Open Architecture in this MCP viewer."
	}
	h.pending[req.ID] = req
	h.mu.Unlock()
	defer func() { h.mu.Lock(); delete(h.pending, req.ID); h.mu.Unlock() }()
	ctx, cancel := context.WithTimeout(ctx, h.timeout)
	defer cancel()
	select {
	case <-ctx.Done():
		return empty, "Board timed out."
	case <-v.done:
		return empty, "Board disconnected."
	case v.send <- req:
	}
	select {
	case <-ctx.Done():
		return empty, "Board timed out."
	case <-v.done:
		return empty, "Board disconnected."
	case result := <-req.result:
		return result, ""
	}
}

// named projects a view chosen by name, for a snapshot or a diagram. A
// non-empty message replaces the board: an invalid input, an unknown name,
// or the registration IDs to choose from for an ambiguous route. possible
// adds the links the board hides by default: dynamic dispatch and
// unresolved interface calls.
func (s *Server) named(e *query.Engine, note string, in SnapshotInput, possible bool) (Architecture, string) {
	if in.View != "services" && in.View != "overview" && in.View != "detailed" && in.View != "flow" || in.Route != "" && in.View != "flow" {
		return Architecture{}, "Invalid view or route."
	}
	q := url.Values{"mode": {in.View}}
	if in.Service != "" {
		q.Set("service", in.Service)
	}
	if in.Route != "" {
		q.Set("route", in.Route)
	}
	if in.Focus != "" {
		if in.View == "detailed" {
			q.Set("expand", in.Focus)
		} else {
			q.Set("focus", in.Focus)
		}
	}
	if possible {
		q.Set("possible", "1")
	}
	a, status, msg := s.project(e, note, q)
	if status == 409 {
		key := render.NewWriter(800)
		key.Line("Choose route by registration ID:")
		q.Set("mode", "overview")
		q.Set("list", "routes")
		q.Set("q", in.Route)
		choices, _, _ := s.project(e, note, q)
		for _, r := range choices.Items {
			key.Line("%s", r.ID)
		}
		key.Omit(choices.Total - len(choices.Items))
		key.MoreHint("select service or use the route picker")
		return Architecture{}, key.String()
	}
	if status != 200 {
		return Architecture{}, msg
	}
	return a, ""
}

// Snapshot rebuilds the evidence from the same revision. The browser can
// choose visible indices but cannot supply labels, evidence or a link.
func (s *Server) Snapshot(ctx context.Context, in SnapshotInput) (string, []byte) {
	current := in.View == "" || in.View == "current"
	if current && (in.Service != "" || in.Route != "" || in.Focus != "") {
		return "Choose a specific view to set service, route or focus.", nil
	}
	e, note, err := s.use.Engine(ctx, false)
	if err != nil {
		return "Index unavailable.", nil
	}
	rev, _ := s.use.Revision(e)
	req := &captureRequest{Epoch: s.epoch, ID: rand.Text(), Viewer: in.Viewer, Revision: rev, Image: in.Image == nil || *in.Image, result: make(chan captureResult, 1)}
	q := url.Values{}
	var a Architecture
	if !current {
		var msg string
		if a, msg = s.named(e, note, in, false); msg != "" {
			return msg, nil
		}
		req.Board = &a
	}
	var res captureResult
	reason, base := "Viewer unavailable.", ""
	if h := s.snapshots; h != nil {
		base = h.base
		res, reason = h.capture(ctx, req)
	}
	if reason != "" && (current || strings.HasPrefix(reason, "Choose")) {
		return reason + " " + base + "#architecture", nil
	}
	if res.Stale {
		return "Stale revision. Refresh Architecture.", nil
	}
	if current {
		for _, k := range []string{"mode", "service", "expand", "route", "focus", "possible", "startup", "more", "category"} {
			if val := res.Scope[k]; val != "" {
				q.Set(k, val)
			}
		}
		if q.Get("mode") == "" {
			return "Missing board scope.", nil
		}
		var status int
		a, status, _ = s.project(e, note, q)
		if status != 200 {
			return "Stale scope. Refresh Architecture.", nil
		}
	}
	if revNow, _ := s.use.Revision(e); rev == 0 || revNow != rev || a.Revision != rev {
		return "Stale revision. Refresh Architecture.", nil
	}
	if reason != "" {
		for i := range len(a.Nodes) + len(a.Links) {
			res.Visible = append(res.Visible, i)
		}
	} else if req.Image && len(res.PNG) == 0 {
		reason = "Image unavailable or too large. Narrow the focus."
	}
	if res.Small {
		reason += " Small labels. Narrow the focus."
	}
	// Only canonical server IDs enter the returned URL. Omit unrelated
	// query parameters even when a viewer was opened from a custom hash.
	q = url.Values{"mode": {a.Mode}}
	if current && a.Mode == "services" && res.Scope["category"] != "" {
		q.Set("category", res.Scope["category"])
	}
	if a.Service != "" {
		q.Set("service", a.Service)
	}
	if a.Route != "" {
		q.Set("route", a.Route)
	}
	if a.Expand != "" {
		q.Set("expand", a.Expand)
	}
	for _, k := range []string{"focus", "more", "possible", "startup"} {
		val := res.Scope[k]
		if !current && k == "focus" && a.Mode != "detailed" {
			val = in.Focus
		}
		if val == "1" && k != "focus" || slices.ContainsFunc(a.Nodes, func(n *Block) bool { return n.ID == val }) {
			q.Set(k, val)
		}
	}
	key := render.NewWriter(800)
	key.MoreHint("narrow the focus")
	if reason != "" {
		key.Line("%s", reason)
	}
	key.Line("%s %s %s rev %d · %d hidden branches, %d possible hidden, %d folded, %d filtered, %d cards/%d links omitted", a.Module, a.Mode, a.Service, rev, a.Hidden, a.Possible, a.Collapsed, a.Filtered, a.Omitted, a.MoreLinks)
	if a.Dependencies > 0 {
		key.Line("External groups %d. Shared technology does not establish a shared instance.", a.Dependencies)
	}
	if a.Startup > 0 && q.Get("startup") != "1" {
		key.Line("%d startup symbols hidden", a.Startup)
	}
	if a.Route != "" {
		key.Line("%s", a.Route)
	}
	if a.Note != "" || a.Gap != "" {
		key.Line("%s %s", a.Note, a.Gap)
	}
	if base != "" {
		key.Line("%s#architecture?%s", base, q.Encode())
	}
	if len(res.Visible) == 0 {
		key.Line("No visible items. Fit the board.")
	}
	names := map[string]string{}
	for _, n := range a.Nodes {
		names[n.ID] = n.Name
	}
	seen := map[int]bool{}
	for i, j := range res.Visible {
		if seen[j] || j < 0 || j >= len(a.Nodes)+len(a.Links) {
			return "Invalid visible items. Refresh Architecture.", nil
		}
		seen[j] = true
		var label, mark string
		var ev []Evidence
		if j < len(a.Nodes) {
			n := a.Nodes[j]
			label = n.Name + " · " + n.Kind + " " + n.Detail
			if n.Kind == "service" && n.Routes == 1 {
				for _, r := range a.Routes {
					if r.Service == n.ID {
						label += " " + r.Name
						break
					}
				}
			}
			mark = n.Mark
			ev = n.Evidence
		} else {
			l := a.Links[j-len(a.Nodes)]
			label = names[l.Source] + " → " + names[l.Target] + " · " + l.Label
			mark = l.Mark
			ev = l.Evidence
		}
		if mark != "" {
			if mark == "inferred" {
				label += " [possible HTTP match]"
			} else {
				label += " [possible " + mark + "]"
			}
		} else {
			label += " [source]"
		}
		if res.Selected == j+1 {
			label += " [selected]"
		}
		for _, x := range ev[:min(2, len(ev))] {
			label += fmt.Sprintf(" %s:%d", x.File, x.Line)
			if x.Mark != "" && x.Mark != mark {
				label += " [" + x.Mark + "]"
			}
		}
		key.Line("%d %s", i+1, label)
	}
	return key.String(), res.PNG
}
