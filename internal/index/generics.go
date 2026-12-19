package index

import (
	"go/token"
	"go/types"
	"slices"
)

// match says for which type arguments a type implements an interface.
type match uint8

const (
	matchNone match = iota
	matchSome       // some instantiations of the type do
	matchAll        // the type does, whatever its type arguments
)

// implementsGeneric reports whether named or *named implements the interface
// declared by it, when at least one of the two is generic. A generic
// interface counts as implemented if one of its instantiations is.
//
// Unifying the method signatures only proposes type arguments. The proposed
// instantiations are then decided by types.Implements, so a match is always
// proven by the type checker.
func implementsGeneric(named, it *types.Named) (m match, pointer bool) {
	if ok, ptr := implementsFor(named, it, false); ok {
		return matchAll, ptr
	}
	if named.TypeParams().Len() > 0 {
		if ok, ptr := implementsFor(named, it, true); ok {
			return matchSome, ptr
		}
	}
	return matchNone, false
}

// implementsFor looks for type arguments of it and, if solveType is set, of
// named. Otherwise named's own type parameters stand for arbitrary arguments.
func implementsFor(named, it *types.Named, solveType bool) (ok, pointer bool) {
	recv, err := instantiate(named, paramsOf(named))
	if err != nil {
		return false, false
	}
	iface := it.Underlying().(*types.Interface)

	u := unifier{bound: map[*types.TypeParam]types.Type{}}
	if solveType {
		u.add(named)
	}
	u.add(it)
	ms := types.NewMethodSet(types.NewPointer(recv))
	for i := range iface.NumMethods() {
		want := iface.Method(i)
		have := ms.Lookup(want.Pkg(), want.Name())
		if have == nil || !u.unify(have.Type(), want.Type()) {
			return false, false
		}
	}
	u.solve()

	T, err := instantiate(named, u.args(named))
	if err != nil {
		return false, false
	}
	I, err := instantiate(it, u.args(it))
	if err != nil {
		return false, false
	}
	target := I.Underlying().(*types.Interface)
	switch {
	case types.Implements(T, target):
		return true, false
	case types.Implements(types.NewPointer(T), target):
		return true, true
	}
	return false, false
}

// paramsOf returns n's own type parameters as type arguments.
func paramsOf(n *types.Named) []types.Type {
	args := make([]types.Type, n.TypeParams().Len())
	for i := range args {
		args[i] = n.TypeParams().At(i)
	}
	return args
}

// instantiate returns n with args, or n itself if it is not generic. It
// fails if an argument does not satisfy its constraint.
func instantiate(n *types.Named, args []types.Type) (types.Type, error) {
	if len(args) == 0 {
		return n, nil
	}
	return types.Instantiate(nil, n, args, true)
}

// unifier finds types for a set of type parameters that make pairs of types
// identical. All other type parameters are constants.
type unifier struct {
	params []*types.TypeParam              // the parameters to solve
	bound  map[*types.TypeParam]types.Type // never maps a parameter to itself
}

func (u *unifier) add(n *types.Named) {
	for i := range n.TypeParams().Len() {
		u.params = append(u.params, n.TypeParams().At(i))
	}
}

// walk follows bindings until it reaches a free parameter or another type.
func (u *unifier) walk(t types.Type) types.Type {
	for {
		t = types.Unalias(t)
		p, ok := t.(*types.TypeParam)
		if !ok {
			return t
		}
		b, ok := u.bound[p]
		if !ok {
			return t
		}
		t = b
	}
}

func (u *unifier) free(t types.Type) (*types.TypeParam, bool) {
	p, ok := t.(*types.TypeParam)
	return p, ok && slices.Contains(u.params, p)
}

