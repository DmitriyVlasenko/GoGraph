package mcpserver

import (
	"encoding/json"

	"github.com/DmitriyVlasenko/GoGraph/internal/graph"
	"github.com/DmitriyVlasenko/GoGraph/internal/live"
	"github.com/DmitriyVlasenko/GoGraph/internal/query"
	"github.com/DmitriyVlasenko/GoGraph/internal/render"
)

// maxLensNodes caps the nodes one lens event carries: an impact or a long
// search would otherwise send hundreds of nodes the viewer cannot show
// anyway.
const maxLensNodes = 200

// touch collects what a tool call is about, for the agent lens: the nodes
// the agent asked about (focus) and the nodes its answer lists (hits).
// Collecting is a few appends; converting to an event happens only while a
// viewer is attached.
type touch struct {
	focus, hits []graph.NodeID
	miss        bool // a name or path did not resolve
}

func (t *touch) Focus(ids ...graph.NodeID) { t.focus = append(t.focus, ids...) }
func (t *touch) Hit(ids ...graph.NodeID)   { t.hits = append(t.hits, ids...) }
func (t *touch) Miss()                     { t.miss = true }

// steps adds every node of a call tree below its root.
func (t *touch) steps(s *query.Step) {
	for _, k := range s.Kids {
		t.Hit(k.ID)
		t.steps(k)
	}
}

// publish sends one tool call to the lens. e may be nil when the call
// failed before an engine was available. Node IDs are turned into identity
// QNames here, with the engine that answered: a later reindex renumbers
// nodes.
func (s *Server) publish(e *query.Engine, tool string, in any, t *touch, out string) {
	l := s.idx.Lens()
	if !l.On() {
		return
	}
	ev := live.Event{Tool: tool, OK: e != nil && !t.miss, Tokens: render.EstimateTokens(out)}
	if b, err := json.Marshal(in); err == nil && string(b) != "{}" && string(b) != "null" {
		ev.Args = b
	}
	if e != nil {
		seen := map[graph.NodeID]bool{}
		add := func(ids []graph.NodeID, focus bool) {
			for _, id := range ids {
				if id == 0 || seen[id] {
					continue
				}
				seen[id] = true
				if len(ev.Nodes) >= maxLensNodes {
					ev.More++
					continue
				}
				n := e.Node(id)
				pkg := e.PkgName(n.Pkg)
				if n.Kind == graph.KindPackage {
					pkg = e.Name(id)
				}
				ev.Nodes = append(ev.Nodes, live.LensNode{ID: n.QName, Name: e.Name(id), Pkg: pkg, Focus: focus, Ext: n.External})
			}
		}
		add(t.focus, true)
		add(t.hits, false)
	}
	l.Publish(ev)
}
