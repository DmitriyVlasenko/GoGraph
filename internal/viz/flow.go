package viz

import (
	"net/url"
	"strings"

	"github.com/DmitriyVlasenko/GoGraph/internal/graph"
	"github.com/DmitriyVlasenko/GoGraph/internal/query"
)

// Flow is a bounded breadth-first slice. The registration is not a call
// hop. A focused symbol must be reachable from this particular handler.
func (b *board) flow(p query.Program, s graph.Site, q url.Values) bool {
	e := b.e
	handler := s.Handler
	calls := e.RequestCalls(p, handler)
	route := b.block(b.Route, siteLabel(s), "route", "HTTP registration")
	route.add(b.evidence(s.Owner, s.Line, siteLabel(s)))
	if _, ok := calls.Mark[handler]; !ok {
		b.Gap = "No unique handler declaration. Inline or wrapped handlers cannot be traced."
		route.Detail = "Handler unknown"
		return q.Get("focus") == ""
	}
	root := handler
	if focus := q.Get("focus"); focus != "" {
		root, _ = e.G.Lookup(focus)
		if _, ok := calls.Mark[root]; !ok {
			return false
		}
		if root != handler {
			b.Nodes = b.Nodes[:0]
			delete(b.blocks, b.Route)
		}
	}
	add := func(id graph.NodeID) *Block {
		n := e.Node(id)
		kind, name := n.Kind.String(), n.Name
		if n.Kind == graph.KindMethod && e.Parent(id) != 0 {
			if e.IsInterfaceMethod(id) {
				kind = "interface"
			}
			if !strings.HasPrefix(n.QName, n.Pkg+".(") || kind == "interface" {
				name = e.Node(e.Parent(id)).Name + "." + name
			}
		}
		v := b.block(n.QName, name, kind, e.PkgName(n.Pkg))
		v.Package = n.Pkg
		v.Mark = dispatchMark(calls.Mark[id])
		v.add(b.evidence(id, 0, kind))
		return v
	}
	first := add(root)
	if root == handler {
		b.connect(b.Route, first.ID, "route", dispatchMark(p.Possible[s.Owner]), route.Evidence...)
	}
	type step struct {
		id    graph.NodeID
		depth int
	}
	queue := []step{{root, 0}}
	parent := map[graph.NodeID]graph.NodeID{root: 0}
	maxSteps, hops := 10, 4
	if q.Get("more") != "" || q.Get("possible") != "" {
		maxSteps, hops = 32, 8
	}
	for i := 0; i < len(queue); i++ {
		cur := queue[i]
		v := b.blocks[e.Node(cur.id).QName]
		more := q.Get("more") == "1" || q.Get("more") == v.ID
		targets := q.Get("possible") == "1" || q.Get("possible") == v.ID
		for _, site := range p.Sites {
			if site.Owner != cur.id || site.Kind != "http" && site.Kind != "sql" && site.Kind != "client" {
				continue
			}
			if len(b.Nodes) >= maxSteps || cur.depth >= hops {
				v.Branches++
				b.Hidden++
				continue
			}
			dst := b.integration(b.Service, v.ID, site, v.Mark)
			dst.Mark = v.Mark
		}
		for _, ed := range calls.Out[cur.id] {
			n := e.Node(ed.To)
			mark := dispatchMark(ed.Flags)
			if mark != "" && !targets {
				v.Targets++
				b.Possible++
				continue
			}
			if mark == "" {
				mark = v.Mark
			}
			// Keep response formatting available without displacing domain calls.
			helper := n.Pkg == e.Node(handler).Pkg && (n.Name == "writeError" || n.Name == "writeJSON" || n.Name == "writeResponse")
			if !more && helper || cur.depth >= hops || len(b.Nodes) >= maxSteps || len(b.Links) >= 48 {
				v.Branches++
				b.Hidden++
				continue
			}
			to := n.QName
			label := callLabel(ed)
			if _, seen := parent[ed.To]; !seen {
				add(ed.To)
				parent[ed.To] = cur.id
				queue = append(queue, step{ed.To, cur.depth + 1})
			} else {
				for id := cur.id; id != 0; id = parent[id] {
					if ed.To != id {
						continue
					}
					to = "return:" + n.QName
					if b.blocks[to] == nil {
						b.block(to, "↩ "+n.Name, "return", "Recursive call").add(b.evidence(ed.To, 0, "recursion"))
					}
					break
				}
			}
			b.connect(v.ID, to, label, mark, b.evidence(cur.id, ed.Line, "→ "+e.Name(ed.To)))
		}
	}
	return true
}