func (u *unifier) unify(x, y types.Type) bool {
	x, y = u.walk(x), u.walk(y)
	if x == y {
		return true
	}
	if p, ok := u.free(x); ok {
		return u.bind(p, y)
	}
	if p, ok := u.free(y); ok {
		return u.bind(p, x)
	}
	switch x := x.(type) {
	case *types.Pointer:
		y, ok := y.(*types.Pointer)
		return ok && u.unify(x.Elem(), y.Elem())
	case *types.Slice:
		y, ok := y.(*types.Slice)
		return ok && u.unify(x.Elem(), y.Elem())
	case *types.Array:
		y, ok := y.(*types.Array)
		return ok && x.Len() == y.Len() && u.unify(x.Elem(), y.Elem())
	case *types.Map:
		y, ok := y.(*types.Map)
		return ok && u.unify(x.Key(), y.Key()) && u.unify(x.Elem(), y.Elem())
	case *types.Chan:
		y, ok := y.(*types.Chan)
		return ok && x.Dir() == y.Dir() && u.unify(x.Elem(), y.Elem())
	case *types.Named:
		y, ok := y.(*types.Named)
		if !ok || x.Origin() != y.Origin() || x.TypeArgs().Len() != y.TypeArgs().Len() {
			return false
		}
		for i := range x.TypeArgs().Len() {
			if !u.unify(x.TypeArgs().At(i), y.TypeArgs().At(i)) {
				return false
			}
		}
		return true
	case *types.Tuple:
		y, ok := y.(*types.Tuple)
		if !ok || x.Len() != y.Len() {
			return false
		}
		for i := range x.Len() {
			if !u.unify(x.At(i).Type(), y.At(i).Type()) {
				return false
			}
		}
		return true
	case *types.Signature:
		y, ok := y.(*types.Signature)
		return ok && x.Variadic() == y.Variadic() &&
			u.unify(x.Params(), y.Params()) && u.unify(x.Results(), y.Results())
	case *types.Struct:
		y, ok := y.(*types.Struct)
		if !ok || x.NumFields() != y.NumFields() {
			return false
		}
		for i := range x.NumFields() {
			if x.Field(i).Id() != y.Field(i).Id() || !u.unify(x.Field(i).Type(), y.Field(i).Type()) {
				return false
			}
		}
		return true
	case *types.Interface:
		y, ok := y.(*types.Interface)
		if !ok || x.NumMethods() != y.NumMethods() {
			return false
		}
		for i := range x.NumMethods() { // both are sorted by Id
			if x.Method(i).Id() != y.Method(i).Id() || !u.unify(x.Method(i).Type(), y.Method(i).Type()) {
				return false
			}
		}
		return true
	}
	return types.Identical(x, y)
}

// bind records p = t. It fails if t contains p, because no type contains
// itself.
func (u *unifier) bind(p *types.TypeParam, t types.Type) bool {
	if u.contains(t, p) {
		return false
	}
	u.bound[p] = t
	return true
}

func (u *unifier) contains(t types.Type, p *types.TypeParam) bool {
	found := false
	u.rewrite(t, func(q *types.TypeParam) types.Type {
		found = found || q == p
		return q
	})
	return found
}

// solve uses the constraints to bind what the methods left open. A
// constraint with a single type, such as ~[]E or *T, ties parameters to each
// other. A parameter still free afterwards can stay as it is, as an
// arbitrary argument, if it alone has to satisfy its constraint. Where it
// also stands for another parameter, it needs a type that fits both. This is
// a best effort: instantiate checks every constraint.
func (u *unifier) solve() {
	for _, p := range u.params {
		term := singleTerm(p.Constraint())
		if term == nil {
			continue
		}
		t := u.walk(p)
		if _, ok := u.free(t); !ok && term.Tilde() {
			t = t.Underlying()
		}
		u.unify(t, term.Type())
	}
	for _, p := range u.params {
		root, ok := u.free(u.walk(p))
		if !ok || u.fits(root, root) {
			continue
		}
		for _, c := range u.candidates(root) {
			if !u.fits(root, c) {
				continue
			}
			if q, ok := c.(*types.TypeParam); ok {
				delete(u.bound, q) // q led to root; now root leads to q
			}
			if u.bind(root, c) {
				break
			}
		}
	}
}

// fits reports whether t satisfies the constraints of every parameter that
// root stands for.
func (u *unifier) fits(root *types.TypeParam, t types.Type) bool {
	for _, p := range u.params {
		if u.walk(p) != root {
			continue
		}
		c, ok := u.resolve(p.Constraint()).Underlying().(*types.Interface)
		if !ok || !types.Satisfies(t, c) {
			return false
		}
	}
	return true
}

