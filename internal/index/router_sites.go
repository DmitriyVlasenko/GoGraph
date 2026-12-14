package index

import (
	"go/ast"
	"go/constant"
	"go/types"
	"regexp"
	"strings"

	"github.com/DmitriyVlasenko/GoGraph/internal/graph"
)

const gorillaMux = "github.com/gorilla/mux"

var routerPattern = regexp.MustCompile(`^/(?:[A-Za-z0-9_./$*~-]|\{[A-Za-z0-9_]+(?::[A-Za-z0-9_./$*~:\[\]+^()|?\\{},-]+)?\})*$`)

func chiPackage(pkg string) bool {
	return pkg == "github.com/go-chi/chi" || pkg == "github.com/go-chi/chi/v5"
}

// Use named framework types and the declaring method, rather than matching
// unrelated methods with names such as Get or Handle.
func routerType(t types.Type) string {
	t = types.Unalias(t)
	if ptr, ok := t.(*types.Pointer); ok {
		t = types.Unalias(ptr.Elem())
	}
	n, ok := t.(*types.Named)
	if !ok || n.Obj().Pkg() == nil {
		return ""
	}
	pkg, name := n.Obj().Pkg().Path(), n.Obj().Name()
	switch {
	case chiPackage(pkg) && (name == "Mux" || name == "Router"):
		return "chi"
	case pkg == gorillaMux && name == "Router":
		return "gorilla"
	case pkg == gorillaMux && name == "Route":
		return "gorillaRoute"
	}
	return ""
}

type routerValue struct {
	v *types.Var
	c *ast.CallExpr
}

func routerRef(info *types.Info, expr ast.Expr) routerValue {
	switch expr := ast.Unparen(expr).(type) {
	case *ast.Ident:
		v, _ := info.ObjectOf(expr).(*types.Var)
		return routerValue{v: v}
	case *ast.CallExpr:
		return routerValue{c: expr}
	default:
		return routerValue{}
	}
}

type routerCall struct {
	pending
	call     *ast.CallExpr
	family   string
	method   string
	receiver routerValue
	args     []ast.Expr
}

func (c routerCall) str(i int) string {
	if i < len(c.args) {
		if v := c.info.Types[c.args[i]].Value; v != nil && v.Kind() == constant.String {
			return constant.StringVal(v)
		}
	}
	return ""
}

type routerParent struct {
	value   routerValue
	prefix  string // empty is a transparent link, unknown is recorded separately
	unknown bool
}

type routerSites struct {
	calls   []routerCall
	aliases map[*types.Var]routerValue
	parents map[routerValue][]routerParent
	roots   map[routerValue]bool
	params  map[graph.NodeID]map[int]*types.Var
	joins   map[string][]routeJoinArg
	strings map[*types.Var]routeBinding
	// Local paths are safe to read only after collecting all writes.
	finishedStrings bool
}

func (r *routerSites) declareParams(id graph.NodeID, params *types.Tuple) {
	for i := 0; i < params.Len(); i++ {
		param := params.At(i)
		family := routerType(param.Type())
		if family != "chi" && family != "gorilla" {
			continue
		}
		if r.params == nil {
			r.params = make(map[graph.NodeID]map[int]*types.Var)
		}
		if r.params[id] == nil {
			r.params[id] = make(map[int]*types.Var)
		}
		r.params[id][i] = param
	}
}

// Imports can see the regular package while extraction uses its test variant.
// Resolve the function through the graph before indexing its source parameters.
func (b *builder) routeParams(fn *types.Func) map[int]*types.Var {
	q, _ := b.qnameOf(fn)
	id, _ := b.g.Lookup(q)
	return b.routes.params[id]
}

func (r *routerSites) bind(info *types.Info, id *ast.Ident, rhs []ast.Expr, i, n int) {
	if id == nil || len(rhs) == 0 {
		return
	}
	v, _ := info.ObjectOf(id).(*types.Var)
	if v == nil || routerType(v.Type()) == "" {
		return
	}
	if r.aliases == nil {
		r.aliases = make(map[*types.Var]routerValue)
	}
	if info.Defs[id] == v && len(rhs) == n {
		if _, recorded := r.aliases[v]; !recorded {
			r.aliases[v] = routerRef(info, rhs[i])
		}
	} else {
		// A reassignment or tuple result can supply a different router.
		r.aliases[v] = routerValue{}
	}
}

func (r *routerSites) resolve(value routerValue) routerValue {
	for steps := 0; value.v != nil; steps++ {
		source, ok := r.aliases[value.v]
		if !ok {
			break
		}
		if steps >= len(r.aliases) {
			return routerValue{}
		}
		value = source
	}
	return value
}

