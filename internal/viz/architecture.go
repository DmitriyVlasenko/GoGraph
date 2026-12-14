package viz

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/DmitriyVlasenko/GoGraph/internal/graph"
	"github.com/DmitriyVlasenko/GoGraph/internal/query"
)

// Architecture is derived from the complete graph, not a capped 3D view.
// IDs never depend on the snapshot's node numbering.
type Architecture struct {
	Dependencies int           `json:"dependencies,omitempty"`
	Capture      string        `json:"capture,omitempty"`
	Mode         string        `json:"mode,omitempty"`
	Revision     int           `json:"revision,omitempty"`
	Programs     int           `json:"programs,omitempty"`
	Route        string        `json:"route,omitempty"`
	Routes       []Choice      `json:"routes,omitempty"`
	RouteCount   int           `json:"routeCount,omitempty"`
	Items        []Choice      `json:"items,omitempty"`
	Total        int           `json:"total,omitempty"`
	Collapsed    int           `json:"collapsed,omitempty"`
	Filtered     int           `json:"filtered,omitempty"`
	Hidden       int           `json:"hidden,omitempty"`
	Possible     int           `json:"possible,omitempty"`
	Startup      int           `json:"startup,omitempty"`
	Gap          string        `json:"gap,omitempty"`
	Module       string        `json:"module"`
	Service      string        `json:"service,omitempty"`
	Expand       string        `json:"expand,omitempty"`
	Nodes        []*Block      `json:"nodes"`
	Links        []*Connection `json:"links"`
	Omitted      int           `json:"omitted"`
	MoreLinks    int           `json:"moreLinks"`
	Note         string        `json:"note,omitempty"`
}

type Evidence struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	File   string `json:"file"`
	Line   int32  `json:"line,omitempty"`
	Detail string `json:"detail,omitempty"`
	Mark   string `json:"mark,omitempty"`
}

type Block struct {
	Mark     string `json:"mark,omitempty"`
	Routes   int    `json:"routes,omitempty"`
	Branches int    `json:"branches,omitempty"`
	Targets  int    `json:"targets,omitempty"`
	Package  string `json:"package,omitempty"`
	priority int
	actions  []string
	ID       string     `json:"id"`
	Name     string     `json:"name"`
	Kind     string     `json:"kind"`
	Detail   string     `json:"detail"`
	Evidence []Evidence `json:"evidence"`
	More     int        `json:"more,omitempty"`
	Packages []string   `json:"packages,omitempty"`
}

type Connection struct {
	Source   string     `json:"source"`
	Target   string     `json:"target"`
	Label    string     `json:"label"`
	Mark     string     `json:"mark,omitempty"`
	Evidence []Evidence `json:"evidence"`
	More     int        `json:"more,omitempty"`
}

const maxLinkEvidence = 12

type board struct {
	Architecture
	e       *query.Engine
	blocks  map[string]*Block
	links   map[[4]string]*Connection
	limit   int
	choices []Choice
}

func (s *Server) handleArchitecture(w http.ResponseWriter, r *http.Request) {
	e, note, err := s.use.Engine(r.Context(), false)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Index unavailable. Check indexing diagnostics."})
		return
	}
	a, status, msg := s.project(e, note, r.URL.Query())
	if status != 200 {
		writeJSON(w, status, map[string]string{"error": msg})
		return
	}
	writeJSON(w, 200, a)
}

