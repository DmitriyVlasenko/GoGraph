package query

import (
	"cmp"
	"slices"

	"gograph/internal/graph"
)

// Ref is one use of a symbol.
type Ref struct {
	From  graph.NodeID // the declaration containing the use
	File  string       // file of the use; "" when the owner is a package (blank declarations)
	Line  int32
	Call  bool
	Flags graph.EdgeFlag
	Text  string // the source line, trimmed
}

// Refs is one page of uses, sorted by file and line.
type Refs struct {
	Items []Ref
	Total int
	Files int
}

// Refs lists the calls and references to id.
func (e *Engine) Refs(id graph.NodeID, offset, limit int) Refs {
	var all []Ref
	files := map[string]bool{}
	for ed := range e.G.In(id) {
		if ed.Kind != graph.EdgeCalls && ed.Kind != graph.EdgeReferences {
			continue
		}
		from := e.Node(ed.From)
		r := Ref{From: ed.From, Line: ed.Line, Call: ed.Kind == graph.EdgeCalls, Flags: ed.Flags}
		if from.Kind != graph.KindPackage {
			r.File = from.File
		}
		files[r.File] = true
		all = append(all, r)
	}
	slices.SortFunc(all, func(a, b Ref) int {
		if c := cmp.Compare(a.File, b.File); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Line, b.Line); c != 0 {
			return c
		}
		return cmp.Compare(e.Name(a.From), e.Name(b.From))
	})
	res := Refs{Total: len(all), Files: len(files)}
	for _, r := range page(all, offset, limit, 30) {
		if r.File != "" {
			r.Text = e.Line(r.File, int(r.Line), 80)
		}
		res.Items = append(res.Items, r)
	}
	return res
}

// Implementations of an interface, or interfaces of a type.
type Impls struct {
	ID         graph.NodeID
	Interface  bool
	Links      []Link         // implementers (interface) or interfaces (type)
	Embeds     []graph.NodeID // types id embeds
	EmbeddedIn []graph.NodeID // types embedding id
}

// Implements answers the implements tool for a type or an interface.
func (e *Engine) Implements(id graph.NodeID) Impls {
	r := Impls{ID: id, Interface: e.Node(id).Kind == graph.KindInterface}
	if r.Interface {
		r.Links = e.links(e.G.In(id, graph.EdgeImplements), false)
	} else {
		r.Links = e.links(e.G.Out(id, graph.EdgeImplements), true)
	}
	for ed := range e.G.Out(id, graph.EdgeEmbeds) {
		r.Embeds = append(r.Embeds, ed.To)
	}
	for ed := range e.G.In(id, graph.EdgeEmbeds) {
		r.EmbeddedIn = append(r.EmbeddedIn, ed.From)
	}
	e.sortByName(r.Embeds)
	e.sortByName(r.EmbeddedIn)
	return r
}
