package query

import (
	"slices"

	"gograph/internal/graph"
)

// TraceOpts configures a call trace.
type TraceOpts struct {
	Out   bool // callees instead of callers
	Depth int  // 1..5, default 2
	Tests bool // include test code
	Limit int  // maximum nodes in the tree, default 40
}

// Step is one node of a call tree.
type Step struct {
	ID    graph.NodeID
	Lines []int32        // call sites: in the caller's file
	Flags graph.EdgeFlag // union of the call edges' flags
	Iface bool           // reached through an interface method ([iface]): a possible dispatch
	Seen  bool           // already shown elsewhere in the tree; not expanded again
	Kids  []*Step
	Ext   []graph.NodeID // external callees, collapsed (out traces)
}

// Trace is a call tree rooted at the requested symbol.
type Trace struct {
	Root        *Step
	Out         bool
	Depth       int
	HiddenTests int // test callers left out (Tests=false)
	Omitted     int // nodes cut by Limit
}

// Trace builds the call tree of id breadth-first, so that a limit cuts the
// deepest levels first.
//
// Callers (in): direct callers, plus callers of every interface method id
// implements, marked Iface. Callees (out): direct callees; a callee that is
// an interface method is expanded to its implementations, marked Iface.
func (e *Engine) Trace(id graph.NodeID, o TraceOpts) Trace {
	depth := min(max(o.Depth, 1), 5)
	if o.Depth == 0 {
		depth = 2
	}
	limit := o.Limit
	if limit <= 0 {
		limit = 40
	}
	t := Trace{Root: &Step{ID: id}, Out: o.Out, Depth: depth}
	seen := map[graph.NodeID]bool{id: true}
	shown := 1
	level := []*Step{t.Root}
	for d := 0; d < depth && len(level) > 0; d++ {
		var next []*Step
		for _, s := range level {
			for _, k := range e.expand(s.ID, o.Out, o.Tests, &t.HiddenTests, &s.Ext) {
				if shown >= limit {
					t.Omitted++
					continue
				}
				shown++
				if seen[k.ID] {
					k.Seen = true
				} else {
					seen[k.ID] = true
					next = append(next, k)
				}
				s.Kids = append(s.Kids, k)
			}
		}
		level = next
	}
	return t
}

// expand returns the children of id in a trace, sorted by name.
func (e *Engine) expand(id graph.NodeID, out, tests bool, hidden *int, ext *[]graph.NodeID) []*Step {
	steps := map[graph.NodeID]*Step{}
	add := func(other graph.NodeID, line int32, flags graph.EdgeFlag, iface bool) {
		n := e.Node(other)
		if n.Test && !tests {
			*hidden++
			return
		}
		if out && n.External {
			if !slices.Contains(*ext, other) {
				*ext = append(*ext, other)
			}
			return
		}
		s := steps[other]
		if s == nil {
			s = &Step{ID: other, Iface: iface}
			steps[other] = s
		}
		s.Iface = s.Iface && iface
		s.Flags |= flags &^ graph.FlagTest
		if line > 0 && !slices.Contains(s.Lines, line) {
			s.Lines = append(s.Lines, line)
		}
	}
	if out {
		if e.IsInterfaceMethod(id) {
			for _, impl := range e.Implementations(id) {
				add(impl, 0, 0, true)
			}
		}
		for ed := range e.G.Out(id, graph.EdgeCalls) {
			add(ed.To, ed.Line, ed.Flags, false)
		}
	} else {
		for ed := range e.G.In(id, graph.EdgeCalls) {
			add(ed.From, ed.Line, ed.Flags, false)
		}
		for _, im := range e.InterfaceMethods(id) {
			for ed := range e.G.In(im, graph.EdgeCalls) {
				add(ed.From, ed.Line, ed.Flags, true)
			}
		}
	}
	e.sortByName(*ext)
	ids := make([]graph.NodeID, 0, len(steps))
	for k := range steps {
		ids = append(ids, k)
	}
	e.sortByName(ids)
	kids := make([]*Step, len(ids))
	for i, k := range ids {
		slices.Sort(steps[k].Lines)
		kids[i] = steps[k]
	}
	return kids
}
