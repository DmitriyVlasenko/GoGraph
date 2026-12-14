package query

import (
	"slices"

	"github.com/DmitriyVlasenko/GoGraph/internal/graph"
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
	Ref   bool           // a func used as a value ([ref]): registered or passed, called elsewhere
	Self  bool           // a direct recursive call: the step is its parent; not expanded
	Seen  bool           // already shown elsewhere in the tree; not expanded again
	Kids  []*Step
	Ext   []graph.NodeID // external callees, collapsed (out traces)

	// Out traces: an interface method called at sites VTA resolved. Its
	// kids are the caller's [dyn] targets at those lines, not every
	// implementation, so the step is expanded in its caller's context.
	Resolved []int32      // lines of the resolved call sites
	bridge   bool         // also called at an unresolved site: add implementations ([iface])
	caller   graph.NodeID // the step's parent
}

// Trace is a call tree rooted at the requested symbol.
type Trace struct {
	Root        *Step
	Out         bool
	Depth       int
	HiddenTests int // distinct test functions left out (Tests=false)
	Omitted     int // nodes cut by Limit
}

// Trace builds the call tree of id breadth-first, so that a limit cuts the
// deepest levels first.
//
// Callers (in): direct callers, including resolved dynamic ones ([dyn]), plus
// callers of every interface method id implements at sites VTA left
// unresolved, marked Iface, plus declarations that use id as a func value
// (an HTTP handler registered on a mux, a callback), marked Ref.
// Kids list proven static calls first, then the rest, each part by name.
// Callees (out): direct callees, plus funcs id passes as values (Ref). A
// called interface method is a step. At a site VTA resolved, its kids are
// that site's [dyn] targets (Resolved); elsewhere, every implementation,
// marked Iface. Other [dyn] calls (func values) are direct steps. Grouping
// keeps one busy interface call from crowding out the static callees under
// the limit. Direct recursion is a proven call and is shown (Self); a
// function reaching itself only through an interface or a func value is
// noise and is not.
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
	hidden := map[graph.NodeID]bool{}
	shown := 1
	level := []*Step{t.Root}
	for d := 0; d < depth && len(level) > 0; d++ {
		var next []*Step
		for _, s := range level {
			var kids []*Step
			if s.Resolved != nil {
				kids = e.dispatch(s, o.Tests, hidden)
			} else {
				kids = e.expand(s.ID, o.Out, o.Tests, hidden, &s.Ext)
			}
			for _, k := range kids {
				if shown >= limit {
					t.Omitted++
					continue
				}
				shown++
				switch {
				case k.Resolved != nil:
					next = append(next, k) // its kids depend on the caller: never a repeat
				case seen[k.ID]:
					k.Seen = true
				default:
					seen[k.ID] = true
					next = append(next, k)
				}
				s.Kids = append(s.Kids, k)
			}
		}
		level = next
	}
	t.HiddenTests = len(hidden)
	return t
}

// How a trace step is reached.
const (
	viaCall = iota
	viaIface
	viaRef
)

