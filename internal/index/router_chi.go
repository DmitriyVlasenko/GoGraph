package index

import (
	"go/ast"
	"go/types"
	"strings"
)

func (b *builder) chiLinks(c routerCall, value routerValue) {
	r := &b.routes
	switch c.method {
	case "With", "Group", "Route":
		prefix, callback := "", 0
		if c.method == "Route" {
			prefix, callback = c.str(0), 1
		}
		r.link(value, c.receiver, prefix, c.method == "Route" && !validRouterPattern(prefix))
		if c.method != "With" && callback < len(c.args) {
			expr := c.args[callback]
			sig, _ := c.info.TypeOf(expr).(*types.Signature)
			if sig != nil && sig.Params().Len() == 1 {
				param := sig.Params().At(0)
				// For a named function use its declaration's parameter.
				if fn, ok := c.info.Uses[calleeIdent(expr)].(*types.Func); ok {
					param = b.routeParams(fn)[0]
				}
				if param != nil {
					r.link(routerValue{v: param}, value, "", false)
				}
			}
		}
	case "Mount":
		if len(c.args) != 2 || routerType(c.info.TypeOf(c.args[1])) != "chi" {
			return
		}
		prefix := c.str(0)
		child := r.resolve(routerRef(c.info, c.args[1]))
		r.link(child, c.receiver, prefix, !validRouterPattern(prefix))
	}
}

func (b *builder) recordChiRoute(c routerCall) {
	method, pathArg := "", 0
	switch c.method {
	case "Get", "Post", "Put", "Patch", "Delete", "Head", "Options", "Connect", "Trace", "Query":
		method = strings.ToUpper(c.method)
	case "Handle", "HandleFunc":
	case "Method", "MethodFunc":
		method, pathArg = strings.ToUpper(c.str(0)), 1
		if !methodName.MatchString(method) {
			method = ""
		}
	default:
		return
	}
	if len(c.args) <= pathArg+1 {
		return
	}
	path, suffix := "", ""
	prefix, known := b.routes.prefix(c.receiver, make(map[routerValue]bool))
	pattern := b.routePattern(c.info, c.args[pathArg], 8)
	if validRouterPattern(pattern.value) {
		if known && pattern.exact {
			path = prefix + pattern.value
		} else {
			suffix = pattern.value
		}
	}
	b.appendRouterSite(c, method, path, suffix, ast.Unparen(c.args[pathArg+1]))
}
