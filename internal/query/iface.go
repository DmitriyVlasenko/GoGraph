package query

import (
	"strings"

	"gograph/internal/graph"
)

// Until dynamic call edges exist (M1.5), a call through an interface reaches
// only the interface method: shapes.Total calls shapes.Shape.Area, never
// shapes.Circle.Area. These helpers bridge the gap from the graph alone, so
// that trace and impact do not present implementations as dead code. Every
// step they add is marked [iface] in the output: it is a possible dispatch,
// not a proven one.

// InterfaceMethods returns the interface methods that method m implements:
// for every interface I that m's receiver type implements, I's method with
// m's name, if it has a node.
func (e *Engine) InterfaceMethods(m graph.NodeID) []graph.NodeID {
	n := e.Node(m)
	if n == nil || n.Kind != graph.KindMethod {
		return nil
	}
	typ := e.Parent(m)
	if typ == 0 || e.Node(typ).Kind == graph.KindInterface {
		return nil
	}
	var out []graph.NodeID
	for ed := range e.G.Out(typ, graph.EdgeImplements) {
		if im, ok := e.G.Lookup(e.Node(ed.To).QName + "." + n.Name); ok {
			out = append(out, im)
		}
	}
	e.sortByName(out)
	return out
}

// Implementations returns the methods that implement interface method im:
// for every type implementing im's interface, its method with im's name.
// Methods promoted from embedded types are not found (no node in the type).
func (e *Engine) Implementations(im graph.NodeID) []graph.NodeID {
	n := e.Node(im)
	if n == nil || n.Kind != graph.KindMethod {
		return nil
	}
	iface := e.interfaceOf(im)
	if iface == 0 {
		return nil
	}
	var out []graph.NodeID
	for ed := range e.G.In(iface, graph.EdgeImplements) {
		for c := range e.G.Out(ed.From, graph.EdgeContains) {
			if m := e.Node(c.To); m.Kind == graph.KindMethod && m.Name == n.Name {
				out = append(out, c.To)
			}
		}
	}
	e.sortByName(out)
	return out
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
