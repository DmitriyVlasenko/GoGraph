package index

import (
	"bytes"
	"go/doc"
	"go/types"
	"strings"

	"gograph/internal/graph"
)

// universeError is the predeclared error interface. It gets a node (QName
// "error") so that "who implements error" can be answered; uses of it are not
// recorded as references, since nearly every function returns it (D-010).
var universeError = types.Universe.Lookup("error").(*types.TypeName)

// qnameOf returns the identity QName of a package-level object, a method or
// a field, per ARCHITECTURE.md "Qualified names". It reports false for
// objects that never become nodes: locals, parameters, type parameters,
// blank identifiers, universe objects and methods of unnamed interfaces.
//
// QNames are strings built from import paths and names, so the same
// declaration seen from different type-checking universes (a package and its
// test variant) maps to the same node. Never key nodes on object pointers.
func (b *builder) qnameOf(obj types.Object) (string, bool) {
	if obj == nil || obj.Pkg() == nil || obj.Name() == "_" {
		return "", false
	}
	pkg := obj.Pkg().Path()
	pkgLevel := obj.Parent() == obj.Pkg().Scope()
	switch o := obj.(type) {
	case *types.Func:
		o = o.Origin()
		recv := o.Signature().Recv()
		if recv == nil {
			if !pkgLevel || o.Name() == "init" { // init funcs are named by declaration order, not looked up
				return "", false
			}
			return pkg + "." + o.Name(), true
		}
		t, ptr := recv.Type(), false
		if p, ok := t.(*types.Pointer); ok {
			t, ptr = p.Elem(), true
		}
		named, ok := types.Unalias(t).(*types.Named)
		if !ok {
			return "", false // method of an unnamed interface literal
		}
		tn := named.Origin().Obj()
		if tn.Pkg() == nil || tn.Parent() != tn.Pkg().Scope() {
			return "", false // method of a type declared inside a function
		}
		typ := tn.Name()
		if ptr {
			return pkg + ".(*" + typ + ")." + o.Name(), true
		}
		return pkg + "." + typ + "." + o.Name(), true
	case *types.Var:
		o = o.Origin()
		if o.IsField() {
			owner := b.ownerOf(o)
			if owner == nil {
				return "", false // field of an anonymous or local struct
			}
			return pkg + "." + owner.Name() + "." + o.Name(), true
		}
		if !pkgLevel {
			return "", false
		}
		return pkg + "." + o.Name(), true
	case *types.TypeName, *types.Const:
		if !pkgLevel {
			return "", false // local types and constants, type parameters
		}
		return pkg + "." + o.Name(), true
	}
	return "", false
}

// ownerOf returns the package-level named struct type that declares field f,
// or nil. Struct fields do not know their struct, so the owner is found by
// scanning f's package scope once. "type T S" shares S's field objects; the
// owner is the type declared nearest before the field, which is the type
// whose struct literal contains it.
func (b *builder) ownerOf(f *types.Var) *types.TypeName {
	if tn, ok := b.owner[f]; ok {
		return tn
	}
	pkg := f.Pkg()
	if pkg == nil || b.scanned[pkg] {
		return nil
	}
	b.scanned[pkg] = true
	scope := pkg.Scope()
	for _, name := range scope.Names() {
		tn, ok := scope.Lookup(name).(*types.TypeName)
		if !ok || tn.IsAlias() {
			continue
		}
		st, ok := tn.Type().Underlying().(*types.Struct)
		if !ok {
			continue
		}
		for i := range st.NumFields() {
			fld := st.Field(i)
			if cur, ok := b.owner[fld]; !ok || closerOwner(tn, cur, fld) {
				b.owner[fld] = tn
			}
		}
	}
	return b.owner[f]
}

// closerOwner reports whether cand is a better owner for f than cur: the
// latest type name declared at or before f.
func closerOwner(cand, cur *types.TypeName, f *types.Var) bool {
	before := func(t *types.TypeName) bool { return t.Pos().IsValid() && t.Pos() <= f.Pos() }
	return before(cand) && (!before(cur) || cand.Pos() > cur.Pos())
}

// kindOf maps an object to a node kind.
func kindOf(obj types.Object) graph.Kind {
	switch o := obj.(type) {
	case *types.Func:
		if o.Signature().Recv() != nil {
			return graph.KindMethod
		}
		return graph.KindFunc
	case *types.TypeName:
		if o.IsAlias() {
			return graph.KindAlias
		}
		switch o.Type().Underlying().(type) {
		case *types.Struct:
			return graph.KindStruct
		case *types.Interface:
			return graph.KindInterface
		}
		return graph.KindType
	case *types.Var:
		if o.IsField() {
			return graph.KindField
		}
		return graph.KindVar
	case *types.Const:
		return graph.KindConst
	}
	return graph.KindInvalid
}

// sigOf renders a compact signature or type for obj. Types from obj's own
// package are unqualified; others are qualified by package name.
func sigOf(obj types.Object) string {
	home := obj.Pkg()
	qf := func(p *types.Package) string {
		if home != nil && p.Path() == home.Path() {
			return ""
		}
		return p.Name()
	}
	switch o := obj.(type) {
	case *types.Func:
		var buf bytes.Buffer
		types.WriteSignature(&buf, o.Signature(), qf)
		return buf.String()
	case *types.Var:
		return clip(types.TypeString(o.Type(), qf), 120)
	case *types.Const:
		s := types.TypeString(o.Type(), qf)
		if v := o.Val(); v != nil {
			s += " = " + clip(v.String(), 40)
		}
		return s
	case *types.TypeName:
		if a, ok := o.Type().(*types.Alias); ok {
			return "= " + clip(types.TypeString(a.Rhs(), qf), 120)
		}
		tparams := ""
		if named, ok := o.Type().(*types.Named); ok && named.TypeParams().Len() > 0 {
			var parts []string
			for i := range named.TypeParams().Len() {
				tp := named.TypeParams().At(i)
				parts = append(parts, tp.Obj().Name()+" "+types.TypeString(tp.Constraint(), qf))
			}
			tparams = "[" + strings.Join(parts, ", ") + "]"
		}
		switch o.Type().Underlying().(type) {
		case *types.Struct, *types.Interface:
			return tparams // members are nodes of their own
		}
		return tparams + clip(types.TypeString(o.Type().Underlying(), qf), 120)
	}
	return ""
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// synopsis returns the first sentence of a doc comment, capped at 200 bytes.
func synopsis(text string) string {
	if text == "" {
		return ""
	}
	var p doc.Package
	return clip(p.Synopsis(text), 200)
}
