package index

import (
	"go/types"

	"github.com/DmitriyVlasenko/GoGraph/internal/graph"
)

// implements adds an implements edge from every module named non-interface
// type T to every candidate interface I that T or *T satisfies. Candidates
// are module interfaces, external interfaces the module references, and the
// predeclared error. Empty interfaces, constraint-only interfaces and
// generic (uninstantiated) types and interfaces are skipped.
//
// A package and its test variant are separate type-checking universes: the
// test variant's Shape is a different object from the Shape that cmd/demo
// sees, and types.Implements compares named types by identity. So each pair
// is checked with I as seen from T's universe (see inView).
func (b *builder) implements() {
	type candidate struct {
		id    graph.NodeID
		named *types.Named
		ptr   *types.Pointer
	}
	var cands []candidate
	byMethod := map[string][]int{} // method name → candidates whose *T method set has it
	for _, td := range b.concrete {
		named, ok := td.obj.Type().(*types.Named)
		if !ok || named.TypeParams().Len() > 0 || types.IsInterface(named) {
			continue
		}
		ptr := types.NewPointer(named)
		ms := types.NewMethodSet(ptr) // includes value methods and promoted ones
		if ms.Len() == 0 {
			continue
		}
		for i := range ms.Len() {
			name := ms.At(i).Obj().Name()
			byMethod[name] = append(byMethod[name], len(cands))
		}
		cands = append(cands, candidate{td.id, named, ptr})
	}

	ifaces := append(b.ifaces[:len(b.ifaces):len(b.ifaces)], typeDecl{b.errorNode(), universeError})
	for _, it := range ifaces {
		if named, ok := it.obj.Type().(*types.Named); ok && named.TypeParams().Len() > 0 {
			continue
		}
		iface, ok := it.obj.Type().Underlying().(*types.Interface)
		if !ok || !iface.IsMethodSet() || iface.NumMethods() == 0 {
			continue
		}
		// Only types that have the interface's rarest method can satisfy it.
		rarest := iface.Method(0).Name()
		for i := range iface.NumMethods() {
			if m := iface.Method(i).Name(); len(byMethod[m]) < len(byMethod[rarest]) {
				rarest = m
			}
		}
		for _, ci := range byMethod[rarest] {
			c := cands[ci]
			I := b.inView(c.named.Obj().Pkg(), it.obj)
			switch {
			case types.Implements(c.named, I):
				b.addEdge(c.id, it.id, graph.EdgeImplements, 0, 0)
			case types.Implements(c.ptr, I):
				b.addEdge(c.id, it.id, graph.EdgeImplements, graph.FlagPointer, 0)
			}
		}
	}
}

// inView returns interface tn as type-checked in the universe of pkg: the
// same-named declaration in pkg itself or in a package pkg transitively
// imports. If pkg cannot see tn's package, tn's own interface is returned.
func (b *builder) inView(pkg *types.Package, tn *types.TypeName) *types.Interface {
	own := tn.Type().Underlying().(*types.Interface)
	if tn.Pkg() == nil || pkg == nil {
		return own
	}
	seen, ok := b.views[pkg]
	if !ok {
		seen = map[string]*types.Package{}
		stack := []*types.Package{pkg}
		for len(stack) > 0 {
			p := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if _, dup := seen[p.Path()]; dup {
				continue
			}
			seen[p.Path()] = p
			stack = append(stack, p.Imports()...)
		}
		b.views[pkg] = seen
	}
	if p, ok := seen[tn.Pkg().Path()]; ok {
		if obj, ok := p.Scope().Lookup(tn.Name()).(*types.TypeName); ok {
			if it, ok := obj.Type().Underlying().(*types.Interface); ok {
				return it
			}
		}
	}
	return own
}