func (b *builder) collectRouterCall(w pending, call *ast.CallExpr) {
	id := calleeIdent(call.Fun)
	if id == nil {
		return
	}
	fn, _ := w.info.Uses[id].(*types.Func)
	if fn == nil || fn.Pkg() == nil {
		return
	}
	args := call.Args
	var receiver routerValue
	if sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr); ok {
		if selection := w.info.Selections[sel]; selection != nil {
			if selection.Kind() == types.MethodExpr {
				if len(args) == 0 {
					return
				}
				receiver, args = routerRef(w.info, args[0]), args[1:]
			} else {
				receiver = routerRef(w.info, sel.X)
			}
		}
	}
	sig := fn.Origin().Signature()
	pkg := fn.Pkg().Path()
	if chiPackage(pkg) || pkg == gorillaMux {
		family := ""
		if recv := sig.Recv(); recv != nil {
			family = routerType(recv.Type())
		} else if fn.Name() == "NewRouter" || chiPackage(pkg) && fn.Name() == "NewMux" {
			family = "constructor"
		}
		if family != "" {
			b.routes.calls = append(b.routes.calls, routerCall{w, call, family, fn.Name(), receiver, args})
		}
		return
	}
	if len(b.routes.params) == 0 || b.pkgNode[pkg] == 0 {
		return
	}
	// Concrete calls to module helpers can supply routers to their parameters,
	// including registrations in a different package.
	if recv := sig.Recv(); recv != nil {
		if _, ok := recv.Type().Underlying().(*types.Interface); ok {
			return
		}
	}
	for i, param := range b.routeParams(fn) {
		if i < len(args) {
			b.routes.link(routerValue{v: param}, routerRef(w.info, args[i]), "", false)
		}
	}
}

func (r *routerSites) link(child, parent routerValue, prefix string, unknown bool) {
	if child == (routerValue{}) {
		return
	}
	if r.parents == nil {
		r.parents = make(map[routerValue][]routerParent)
	}
	r.parents[child] = append(r.parents[child], routerParent{parent, prefix, unknown})
}

func (r *routerSites) prefix(value routerValue, visiting map[routerValue]bool) (string, bool) {
	value = r.resolve(value)
	if visiting[value] {
		return "", false
	}
	parents := r.parents[value]
	if len(parents) == 0 {
		return "", r.roots[value]
	}
	visiting[value] = true
	defer delete(visiting, value)
	result := ""
	for i, p := range parents {
		prefix, ok := r.prefix(p.value, visiting)
		if p.unknown || !ok {
			return "", false
		}
		prefix = strings.TrimRight(prefix+p.prefix, "/")
		if i > 0 && result != prefix {
			return "", false
		}
		result = prefix
	}
	return result, true
}

func validRouterPattern(path string) bool {
	return len(path) <= 160 && routerPattern.MatchString(path)
}

func (b *builder) routeHandler(info *types.Info, expr ast.Expr) graph.NodeID {
	if cast, ok := ast.Unparen(expr).(*ast.CallExpr); ok && len(cast.Args) == 1 {
		if n, ok := types.Unalias(info.TypeOf(cast.Fun)).(*types.Named); ok &&
			n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == "net/http" && n.Obj().Name() == "HandlerFunc" &&
			info.Types[cast.Fun].IsType() {
			expr = cast.Args[0]
		}
	}
	fn, _ := info.Uses[calleeIdent(expr)].(*types.Func)
	if fn == nil {
		return 0
	}
	q, _ := b.qnameOf(fn)
	id, _ := b.g.Lookup(q)
	return id
}

func (b *builder) appendRouterSite(c routerCall, method, path, suffix string, handler ast.Expr) {
	if !validRouterPattern(path) {
		path = ""
	}
	if path != "" || !validRouterPattern(suffix) {
		suffix = ""
	}
	line, _ := b.lines(calleeIdent(c.call.Fun).Pos(), c.call.End())
	b.g.Sites = append(b.g.Sites, graph.Site{
		Owner: c.owner, Handler: b.routeHandler(c.info, handler), Line: line,
		Kind: "route", Method: method, Path: path, PathSuffix: suffix,
	})
}

func (b *builder) recordRouterSites() {
	r := &b.routes
	if len(r.calls) == 0 {
		return
	}
	r.finishedStrings = true
	r.roots = make(map[routerValue]bool)
	gorilla := b.gorillaRoutes()
	for _, c := range r.calls {
		value := routerValue{c: c.call}
		switch c.family {
		case "constructor":
			r.roots[value] = true
		case "chi":
			b.chiLinks(c, value)
		}
	}
	for _, c := range r.calls {
		switch c.family {
		case "chi":
			b.recordChiRoute(c)
		case "gorilla", "gorillaRoute":
			if route := gorilla[c.call]; route != nil && route.call.call == c.call {
				b.recordGorillaRoute(route)
			}
		}
	}
}