// expand returns the children of id in a trace, sorted by name.
func (e *Engine) expand(id graph.NodeID, out, tests bool, hidden map[graph.NodeID]bool, ext *[]graph.NodeID) []*Step {
	steps := map[graph.NodeID]*Step{}
	static := map[graph.NodeID]bool{} // reached by a static call: not [dyn], whatever else reaches it
	add := func(other graph.NodeID, line int32, flags graph.EdgeFlag, via int) {
		if other == id && via != viaCall {
			return // e.g. a wrapper dispatching to itself through the interface it implements
		}
		n := e.Node(other)
		if n.Test && !tests {
			hidden[other] = true
			return
		}
		if out && n.External {
			if via == viaCall && !slices.Contains(*ext, other) {
				*ext = append(*ext, other)
			}
			return
		}
		s := steps[other]
		if s == nil {
			s = &Step{ID: other, Iface: via == viaIface, Ref: via == viaRef, Self: other == id}
			steps[other] = s
		}
		// The strongest way of reaching it wins: a direct call beats both.
		s.Iface = s.Iface && via == viaIface
		s.Ref = s.Ref && via == viaRef
		s.Flags |= flags &^ graph.FlagTest
		if via == viaCall && flags&graph.FlagDynamic == 0 {
			static[other] = true
		}
		if line > 0 && !slices.Contains(s.Lines, line) {
			s.Lines = append(s.Lines, line)
		}
	}
	isFunc := func(n graph.NodeID) bool {
		k := e.Node(n).Kind
		return k == graph.KindFunc || k == graph.KindMethod
	}
	if out {
		if e.IsInterfaceMethod(id) {
			for _, impl := range e.Implementations(id) {
				add(impl, 0, 0, viaIface)
			}
		}
		resolved := map[siteKey]bool{} // sites whose [dyn] edges go under their interface method
		for ed := range e.G.Out(id, graph.EdgeCalls) {
			if e.Resolved(ed) {
				resolved[siteKey{0, ed.Line, e.Node(ed.To).Name}] = true
			}
		}
		for ed := range e.G.Out(id, graph.EdgeCalls) {
			if ed.Has(graph.FlagDynamic) && resolved[siteKey{0, ed.Line, e.Node(ed.To).Name}] {
				continue
			}
			add(ed.To, ed.Line, ed.Flags, viaCall)
			if s := steps[ed.To]; s != nil && !ed.Has(graph.FlagDynamic) && e.IsInterfaceMethod(ed.To) {
				s.caller = id
				if e.Resolved(ed) {
					s.Resolved = append(s.Resolved, ed.Line)
				} else {
					s.bridge = true
				}
			}
		}
		for ed := range e.G.Out(id, graph.EdgeReferences) {
			if isFunc(ed.To) {
				add(ed.To, ed.Line, ed.Flags, viaRef)
			}
		}
	} else {
		for ed := range e.G.In(id, graph.EdgeCalls) {
			add(ed.From, ed.Line, ed.Flags, viaCall)
		}
		for _, im := range e.InterfaceMethods(id) {
			for ed := range e.G.In(im, graph.EdgeCalls) {
				if !e.Resolved(ed) {
					add(ed.From, ed.Line, ed.Flags, viaIface)
				}
			}
		}
		if isFunc(id) {
			for ed := range e.G.In(id, graph.EdgeReferences) {
				add(ed.From, ed.Line, ed.Flags, viaRef)
			}
		}
	}
	e.sortByName(*ext)
	ids := make([]graph.NodeID, 0, len(steps))
	for k := range steps {
		ids = append(ids, k)
	}
	// Proven calls first, then steps reached only through [dyn], [iface] or
	// [ref], so that one func value with many targets cannot push the static
	// callees out of the budget.
	slices.SortFunc(ids, func(a, b graph.NodeID) int {
		if static[a] != static[b] {
			return boolCmp(static[b], static[a])
		}
		return e.compare(a, b)
	})
	kids := make([]*Step, len(ids))
	for i, k := range ids {
		slices.Sort(steps[k].Lines)
		if static[k] {
			steps[k].Flags &^= graph.FlagDynamic
		}
		kids[i] = steps[k]
	}
	return kids
}

// Dispatch returns the kids of a step with Resolved sites, tests included,
// for callers that show a trace one level deep (the viewer's card).
func (e *Engine) Dispatch(s *Step) []*Step {
	return e.dispatch(s, true, map[graph.NodeID]bool{})
}

// dispatch returns the kids of an interface-method step s in an out trace:
// the [dyn] targets of s's resolved call sites in its caller, plus every
// implementation ([iface]) if the caller also calls it at an unresolved site.
func (e *Engine) dispatch(s *Step, tests bool, hidden map[graph.NodeID]bool) []*Step {
	name := e.Node(s.ID).Name
	steps := map[graph.NodeID]*Step{}
	add := func(id graph.NodeID, flags graph.EdgeFlag, iface bool) {
		n := e.Node(id)
		switch {
		case id == s.caller:
			return // a wrapper dispatching to itself
		case n.Test && !tests:
			hidden[id] = true
			return
		case n.External:
			if !slices.Contains(s.Ext, id) {
				s.Ext = append(s.Ext, id)
			}
			return
		}
		k := steps[id]
		if k == nil {
			k = &Step{ID: id, Iface: iface}
			steps[id] = k
		}
		k.Iface = k.Iface && iface
		k.Flags |= flags &^ graph.FlagTest
	}
	for ed := range e.G.Out(s.caller, graph.EdgeCalls) {
		if ed.Has(graph.FlagDynamic) && slices.Contains(s.Resolved, ed.Line) && e.Node(ed.To).Name == name {
			add(ed.To, ed.Flags, false)
		}
	}
	if s.bridge {
		for _, impl := range e.Implementations(s.ID) {
			add(impl, 0, true)
		}
	}
	for _, k := range steps {
		if k.Iface {
			k.Flags &^= graph.FlagDynamic
		}
	}
	e.sortByName(s.Ext)
	ids := make([]graph.NodeID, 0, len(steps))
	for id := range steps {
		ids = append(ids, id)
	}
	e.sortByName(ids)
	kids := make([]*Step, len(ids))
	for i, id := range ids {
		kids[i] = steps[id]
	}
	return kids
}
