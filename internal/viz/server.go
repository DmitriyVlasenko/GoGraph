package viz

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/DmitriyVlasenko/GoGraph/internal/graph"
	"github.com/DmitriyVlasenko/GoGraph/internal/live"
	"github.com/DmitriyVlasenko/GoGraph/internal/query"
	"github.com/DmitriyVlasenko/GoGraph/internal/render"
)

//go:embed web
var webFS embed.FS

// Server serves the 3D graph and architecture board for one module.
type Server struct {
	snapshots *snapshotHub
	use       *live.Consumer
	lens      *live.Lens
	epoch     string // tells this process's event IDs from a previous one's
	limit     int    // node cap per view
	ping      time.Duration
}

// New returns a viewer over a live index (started by the caller).
func New(idx *live.Index) *Server {
	return &Server{use: idx.Consumer(), lens: idx.Lens(), limit: maxNodes,
		epoch: strconv.FormatInt(time.Now().UnixMilli(), 36), ping: 20 * time.Second}
}

// Handler returns the viewer's HTTP handler. Requests whose Host header is
// not one of hosts are refused: the API serves source code, and a
// localhost-only listener alone does not stop DNS rebinding.
func (s *Server) Handler(hosts ...string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/graph", s.handleGraph)
	mux.HandleFunc("GET /api/architecture", s.handleArchitecture)
	mux.HandleFunc("GET /api/node", s.handleNode)
	mux.HandleFunc("GET /api/search", s.handleSearch)
	mux.HandleFunc("GET /api/events", s.handleEvents)
	if s.snapshots != nil {
		mux.HandleFunc("GET /api/board-session", s.snapshots.listen)
		mux.HandleFunc("POST /api/board-capture", s.snapshots.receive)
	}
	web, _ := fs.Sub(webFS, "web")
	mux.Handle("GET /", staticHandler(web))
	allowed := map[string]bool{}
	for _, h := range hosts {
		allowed[strings.ToLower(h)] = true
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !allowed[strings.ToLower(r.Host)] {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

// LoopbackHosts lists the Host values a browser sends for a listener bound
// to the loopback address addr ("127.0.0.1:7777").
func LoopbackHosts(addr string) []string {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil
	}
	return []string{"127.0.0.1:" + port, "localhost:" + port, "[::1]:" + port}
}

// Serve listens on addr, which must be a loopback address, until ctx ends.
func (s *Server) Serve(ctx context.Context, l net.Listener) error {
	srv := &http.Server{Handler: s.Handler(LoopbackHosts(l.Addr().String())...)}
	go func() {
		<-ctx.Done()
		srv.Close()
	}()
	if err := srv.Serve(l); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func (s *Server) engine(w http.ResponseWriter, r *http.Request) (*query.Engine, string, bool) {
	e, note, err := s.use.Engine(r.Context(), false)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
		return nil, "", false
	}
	return e, note, true
}

// GET /api/graph?view=packages
// GET /api/graph?view=symbols&pkg=<display or import path>[&refs=1]
func (s *Server) handleGraph(w http.ResponseWriter, r *http.Request) {
	e, note, ok := s.engine(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	var v View
	switch q.Get("view") {
	case "", "packages":
		v = packagesView(e, s.limit)
	case "symbols":
		id, found := e.FindPackage(q.Get("pkg"))
		if !found {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "no package " + strconv.Quote(q.Get("pkg"))})
			return
		}
		v = symbolsView(e, id, q.Get("refs") == "1", s.limit)
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "view must be packages or symbols"})
		return
	}
	v.Note = note
	writeJSON(w, http.StatusOK, v)
}

// Ref names a related node in a card.
type Ref struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
	Rel  string `json:"rel"` // caller, callee, implements, implemented-by, member, package
	Mark string `json:"mark,omitempty"`
}

// Card is the side panel for one node: the symbol tool's own text (what
// an agent would see) plus clickable related nodes.
type Card struct {
	Node    Node   `json:"node"`
	Text    string `json:"text"`
	Related []Ref  `json:"related"`
	Pkg     string `json:"pkg"` // display path of the package, for drilling down
	Note    string `json:"note,omitempty"`
}

