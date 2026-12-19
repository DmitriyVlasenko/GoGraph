package query

import (
	"cmp"
	"slices"

	"github.com/DmitriyVlasenko/GoGraph/internal/graph"
)

// Card is everything the symbol tool shows about one declaration.
type Card struct {
	ID            graph.NodeID
	Fields        []graph.NodeID
	Methods       []graph.NodeID
	Embeds        []graph.NodeID
	Implements    []Link // interfaces the type satisfies
	ImplementedBy []Link // types satisfying the interface
	InterfaceOf   []Link // interface methods a method implements
	Callers       int    // distinct static callers
	DynCallers    int    // distinct other callers through [dyn] edges only
	IfaceCallers  int    // distinct other callers of the interface methods it implements, at sites VTA left unresolved
	Callees       int    // distinct static callees
	DynCallees    int    // distinct other callees through [dyn] edges only
	Refs          int    // non-call uses
	RefPkgs       int    // packages the uses come from
	Source        []string
	SourceFrom    int32
	SourceCut     int // source lines omitted by the cap
}

// Link is an edge target with its flags, e.g. an implements edge with [ptr].
type Link struct {
	ID    graph.NodeID
	Flags graph.EdgeFlag
}

// maxSourceLines caps the source a card includes.
const maxSourceLines = 80

// Symbol builds the card of id; with source, it includes the declaration's
// lines from disk.
func (e *Engine) Symbol(id graph.NodeID, source bool) Card {
	c := Card{ID: id}
	n := e.Node(id)
	for _, ch := range e.children(id) {
		switch e.Node(ch).Kind {
		case graph.KindField:
			c.Fields = append(c.Fields, ch)
		case graph.KindMethod:
			c.Methods = append(c.Methods, ch)
		}
	}
	// Fields read best in declaration order; methods stay sorted by name.
	slices.SortStableFunc(c.Fields, func(a, b graph.NodeID) int {
		return cmp.Compare(e.Node(a).Line, e.Node(b).Line)
	})
	for ed := range e.G.Out(id, graph.EdgeEmbeds) {
		c.Embeds = append(c.Embeds, ed.To)
	}
	e.sortByName(c.Embeds)
	c.Implements = e.links(e.G.Out(id, graph.EdgeImplements), true)
	c.ImplementedBy = e.links(e.G.In(id, graph.EdgeImplements), false)
	c.InterfaceOf = e.interfaceMethods(id)

	callers := map[graph.NodeID]bool{}
	for ed := range e.G.In(id, graph.EdgeCalls) {
		if !ed.Has(graph.FlagDynamic) {
			callers[ed.From] = true
		}
	}
	c.Callers = len(callers)
	for ed := range e.G.In(id, graph.EdgeCalls) {
		if ed.Has(graph.FlagDynamic) && !callers[ed.From] {
			callers[ed.From] = true
			c.DynCallers++
		}
	}
	for _, im := range c.InterfaceOf {
		for ed := range e.G.In(im.ID, graph.EdgeCalls) {
			if !callers[ed.From] && !e.Resolved(ed) {
				callers[ed.From] = true
				c.IfaceCallers++
			}
		}
	}
	callees := map[graph.NodeID]bool{}
	for ed := range e.G.Out(id, graph.EdgeCalls) {
		if !ed.Has(graph.FlagDynamic) {
			callees[ed.To] = true
		}
	}
	c.Callees = len(callees)
	for ed := range e.G.Out(id, graph.EdgeCalls) {
		if ed.Has(graph.FlagDynamic) && !callees[ed.To] {
			callees[ed.To] = true
			c.DynCallees++
		}
	}
	pkgs := map[string]bool{}
	for ed := range e.G.In(id, graph.EdgeReferences) {
		c.Refs++
		pkgs[e.Node(ed.From).Pkg] = true
	}
	c.RefPkgs = len(pkgs)

	if source && n.File != "" && n.Line > 0 {
		end := n.EndLine
		if int(end-n.Line) >= maxSourceLines {
			c.SourceCut = int(end-n.Line) + 1 - maxSourceLines
			end = n.Line + maxSourceLines - 1
		}
		c.Source = e.Lines(n.File, int(n.Line), int(end))
		c.SourceFrom = n.Line
	}
	return c
}

func (e *Engine) links(seq func(func(graph.Edge) bool), out bool) []Link {
	var ls []Link
	for ed := range seq {
		id := ed.From
		if out {
			id = ed.To
		}
		ls = append(ls, Link{id, ed.Flags})
	}
	sortLinks(e, ls)
	return ls
}

func sortLinks(e *Engine, ls []Link) {
	ids := make([]graph.NodeID, len(ls))
	flags := map[graph.NodeID]graph.EdgeFlag{}
	for i, l := range ls {
		ids[i] = l.ID
		flags[l.ID] |= l.Flags
	}
	e.sortByName(ids)
	for i, id := range ids {
		ls[i] = Link{id, flags[id]}
	}
}
