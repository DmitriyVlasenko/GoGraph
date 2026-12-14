package viz

import (
	"cmp"
	"fmt"
	"math"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/DmitriyVlasenko/GoGraph/internal/graph"
	"github.com/DmitriyVlasenko/GoGraph/internal/query"
)

// Choice is a page entry from the uncapped projection. IDs can be used to
// reopen the same member even when its card was folded on the first screen.
type Choice struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Service  string `json:"service,omitempty"`
	Location string `json:"location,omitempty"`
	Group    string `json:"group,omitempty"`
}

func (b *board) simplify(roots []query.Program, q url.Values) (Architecture, int, string) {
	capNodes := min(12, b.limit)
	b.limit = math.MaxInt / 2 // project before applying display budgets
	b.Programs = len(roots)
	if b.Service != "" {
		i := slices.IndexFunc(roots, func(p query.Program) bool { return b.e.Node(p.Main).QName == b.Service })
		if i < 0 {
			return Architecture{}, 404, "unknown service or component"
		}
		roots = roots[i : i+1]
	}
	if b.Mode == "services" && q.Get("list") != "routes" {
		return b.serviceMap(roots, q, capNodes)
	}
	var routes []Choice
	var selected []registration
	for _, p := range roots {
		cmd := b.e.Node(p.Main).QName
		occurrences := map[string]int{}
		for _, s := range p.Sites {
			if s.Kind != "route" {
				continue
			}
			n := b.e.Node(s.Owner)
			loc := fmt.Sprintf("%s:%d", n.File, s.Line)
			name := siteLabel(s)
			// A newly discovered suffix refines the label, not the route ID.
			identity := s
			identity.PathSuffix = ""
			id := "route:" + cmd + ":" + n.QName + ":" + loc + ":" + siteLabel(identity)
			occurrences[id]++
			if occurrences[id] > 1 {
				id += fmt.Sprintf(":%d", occurrences[id])
			}
			r := Choice{ID: id, Name: name, Kind: "route", Service: cmd, Location: loc}
			routes = append(routes, r)
			if route := q.Get("route"); route == id || route == name || route == "" {
				selected = append(selected, registration{cmd, s})
				b.Route = id
			}
		}
	}
	b.RouteCount = len(routes)
	b.Routes = routes[:min(12, len(routes))]
	if q.Get("list") == "routes" {
		b.page(routes, q)
		b.Route = ""
		return b.Architecture, 200, ""
	}
	if b.Mode == "flow" {
		if len(selected) != 1 {
			b.Route = ""
			if len(selected) == 0 {
				return Architecture{}, 404, "unknown route"
			}
			b.Gap = "Choose a registration by command and source location."
			return b.Architecture, 409, b.Gap
		}
		r := selected[0]
		b.Service = r.command
		for _, p := range roots {
			if b.e.Node(p.Main).QName == b.Service {
				if !b.flow(p, r.site, q) {
					return Architecture{}, 404, "unknown focus"
				}
				break
			}
		}
		return b.Architecture, 200, ""
	}
	b.Route = ""
	switch len(roots) {
	case 0:
		b.library()
	case 1:
		b.Service = b.e.Node(roots[0].Main).QName
		b.components(roots[0], q)
	default:
		b.system(roots)
		for _, r := range routes {
			b.blocks[r.Service].Routes++
		}
		for _, v := range b.Nodes {
			if v.Kind == "command" || v.Kind == "service" {
				v.priority = 5 + v.Routes
				v.Detail = fmt.Sprintf("%d routes", v.Routes)
				if v.Routes == 1 {
					v.Detail = "1 route"
				}
			}
		}
	}
	b.compactSetup()
	if q.Get("list") == "members" {
		for _, n := range b.Nodes {
			if n.Kind == "component" {
				continue
			}
			b.choices = append(b.choices, Choice{ID: n.ID, Name: n.Name, Kind: n.Kind, Group: n.ID})
		}
		for _, l := range b.Links {
			a, d := b.blocks[l.Source], b.blocks[l.Target]
			b.choices = append(b.choices, Choice{ID: d.ID, Group: a.ID, Kind: "link", Name: a.Name + " → " + d.Name + " · " + l.Label + " " + l.Mark, Location: fmt.Sprintf("%s:%d", l.Evidence[0].File, l.Evidence[0].Line)})
		}
		b.page(b.choices, q)
	}
	focus := q.Get("focus")
	if len(b.Nodes) > capNodes && (focus == "" || strings.HasPrefix(focus, "group:")) {
		b.fold()
	}
	if !b.bound(focus, capNodes) {
		return Architecture{}, 404, "unknown focus"
	}
	return b.Architecture, 200, ""
}