// GET /api/node?id=<identity QName> or ?q=<any name the tools accept>
func (s *Server) handleNode(w http.ResponseWriter, r *http.Request) {
	e, note, ok := s.engine(w, r)
	if !ok {
		return
	}
	in := r.URL.Query().Get("id")
	if in == "" {
		in = r.URL.Query().Get("q")
	}
	res := e.Resolve(in)
	if !res.OK() {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": strings.TrimSpace(render.Unresolved(e, res))})
		return
	}
	id := res.ID
	n := e.Node(id)
	c := Card{
		Node: Node{ID: n.QName, Name: e.Name(id), Kind: n.Kind.String(), Group: e.PkgName(n.Pkg),
			File: n.File, Line: n.Line, Test: n.Test},
		Pkg:  e.PkgName(n.Pkg),
		Note: note,
	}
	if n.Kind == graph.KindPackage {
		c.Text = render.Package(e, e.Package(id))
		c.Pkg = e.Name(id)
	} else {
		c.Text = render.Symbol(e, e.Symbol(id, !n.External))
	}
	add := func(other graph.NodeID, rel, mark string) {
		if len(c.Related) >= 60 {
			return
		}
		o := e.Node(other)
		c.Related = append(c.Related, Ref{ID: o.QName, Name: e.Name(other), Kind: o.Kind.String(), Rel: rel, Mark: mark})
	}
	for _, out := range []bool{false, true} {
		rel := "caller"
		if out {
			rel = "callee"
		}
		t := e.Trace(id, query.TraceOpts{Out: out, Depth: 1, Tests: true, Limit: 25})
		for _, k := range t.Root.Kids {
			mark := ""
			switch {
			case k.Iface:
				mark = "iface"
			case k.Ref:
				mark = "ref"
			case k.Flags&graph.FlagDynamic != 0:
				mark = "dyn"
			}
			add(k.ID, rel, mark)
			if k.Resolved != nil { // what the interface call resolved to
				for _, d := range e.Dispatch(k) {
					m := "dyn"
					if d.Iface {
						m = "iface"
					}
					add(d.ID, rel, m)
				}
			}
		}
	}
	impl := e.Implements(id)
	for _, l := range impl.Links {
		rel := "implements"
		if impl.Interface {
			rel = "implemented-by"
		}
		mark := ""
		if l.Flags&graph.FlagSomeArgs != 0 {
			mark = "some type args"
		}
		add(l.ID, rel, mark)
	}
	for _, m := range e.Symbol(id, false).Methods {
		add(m, "member", "")
	}
	writeJSON(w, http.StatusOK, c)
}

// GET /api/search?q=<query>
func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	e, _, ok := s.engine(w, r)
	if !ok {
		return
	}
	q := r.URL.Query().Get("q")
	res, err := e.Search(query.SearchOpts{Query: q, Limit: 15})
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	out := []Ref{}
	for _, id := range res.Hits {
		n := e.Node(id)
		out = append(out, Ref{ID: n.QName, Name: e.Name(id), Kind: n.Kind.String(), Rel: e.PkgName(n.Pkg)})
	}
	if pkg, ok := e.FindPackage(q); ok {
		n := e.Node(pkg)
		out = append([]Ref{{ID: n.QName, Name: e.Name(pkg), Kind: n.Kind.String(), Rel: "package"}}, out...)
	}
	writeJSON(w, http.StatusOK, out)
}

// GET /api/events: the agent lens, as Server-Sent Events. Each event is one
// MCP tool call (live.Event). A new stream first replays the kept events
// (after Last-Event-ID when the browser reconnects), then follows live. 404
// when no MCP server runs in this process (plain serve): the page then hides
// the lens.
func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	if !s.lens.On() {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no agent in this process: the lens needs mcp --viz"})
		return
	}
	var after int64
	if epoch, seq, ok := strings.Cut(r.Header.Get("Last-Event-ID"), "."); ok && epoch == s.epoch {
		after, _ = strconv.ParseInt(seq, 10, 64)
	}
	past, ch, cancel := s.lens.Subscribe(after)
	defer cancel()

	rc := http.NewResponseController(w)
	h := w.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	send := func(ev live.Event) error {
		data, err := json.Marshal(ev)
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(w, "id: %s.%d\ndata: %s\n\n", s.epoch, ev.Seq, data); err != nil {
			return err
		}
		return rc.Flush()
	}
	if _, err := io.WriteString(w, "retry: 3000\n\n"); err != nil {
		return
	}
	for _, ev := range past {
		if send(ev) != nil {
			return
		}
	}
	if rc.Flush() != nil {
		return
	}
	ping := time.NewTicker(s.ping)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case ev := <-ch:
			if send(ev) != nil {
				return
			}
		case <-ping.C:
			// A comment keeps proxies and idle timeouts from closing the stream.
			if _, err := io.WriteString(w, ": ping\n\n"); err != nil || rc.Flush() != nil {
				return
			}
		}
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", " ")
	enc.Encode(v)
}

// staticHandler serves the embedded front end with explicit content types:
// on Windows the registry can map .js to text/plain, which browsers refuse
// to run as a module.
func staticHandler(web fs.FS) http.Handler {
	types := map[string]string{
		".html": "text/html; charset=utf-8",
		".js":   "text/javascript; charset=utf-8",
		".css":  "text/css; charset=utf-8",
		".svg":  "image/svg+xml",
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if name == "" {
			name = "index.html"
		}
		data, err := fs.ReadFile(web, name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		if t, ok := types[path.Ext(name)]; ok {
			w.Header().Set("Content-Type", t)
		}
		w.Header().Set("Cache-Control", "no-cache")
		w.Write(data)
	})
}
