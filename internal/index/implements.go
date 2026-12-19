package index

import (
	"go/types"

	"github.com/DmitriyVlasenko/GoGraph/internal/graph"
)

// implements adds an implements edge from every module named non-interface
// type T to every candidate interface I that T or *T satisfies. Candidates
// are module interfaces, external interfaces the module references, and the
// predeclared error. Empty and constraint-only interfaces are skipped.
//
// A generic interface is implemented if one of its instantiations is. A
// generic type that implements I only for some type arguments gets
// FlagSomeArgs (see generics.go).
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
		if !ok || types.IsInterface(named) {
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
			view := b.inView(c.named.Obj().Pkg(), it.obj)
			if in, ok := view.(*types.Named); ok && (c.named.TypeParams().Len() > 0 || in.TypeParams().Len() > 0) {
				m, pointer := implementsGeneric(c.named, in)
				if m == matchNone {
					continue
				}
				var flags graph.EdgeFlag
				if pointer {
					flags |= graph.FlagPointer
				}
				if m == matchSome {
					flags |= graph.FlagSomeArgs
				}
				b.addEdge(c.id, it.id, graph.EdgeImplements, flags, 0)
				continue
			}
			I := view.Underlying().(*types.Interface)
			switch {
			case types.Implements(c.named, I):
				b.addEdge(c.id, it.id, graph.EdgeImplements, 0, 0)
			case types.Implements(c.ptr, I):
				b.addEdge(c.id, it.id, graph.EdgeImplements, graph.FlagPointer, 0)
			}
		}
	}
}

// inView returns the type of interface tn as type-checked in the universe of pkg: the
// same-named declaration in pkg itself or in a package pkg transitively
// imports. If pkg cannot see tn's package, tn's own type is returned.
func (b *builder) inView(pkg *types.Package, tn *types.TypeName) types.Type {
	own := types.Unalias(tn.Type())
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
			if types.IsInterface(obj.Type()) {
				return types.Unalias(obj.Type())
			}
		}
	}
	return own
}