func (b *board) page(all []Choice, q url.Values) {
	offset, _ := strconv.Atoi(q.Get("offset"))
	needle := strings.ToLower(q.Get("q"))
	for _, c := range all {
		if group := q.Get("group"); group != "" && c.Group != group {
			prefix, ok := strings.CutPrefix(group, "group:")
			if !ok || c.Group != prefix && !strings.HasPrefix(c.Group, prefix+"/") {
				continue
			}
		}
		if !strings.Contains(strings.ToLower(c.Name+" "+c.ID+" "+c.Service+" "+c.Location+" "+c.Group), needle) {
			continue
		}
		if b.Total >= offset && len(b.Items) < 24 {
			b.Items = append(b.Items, c)
		}
		b.Total++
	}
}

func callLabel(ed graph.Edge) string {
	switch {
	case ed.Kind == graph.EdgeRegisters:
		return "registers"
	case ed.Kind == graph.EdgeReferences:
		return "ref"
	case ed.Has(graph.FlagGo):
		return "go"
	case ed.Has(graph.FlagDefer):
		return "defer"
	}
	return "calls"
}

func (b *board) components(p query.Program, q url.Values) {
	e := b.e
	var handlers []graph.NodeID
	entries := map[string]int{}
	for _, s := range p.Sites {
		if s.Kind != "route" {
			continue
		}
		id := s.Handler
		if _, ok := p.Possible[id]; !ok {
			id = s.Owner
		} else {
			handlers = append(handlers, id)
		}
		entries[e.Node(id).Pkg]++
	}
	c := e.RequestCalls(p, handlers...)
	showStartup := q.Get("startup") == "1" || len(entries) == 0
	showPossible := q.Get("possible") == "1"
	pkgs := map[string]bool{}
	ids := map[graph.NodeID]string{}
	for _, id := range p.Symbols {
		pkgs[e.Node(id).Pkg] = true
	}
	// Fold descendants only into an actual, reachable parent package.
	for _, id := range p.Symbols {
		n := e.Node(id)
		pkg := n.Pkg
		for parent := path.Dir(pkg); strings.HasPrefix(parent, e.G.Module+"/"); parent = path.Dir(parent) {
			if pkgs[parent] && c.Reach[parent] > 0 && path.Base(parent) != "internal" && path.Base(parent) != "cmd" && entries[pkg] == 0 {
				pkg = parent
			}
		}
		ids[id] = pkg
	}
	labels := map[string]string{}
	concrete := map[string]bool{}
	for _, id := range p.Symbols {
		n := e.Node(id)
		pkg := ids[id]
		mark, active := c.Mark[id]
		if !active && len(entries) > 0 {
			b.Startup++
		}
		if q.Get("list") == "members" {
			b.choices = append(b.choices, Choice{ID: n.QName, Name: e.Name(id), Group: pkg, Kind: n.Kind.String(), Location: fmt.Sprintf("%s:%d", n.File, n.Line)})
		}
		if !active && !showStartup && entries[pkg] == 0 {
			continue
		}
		if active && mark != 0 && !showPossible && c.Reach[pkg] == 0 {
			continue
		}
		v := b.block(pkg, e.PkgName(pkg), "component", "Package")
		v.Package = pkg
		v.priority = c.Reach[pkg]
		if len(entries) == 0 && n.Pkg == e.Node(p.Main).Pkg {
			v.priority += 100
			v.Detail = "Entry package"
		}
		if active && c.Reach[pkg] == 0 && mark != 0 && !showStartup {
			v.Mark = dispatchMark(mark)
		}
		if entries[pkg] > 0 {
			v.Routes = entries[pkg]
			v.priority += 100
			v.Detail = fmt.Sprintf("HTTP · %d routes", v.Routes)
			if v.Routes == 1 {
				v.Detail = "HTTP · 1 route"
			}
		}
		if !slices.Contains(v.Packages, e.PkgName(n.Pkg)) && len(v.Packages) < 128 {
			v.Packages = append(v.Packages, e.PkgName(n.Pkg))
		}
		if !active && !showStartup {
			continue
		}
		relation := n.Kind.String()
		if mark != 0 {
			relation += " · possible " + dispatchMark(mark)
		}
		if !active && len(entries) > 0 {
			relation += " · startup"
		}
		v.add(b.evidence(id, 0, relation))
		if active && mark == 0 && n.Pkg == pkg && n.Exported && v.Routes == 0 {
			label := strings.TrimPrefix(n.QName, pkg+".")
			if e.IsInterfaceMethod(id) {
				label = e.Node(e.Parent(id)).Name
			} else if strings.HasPrefix(label, "(") {
				label = n.Name
			}
			if labels[pkg] == "" || (!e.IsInterfaceMethod(id) && (!concrete[pkg] || label < labels[pkg])) {
				concrete[pkg] = !e.IsInterfaceMethod(id)
				labels[pkg] = label
				v.Detail = label
			}
		}
	}
	for _, s := range p.Sites {
		if s.Kind == "route" {
			if v := b.blocks[ids[s.Owner]]; v != nil && len(v.Evidence) == 0 {
				v.add(b.evidence(s.Owner, s.Line, siteLabel(s)))
			}
			continue
		}
		if s.Kind == "listen" {
			continue
		}
		from := ids[s.Owner]
		if b.blocks[from] == nil {
			continue
		}
		mark, active := c.Mark[s.Owner]
		if !active && !showStartup {
			continue
		}
		if !active {
			mark = p.Possible[s.Owner]
		}
		b.integration(b.Service, from, s, dispatchMark(mark))
	}
	bridges := map[graph.NodeID][]graph.NodeID{}
	hidden := map[[4]string]bool{}
	for _, id := range p.Symbols {
		from := ids[id]
		mark, active := c.Mark[id]
		if !active && !showStartup {
			continue
		}
		if !active {
			mark = p.Possible[id]
		}
		e.ProgramEdges(id, bridges, func(ed graph.Edge) {
			to := ids[ed.To]
			startupEdge := ed.Kind == graph.EdgeReferences || ed.Kind == graph.EdgeRegisters
			if to == "" || from == to || startupEdge && !showStartup {
				return
			}
			flag := dispatchMark(ed.Flags)
			if flag == "" {
				flag = dispatchMark(mark)
			}
			if flag != "" && !showPossible && len(entries) > 0 {
				hidden[[4]string{from, to, callLabel(ed), flag}] = true
				return
			}
			if b.blocks[from] != nil && b.blocks[to] != nil {
				b.connect(from, to, callLabel(ed), flag, b.evidence(id, ed.Line, "→ "+e.Name(ed.To)))
			}
		})
	}
	b.Possible = len(hidden)
}

