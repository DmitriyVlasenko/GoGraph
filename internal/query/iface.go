package query

import (
	"strings"

	"github.com/DmitriyVlasenko/GoGraph/internal/graph"
)

// A static call through an interface reaches only the interface method:
// shapes.Total calls shapes.Shape.Area, never shapes.Circle.Area. The indexer
// resolves such call sites with VTA or modeled gRPC registrations and adds
// [dyn] edges to the concrete methods. Where it found none (values from outside the
// module, or the code did not type-check), these helpers bridge the gap from
// the graph alone, so that trace and impact do not present implementations as
// dead code. Every step they add is marked [iface] in the output: a possible
// dispatch, not a resolved one.

// siteKey identifies a call site by its caller, its line and the name of the
// called method.
type siteKey struct {
	from graph.NodeID
	line int32
	name string
}

// Resolved reports whether ed, a static call of an interface method, is a
// resolved site: its caller has [dyn] calls on the same line to methods
// of the same name. Bridging through a resolved site would repeat those
// edges or name implementations the analysis did not find at the site.
func (e *Engine) Resolved(ed graph.Edge) bool {
	if ed.Kind != graph.EdgeCalls || ed.Has(graph.FlagDynamic) || !e.IsInterfaceMethod(ed.To) {
		return false
	}
	return e.resolved[siteKey{ed.From, ed.Line, e.Node(ed.To).Name}]
}

// InterfaceMethods returns the interface methods that method m implements:
// for every interface I that m's receiver type implements, I's method with
// m's name, if it has a node.
func (e *Engine) InterfaceMethods(m graph.NodeID) []graph.NodeID {
	return linkIDs(e.interfaceMethods(m))
}

// interfaceMethods is InterfaceMethods with the flags of the implements
// edges; FlagPointer is dropped, since it says nothing about a method.
func (e *Engine) interfaceMethods(m graph.NodeID) []Link {
	n := e.Node(m)
	if n == nil || n.Kind != graph.KindMethod {
		return nil
	}
	typ := e.Parent(m)
	if typ == 0 || e.Node(typ).Kind == graph.KindInterface {
		return nil
	}
	var out []Link
	for ed := range e.G.Out(typ, graph.EdgeImplements) {
		if im, ok := e.G.Lookup(e.Node(ed.To).QName + "." + n.Name); ok {
			out = append(out, Link{im, ed.Flags &^ graph.FlagPointer})
		}
	}
	sortLinks(e, out)
	return out
}

// Implementations returns the methods that implement interface method im:
// for every type implementing im's interface, its method with im's name.
// Methods promoted from embedded types are not found (no node in the type).
func (e *Engine) Implementations(im graph.NodeID) []graph.NodeID {
	return linkIDs(e.implementations(im))
}

// implementations is Implementations with the flags of the implements edges,
// without FlagPointer.
func (e *Engine) implementations(im graph.NodeID) []Link {
	n := e.Node(im)
	if n == nil || n.Kind != graph.KindMethod {
		return nil
	}
	iface := e.interfaceOf(im)
	if iface == 0 {
		return nil
	}
	var out []Link
	for ed := range e.G.In(iface, graph.EdgeImplements) {
		for c := range e.G.Out(ed.From, graph.EdgeContains) {
			if m := e.Node(c.To); m.Kind == graph.KindMethod && m.Name == n.Name {
				out = append(out, Link{c.To, ed.Flags &^ graph.FlagPointer})
			}
		}
	}
	sortLinks(e, out)
	return out
}

func linkIDs(ls []Link) []graph.NodeID {
	var ids []graph.NodeID
	for _, l := range ls {
		ids = append(ids, l.ID)
	}
	return ids
}

// IsInterfaceMethod reports whether id is a method declared in an interface.
func (e *Engine) IsInterfaceMethod(id graph.NodeID) bool { return e.interfaceOf(id) != 0 }

// interfaceOf returns the interface declaring method id, or 0. External
// stubs have no contains edges, so their interface is found by name
// ("fmt.Stringer.String" → "fmt.Stringer").
func (e *Engine) interfaceOf(id graph.NodeID) graph.NodeID {
	n := e.Node(id)
	if n == nil || n.Kind != graph.KindMethod {
		return 0
	}
	p := e.Parent(id)
	if p == 0 && n.External && strings.HasSuffix(n.QName, "."+n.Name) {
		p, _ = e.G.Lookup(strings.TrimSuffix(n.QName, "."+n.Name))
	}
	if p != 0 && e.Node(p).Kind == graph.KindInterface {
		return p
	}
	return 0
}