// candidates returns types worth trying for root: the parameters it stands
// for, the types their constraints list, and int.
func (u *unifier) candidates(root *types.TypeParam) []types.Type {
	var params, terms []types.Type
	for _, p := range u.params {
		if u.walk(p) == root {
			if p != root {
				params = append(params, p)
			}
			for _, t := range termsOf(p.Constraint()) {
				terms = append(terms, u.resolve(t.Type()))
			}
		}
	}
	return append(append(params, terms...), types.Typ[types.Int])
}

// termsOf returns the types a constraint lists, through embedded interfaces.
func termsOf(constraint types.Type) []*types.Term {
	it, ok := constraint.Underlying().(*types.Interface)
	if !ok {
		return nil
	}
	var terms []*types.Term
	for i := range it.NumEmbeddeds() {
		switch e := types.Unalias(it.EmbeddedType(i)).(type) {
		case *types.Union:
			for j := range e.Len() {
				if t := e.Term(j); types.IsInterface(t.Type()) {
					terms = append(terms, termsOf(t.Type())...)
				} else {
					terms = append(terms, t)
				}
			}
		default:
			if types.IsInterface(e) {
				terms = append(terms, termsOf(e)...)
			} else {
				terms = append(terms, types.NewTerm(false, e))
			}
		}
	}
	return terms
}

func singleTerm(constraint types.Type) *types.Term {
	if terms := termsOf(constraint); len(terms) == 1 {
		return terms[0]
	}
	return nil
}

// args returns the solution for n's type parameters.
func (u *unifier) args(n *types.Named) []types.Type {
	args := paramsOf(n)
	for i, a := range args {
		args[i] = u.resolve(a)
	}
	return args
}

// resolve replaces every bound parameter in t.
func (u *unifier) resolve(t types.Type) types.Type {
	return u.rewrite(t, func(p *types.TypeParam) types.Type { return p })
}

// rewrite rebuilds t with bound parameters replaced and leaf applied to the
// remaining ones. bind keeps bindings free of cycles, so it terminates.
func (u *unifier) rewrite(t types.Type, leaf func(*types.TypeParam) types.Type) types.Type {
	t = u.walk(t)
	rw := func(t types.Type) types.Type { return u.rewrite(t, leaf) }
	switch t := t.(type) {
	case *types.TypeParam:
		return leaf(t)
	case *types.Pointer:
		return types.NewPointer(rw(t.Elem()))
	case *types.Slice:
		return types.NewSlice(rw(t.Elem()))
	case *types.Array:
		return types.NewArray(rw(t.Elem()), t.Len())
	case *types.Map:
		return types.NewMap(rw(t.Key()), rw(t.Elem()))
	case *types.Chan:
		return types.NewChan(t.Dir(), rw(t.Elem()))
	case *types.Named:
		if t.TypeArgs().Len() == 0 {
			return t
		}
		args := make([]types.Type, t.TypeArgs().Len())
		for i := range args {
			args[i] = rw(t.TypeArgs().At(i))
		}
		inst, err := types.Instantiate(nil, t.Origin(), args, false)
		if err != nil {
			return t
		}
		return inst
	case *types.Tuple:
		vars := make([]*types.Var, t.Len())
		for i := range vars {
			v := t.At(i)
			vars[i] = types.NewVar(v.Pos(), v.Pkg(), v.Name(), rw(v.Type()))
		}
		return types.NewTuple(vars...)
	case *types.Signature:
		params := rw(t.Params()).(*types.Tuple)
		results := rw(t.Results()).(*types.Tuple)
		return types.NewSignatureType(nil, nil, nil, params, results, t.Variadic())
	case *types.Struct:
		fields := make([]*types.Var, t.NumFields())
		tags := make([]string, len(fields))
		for i := range fields {
			f := t.Field(i)
			fields[i] = types.NewField(f.Pos(), f.Pkg(), f.Name(), rw(f.Type()), f.Embedded())
			tags[i] = t.Tag(i)
		}
		return types.NewStruct(fields, tags)
	case *types.Interface:
		if t.NumMethods() == 0 || !t.IsMethodSet() {
			return t
		}
		methods := make([]*types.Func, t.NumMethods())
		for i := range methods {
			m := t.Method(i)
			methods[i] = types.NewFunc(token.NoPos, m.Pkg(), m.Name(), rw(m.Type()).(*types.Signature))
		}
		return types.NewInterfaceType(methods, nil).Complete()
	}
	return t
}