func (s *Server) project(e *query.Engine, note string, q url.Values) (Architecture, int, string) {
	b := board{
		Architecture: Architecture{Module: e.G.Module, Service: q.Get("service"), Expand: q.Get("expand"), Nodes: []*Block{}, Links: []*Connection{}},
		e:            e, blocks: map[string]*Block{}, links: map[[4]string]*Connection{}, limit: min(64, s.limit),
	}
	// Loader diagnostics may contain source literals. Keep this response source-free.
	if note != "" {
		b.Note = "Index refreshed"
		if strings.Contains(note, "error") || strings.Contains(note, "stale") {
			b.Note = "Index may be incomplete. Check indexing diagnostics."
		}
	}
	roots := e.Programs()
	b.Mode = q.Get("mode")
	if s.snapshots != nil && b.Mode != "" {
		b.Capture = s.epoch
	}
	if b.Mode != "" {
		var incomplete bool
		b.Revision, incomplete = s.use.Revision(e)
		if incomplete {
			b.Note = "Index may be incomplete. Check indexing diagnostics."
		}
		if b.Mode != "detailed" {
			if b.Mode != "overview" && b.Mode != "flow" && b.Mode != "services" || b.Expand != "" {
				return Architecture{}, 400, "invalid architecture mode or expansion"
			}
			return b.simplify(roots, q)
		}
	}
	switch {
	case b.Service == "" && b.Expand != "":
		return Architecture{}, 400, "expand requires a service"
	case b.Service == "" && len(roots) == 0:
		b.library()
	case b.Service == "":
		b.system(roots)
	default:
		i := slices.IndexFunc(roots, func(p query.Program) bool { return e.Node(p.Main).QName == b.Service })
		if i < 0 || !b.service(roots[i]) {
			return Architecture{}, 404, "unknown service or component"
		}
	}
	return b.Architecture, 200, ""
}

func (b *board) evidence(id graph.NodeID, line int32, detail string) Evidence {
	n := b.e.Node(id)
	if line == 0 {
		line = n.Line
	}
	ev := Evidence{ID: n.QName, Name: b.e.Name(id), File: n.File, Line: line, Detail: detail}
	if n.Kind == graph.KindPackage {
		for ed := range b.e.G.Out(id, graph.EdgeContains) {
			if f := b.e.Node(ed.To); f.Kind == graph.KindFile && !f.Test {
				ev.File, ev.Line = f.File, f.Line
				break
			}
		}
	}
	return ev
}

func (b *board) block(id, name, kind, detail string) *Block {
	if v, ok := b.blocks[id]; ok {
		return v
	}
	if len(b.Nodes) >= b.limit {
		b.blocks[id] = nil
		b.Omitted++
		return nil
	}
	v := &Block{ID: id, Name: name, Kind: kind, Detail: detail}
	b.blocks[id] = v
	b.Nodes = append(b.Nodes, v)
	return v
}

func (v *Block) add(ev Evidence) {
	if v == nil {
		return
	}
	if len(v.Evidence) < 24 {
		v.Evidence = append(v.Evidence, ev)
	} else {
		v.More++
	}
}

// Separate parallel relations with different confidence. A static call
// must never turn a possible target into a confirmed dependency.
func (b *board) connect(from, to, label, mark string, ev ...Evidence) {
	if from == to {
		return
	}
	k := [4]string{from, to, label, mark}
	l, ok := b.links[k]
	if !ok {
		if b.blocks[from] == nil || b.blocks[to] == nil || len(b.Links) >= 2*b.limit {
			b.links[k] = nil
			b.MoreLinks++
			return
		}
		l = &Connection{Source: from, Target: to, Label: label, Mark: mark}
		b.links[k] = l
		b.Links = append(b.Links, l)
	}
	if l == nil {
		return
	}
	for _, v := range ev {
		if len(l.Evidence) < maxLinkEvidence {
			l.Evidence = append(l.Evidence, v)
		} else {
			l.More++
		}
	}
}

func (b *board) library() {
	var packages []graph.NodeID
	for i := range b.e.G.Nodes[1:] {
		n := &b.e.G.Nodes[i+1]
		if n.Kind == graph.KindPackage && !n.External && !n.Test {
			packages = append(packages, n.ID)
		}
	}
	for _, pkg := range packages {
		n := b.e.Node(pkg)
		b.block(n.QName, b.e.Name(pkg), "package", "Library package").add(b.evidence(pkg, 0, "package"))
	}
	for _, pkg := range packages {
		b.imports(pkg, b.e.Node(pkg).QName)
	}
}

