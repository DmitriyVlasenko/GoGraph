package index

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"path"
	"slices"
	"strings"
)

type routePart struct {
	value string
	exact bool // otherwise value is a known suffix, or empty
}

type routeJoinArg struct {
	param int // -1 for a constant or unknown expression in the helper
	part  routePart
}

type routeBinding struct {
	info *types.Info
	expr ast.Expr // nil when assigned more than once or address-taken
}

func (r *routerSites) bindRouteString(info *types.Info, expr ast.Expr, rhs []ast.Expr, i, n int) {
	id, ok := ast.Unparen(expr).(*ast.Ident)
	if !ok || id == nil {
		return
	}
	v, ok := info.ObjectOf(id).(*types.Var)
	if !ok || v.Pkg() == nil || v.Parent() == v.Pkg().Scope() || v.IsField() {
		return
	}
	basic, _ := v.Type().Underlying().(*types.Basic)
	if basic == nil || basic.Kind() != types.String {
		return
	}
	if r.strings == nil {
		r.strings = make(map[*types.Var]routeBinding)
	}
	if info.Defs[id] != v || len(rhs) != n {
		r.strings[v] = routeBinding{}
	} else if _, seen := r.strings[v]; !seen {
		r.strings[v] = routeBinding{info, rhs[i]}
	}
}

func routeConstant(info *types.Info, expr ast.Expr) routePart {
	if v := info.Types[expr].Value; v != nil && v.Kind() == constant.String {
		return routePart{constant.StringVal(v), true}
	}
	return routePart{}
}

func isPathJoin(fn *types.Func) bool {
	return fn != nil && fn.Pkg() != nil && fn.Pkg().Path() == "path" && fn.Name() == "Join"
}

// Model small, transparent helpers such as return path.Join(cfg.Prefix, p).
// Field reads and arbitrary calculations inside the helper remain unknown.
func (b *builder) declareRouteJoin(info *types.Info, fn *types.Func, body *ast.BlockStmt) {
	if fn.Signature().Recv() != nil || len(body.List) != 1 {
		return
	}
	ret, ok := body.List[0].(*ast.ReturnStmt)
	if !ok || len(ret.Results) != 1 {
		return
	}
	call, ok := ast.Unparen(ret.Results[0]).(*ast.CallExpr)
	if !ok || call.Ellipsis.IsValid() {
		return
	}
	target, _ := info.Uses[calleeIdent(call.Fun)].(*types.Func)
	if !isPathJoin(target) {
		return
	}
	name, ok := b.qnameOf(fn)
	if !ok {
		return
	}
	params := fn.Signature().Params()
	args := make([]routeJoinArg, len(call.Args))
	for i, arg := range call.Args {
		args[i] = routeJoinArg{param: -1, part: routeConstant(info, arg)}
		if id, ok := ast.Unparen(arg).(*ast.Ident); ok {
			for j := range params.Len() {
				if info.Uses[id] == params.At(j) {
					args[i].param = j
					break
				}
			}
		}
	}
	if b.routes.joins == nil {
		b.routes.joins = make(map[string][]routeJoinArg)
	}
	b.routes.joins[name] = args
}

func (b *builder) routePattern(info *types.Info, expr ast.Expr, depth int) routePart {
	if part := routeConstant(info, expr); part.exact || depth == 0 {
		return part
	}
	switch x := ast.Unparen(expr).(type) {
	case *ast.Ident:
		if b.routes.finishedStrings {
			v, _ := info.Uses[x].(*types.Var)
			if binding := b.routes.strings[v]; binding.expr != nil {
				return b.routePattern(binding.info, binding.expr, depth-1)
			}
		}
	case *ast.BinaryExpr:
		if x.Op == token.ADD {
			return concatRouteParts(b.routePattern(info, x.X, depth-1), b.routePattern(info, x.Y, depth-1))
		}
	}
	call, ok := ast.Unparen(expr).(*ast.CallExpr)
	if !ok || call.Ellipsis.IsValid() {
		return routePart{}
	}
	fn, _ := info.Uses[calleeIdent(call.Fun)].(*types.Func)
	if fn == nil {
		return routePart{}
	}
	var parts []routePart
	if isPathJoin(fn) {
		for _, arg := range call.Args {
			parts = append(parts, b.routePattern(info, arg, depth-1))
		}
	} else {
		name, _ := b.qnameOf(fn)
		args, modeled := b.routes.joins[name]
		if !modeled {
			return routePart{}
		}
		for _, arg := range args {
			part := arg.part
			if arg.param >= 0 && arg.param < len(call.Args) {
				part = b.routePattern(info, call.Args[arg.param], depth-1)
			}
			parts = append(parts, part)
		}
	}
	return joinRouteParts(parts)
}

func concatRouteParts(left, right routePart) routePart {
	if right.exact {
		if left.exact || left.value != "" {
			return routePart{left.value + right.value, left.exact}
		}
	}
	if validRouterPattern(right.value) {
		// The initial slash is a segment boundary even when the prefix
		// came from runtime data.
		return routePart{value: right.value}
	}
	return routePart{}
}

func joinRouteParts(parts []routePart) routePart {
	var values []string
	exact := true
	for i := len(parts) - 1; i >= 0; i-- {
		values = append(values, parts[i].value)
		if !parts[i].exact {
			exact = false
			break
		}
	}
	slices.Reverse(values)
	if exact {
		return routePart{path.Join(values...), true}
	}
	// A later ".." may remove segments from the unknown prefix. Do not
	// characterize that path from a fragment of the expression.
	for _, v := range values {
		if slices.Contains(strings.Split(v, "/"), "..") {
			return routePart{}
		}
	}
	suffix := "/" + strings.TrimLeft(path.Join(values...), "/")
	if suffix == "/" || !validRouterPattern(suffix) {
		return routePart{}
	}
	return routePart{value: suffix}
}