// Merge by a real import prefix. Keep a directory of the original members
// and remap only actual endpoints, preserving relation and confidence.
func (b *board) fold() {
	old, links := b.Nodes, b.Links
	groups := map[string]string{}
	counts := map[string]int{}
	for _, v := range old {
		id := v.ID
		if v.Kind == "command" || v.Kind == "service" {
			id = strings.TrimSuffix(id, ".main")
		}
		if !strings.HasPrefix(id, b.Module+"/") {
			continue
		}
		parts := strings.Split(strings.TrimPrefix(id, b.Module+"/"), "/")
		length := 1
		if len(parts) > 1 && (parts[0] == "cmd" || parts[0] == "internal" || parts[0] == "pkg") {
			length++
		}
		group := "group:" + b.Module + "/" + strings.Join(parts[:length], "/")
		groups[v.ID] = group
		counts[group]++
	}
	b.Nodes = []*Block{}
	b.Links = []*Connection{}
	b.blocks = map[string]*Block{}
	b.links = map[[4]string]*Connection{}
	for _, v := range old {
		g := groups[v.ID]
		if counts[g] < 2 {
			groups[v.ID] = v.ID
			b.blocks[v.ID] = v
			b.Nodes = append(b.Nodes, v)
			continue
		}
		a := b.block(g, strings.TrimPrefix(g, "group:"+b.Module+"/"), "group", fmt.Sprintf("%d members", counts[g]))
		a.priority = max(a.priority, v.priority)
		a.Routes += v.Routes
		a.add(v.Evidence[0])
		if len(a.Packages) < 128 {
			a.Packages = append(a.Packages, v.Name)
		}
	}
	b.Collapsed = len(old) - len(b.Nodes)
	for _, l := range links {
		from, to := groups[l.Source], groups[l.Target]
		if from == to {
			continue
		}
		b.connect(from, to, l.Label, l.Mark, l.Evidence...)
		b.links[[4]string{from, to, l.Label, l.Mark}].More += l.More
	}
}

func (b *board) bound(focus string, budget int) bool {
	near := map[string]bool{}
	if focus != "" && b.blocks[focus] == nil {
		return false
	}
	for _, l := range b.Links {
		if l.Source == focus {
			near[l.Target] = true
		}
		if l.Target == focus {
			near[l.Source] = true
		}
		if technology(b.blocks[l.Target]) || l.Label == "SQL" || l.Label == "HTTP" || l.Mark == "inferred" {
			b.blocks[l.Source].priority += 20
			b.blocks[l.Target].priority += 20
		}
		if l.Mark == "" {
			b.blocks[l.Target].priority++
		}
	}
	slices.SortStableFunc(b.Nodes, func(a, d *Block) int {
		if a.ID == d.ID {
			return 0
		}
		if a.ID == focus {
			return -1
		}
		if d.ID == focus {
			return 1
		}
		return cmp.Or(cmp.Compare(d.priority, a.priority), cmp.Compare(a.ID, d.ID))
	})
	keep := map[string]bool{}
	nodes := b.Nodes[:0]
	for _, v := range b.Nodes {
		if focus != "" && !near[v.ID] && v.ID != focus {
			b.Filtered++
			continue
		}
		if len(nodes) == budget {
			b.Omitted++
			continue
		}
		nodes = append(nodes, v)
		keep[v.ID] = true
	}
	b.Nodes = nodes
	links := b.Links[:0]
	for _, l := range b.Links {
		if focus != "" && l.Source != focus && l.Target != focus {
			continue
		}
		if !keep[l.Source] || !keep[l.Target] || len(links) == 16 {
			b.MoreLinks++
			continue
		}
		links = append(links, l)
	}
	b.Links = links
	return true
}