func (b *board) imports(pkg graph.NodeID, from string) {
	for ed := range b.e.G.Out(pkg, graph.EdgeImports) {
		to := b.e.Node(ed.To)
		if _, ok := b.blocks[to.QName]; ok && !ed.Has(graph.FlagTest) {
			ev := b.evidence(pkg, 0, "imports "+b.e.Name(ed.To))
			if site, ok := b.e.G.ImportSites[[2]graph.NodeID{pkg, ed.To}]; ok {
				ev.File, ev.Line = b.e.Node(site.File).File, site.Line
			}
			b.connect(from, to.QName, "imports", "", ev)
		}
	}
}

type registration struct {
	command string
	site    graph.Site
}

func (b *board) system(roots []query.Program) {
	routes := map[string][]registration{}
	uses := map[graph.NodeID]int{}
	var shared []graph.NodeID
	for _, p := range roots {
		root := b.e.Node(p.Main)
		id := root.QName
		pkg, _ := b.e.G.Lookup(root.Pkg)
		v := b.block(id, b.e.PkgName(root.Pkg), "command", "Executable")
		if v != nil {
			v.Packages = p.Packages[:min(128, len(p.Packages))]
			v.add(b.evidence(p.Main, 0, "entry point"))
		}
		for ed := range b.e.G.Out(pkg, graph.EdgeImports) {
			if !ed.Has(graph.FlagTest) && !b.e.Node(ed.To).External {
				uses[ed.To]++
				if uses[ed.To] == 2 {
					shared = append(shared, ed.To)
				}
			}
		}
		for _, s := range p.Sites {
			if s.Kind == "route" && s.Path != "" && s.Method != "" {
				routes[s.Method+" "+s.Path] = append(routes[s.Method+" "+s.Path], registration{id, s})
			}
			if v != nil && (s.Kind == "route" || s.Kind == "listen") {
				v.Kind = "service"
				v.Detail = "HTTP service candidate"
				v.add(b.evidence(s.Owner, s.Line, siteLabel(s)))
			}
		}
	}
	for _, p := range roots {
		id := b.e.Node(p.Main).QName
		for _, s := range p.Sites {
			if s.Kind == "listen" || (b.Mode == "overview" || b.Mode == "services") && s.Kind == "route" {
				continue
			}
			mark := dispatchMark(p.Possible[s.Owner])
			if s.Kind == "http" {
				label := siteLabel(s)
				candidates := routes[label]
				if len(candidates) == 1 && candidates[0].command != id {
					dst := candidates[0]
					b.listSite(id, dst.command, label, b.evidence(s.Owner, s.Line, "possible HTTP destination · "+dst.command))
					b.connect(id, dst.command, label, "inferred", b.evidence(s.Owner, s.Line, "HTTP client call"),
						b.evidence(dst.site.Owner, dst.site.Line, "unique method and path match"))
					continue
				}
				v := b.integration(id, id, s, mark)
				if v != nil && len(candidates) > 0 {
					v.Detail = "Unresolved destination"
					for _, match := range candidates {
						v.add(b.evidence(match.site.Owner, match.site.Line, "candidate: "+match.command))
					}
				}
				continue
			}
			b.integration(id, id, s, mark)
		}
	}
	if b.Mode == "overview" || b.Mode == "services" {
		return
	}
	for _, pkg := range shared {
		b.block(b.e.Node(pkg).QName, b.e.Name(pkg), "shared", "Shared package").add(b.evidence(pkg, 0, "package"))
	}
	for _, p := range roots {
		root := b.e.Node(p.Main)
		pkg, _ := b.e.G.Lookup(root.Pkg)
		b.imports(pkg, root.QName)
	}
}

func siteLabel(s graph.Site) string {
	switch s.Kind {
	case "sql":
		if s.Driver != "" {
			return s.Driver
		}
		return "SQL"
	case "listen":
		return "HTTP listener"
	}
	if s.Path == "" {
		if s.PathSuffix != "" {
			return strings.TrimSpace(s.Method + " …" + s.PathSuffix)
		}
		return strings.TrimSpace(s.Method + " (computed)")
	}
	return strings.TrimSpace(s.Method + " " + s.Path)
}

func dispatchMark(flags graph.EdgeFlag) string {
	if flags&graph.FlagDynamic != 0 {
		return "dyn"
	}
	if flags&graph.FlagHeuristic != 0 {
		return "iface"
	}
	return ""
}

func (b *board) integration(command, component string, s graph.Site, mark string) *Block {
	if s.Kind == "client" || s.Kind == "sql" && (b.Mode == "services" || b.Mode != "" && s.Product != "") {
		return b.client(command, component, s, mark)
	}
	label := siteLabel(s)
	id := fmt.Sprintf("%s:%s:%s:%s", s.Kind, command, component, label)
	src := b.evidence(s.Owner, s.Line, label)
	switch s.Kind {
	case "route":
		if s.Path == "" {
			id += fmt.Sprintf(":%s:%d", src.ID, s.Line)
		}
		v := b.block(id, label, "route", "HTTP route")
		v.add(src)
		if handler := b.e.Node(s.Handler); v != nil && handler != nil && !handler.External && !handler.Test {
			v.add(b.evidence(s.Handler, 0, "registered handler"))
			v.Detail = handler.Name
		}
		b.connect(id, component, "route", mark, src)
		return v
	case "sql":
		v := b.block(id, label, "sql", "SQL dependency")
		v.add(src)
		b.connect(component, id, "SQL", mark, src)
		return v
	case "http":
		b.listSite(command, id, "HTTP", src)
		v := b.block(id, label, "http", "Unknown destination")
		v.add(src)
		b.connect(component, id, "HTTP", mark, src)
		return v
	}
	return nil
}

func (b *board) service(p query.Program) bool {
	root := b.e.Node(p.Main)
	ids := map[graph.NodeID]string{}
	expanded := b.Expand == ""
	initializers := map[graph.NodeID]bool{}
	for _, site := range p.Sites {
		if site.Kind == "client" {
			initializers[site.Owner] = true
		}
	}
	for _, id := range p.Symbols {
		n := b.e.Node(id)
		if n.Kind == graph.KindVar && !initializers[id] {
			// Skip passive variables. Client literals are handled above.
			called := false
			for range b.e.G.Out(id, graph.EdgeCalls) {
				called = true
				break
			}
			if !called {
				continue
			}
		}
		group := n.Pkg
		if group == b.Expand {
			expanded = true
			group = n.QName
			kind := n.Kind.String()
			if b.e.IsInterfaceMethod(id) {
				kind = "interface"
			}
			b.block(group, n.Name, kind, b.e.Name(id)).add(b.evidence(id, 0, kind))
		} else {
			detail := "Package"
			if n.Pkg == root.Pkg {
				detail = "Entry package"
			}
			v := b.block(group, b.e.PkgName(group), "package", detail)
			v.add(b.evidence(id, 0, n.Kind.String()))
			if v != nil {
				v.Packages = []string{v.Name}
			}
		}
		ids[id] = group
	}
	if !expanded {
		return false
	}
	for _, s := range p.Sites {
		group := ids[s.Owner]
		if s.Kind == "route" && ids[s.Handler] != "" {
			group = ids[s.Handler]
		}
		if group != "" {
			mark := ""
			if s.Kind == "client" || s.Kind == "sql" && b.Mode != "" {
				mark = dispatchMark(p.Possible[s.Owner])
			}
			b.integration(root.QName, group, s, mark)
		}
	}
	bridges := map[graph.NodeID][]graph.NodeID{}
	for _, id := range p.Symbols {
		if ids[id] == "" {
			continue
		}
		b.e.ProgramEdges(id, bridges, func(ed graph.Edge) {
			from, to := ids[id], ids[ed.To]
			if from == to || to == "" {
				return
			}
			label, mark := "calls", dispatchMark(ed.Flags)
			switch {
			case ed.Kind == graph.EdgeRegisters:
				label = "registers"
			case ed.Kind == graph.EdgeReferences:
				label = "ref"
			case mark == "" && ed.Has(graph.FlagGo):
				label = "go"
			}
			b.connect(from, to, label, mark, b.evidence(id, ed.Line, "→ "+b.e.Name(ed.To)))
		})
	}
	return true
}
