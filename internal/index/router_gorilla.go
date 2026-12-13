package index

import (
	"cmp"
	"go/ast"
	"maps"
	"slices"
	"strings"
)

type gorillaRoute struct {
	router        routerValue
	call          routerCall
	handler       ast.Expr
	path          string
	unknownPath   bool
	prefixOnly    bool
	methods       map[string]bool // nil means no Methods matcher
	unknownMethod bool
}

// Group calls on the same *mux.Route, including builder calls on a saved
// route variable. A Subrouter snapshots the path configured on its parent.
func (b *builder) gorillaRoutes() map[*ast.CallExpr]*gorillaRoute {
	r := &b.routes
	routes := make(map[*ast.CallExpr]*gorillaRoute)
	calls := make(map[*ast.CallExpr]routerCall)
	var ordered []routerCall
	for _, c := range r.calls {
		if c.family == "gorilla" || c.family == "gorillaRoute" {
			calls[c.call] = c
			ordered = append(ordered, c)
		}
	}
	// A fluent receiver call finishes before the call that modifies its result.
	slices.SortStableFunc(ordered, func(a, b routerCall) int { return cmp.Compare(a.call.End(), b.call.End()) })
	var routeFor func(routerCall) *gorillaRoute
	routeFor = func(c routerCall) *gorillaRoute {
		if route, seen := routes[c.call]; seen {
			return route
		}
		routes[c.call] = nil // unknown builder or cycle
		if c.family == "gorilla" {
			if routerType(c.info.TypeOf(c.call)) != "gorillaRoute" {
				return nil
			}
			route := &gorillaRoute{router: c.receiver}
			routes[c.call] = route
			return route
		}
		parent, ok := calls[r.resolve(c.receiver).c]
		if !ok {
			return nil
		}
		route := routeFor(parent)
		routes[c.call] = route
		return route
	}
	for _, c := range ordered {
		route := routeFor(c)
		if route == nil {
			continue
		}
		switch c.method {
		case "Handle", "HandleFunc":
			if len(c.args) == 2 {
				route.addPath(b.routePattern(c.info, c.args[0], 8), false)
				route.call, route.handler = c, c.args[1]
			}
		case "Path", "PathPrefix":
			if len(c.args) == 1 {
				route.addPath(b.routePattern(c.info, c.args[0], 8), c.method == "PathPrefix")
			}
		case "Handler", "HandlerFunc":
			if len(c.args) == 1 {
				route.call, route.handler = c, c.args[0]
			}
		case "Methods":
			route.addMethods(c)
		case "Subrouter":
			r.link(routerValue{c: c.call}, route.router, route.path, route.unknownPath)
		}
	}
	return routes
}

func (r *gorillaRoute) addPath(pattern routePart, prefix bool) {
	r.prefixOnly = prefix
	if !validRouterPattern(pattern.value) {
		r.unknownPath = true
		r.path = ""
		return
	}
	if !pattern.exact {
		r.unknownPath = true
		r.path = pattern.value
		return
	}
	r.path = strings.TrimRight(r.path, "/") + pattern.value
}

func (r *gorillaRoute) addMethods(c routerCall) {
	methods := make(map[string]bool)
	for i := range c.args {
		method := strings.ToUpper(c.str(i))
		if !methodName.MatchString(method) {
			r.unknownMethod = true
			return
		}
		methods[method] = true
	}
	if r.methods != nil {
		maps.DeleteFunc(methods, func(method string, _ bool) bool { return !r.methods[method] })
	}
	r.methods = methods
}

func (b *builder) recordGorillaRoute(r *gorillaRoute) {
	if r.handler == nil || r.prefixOnly || r.path == "" && !r.unknownPath {
		return
	}
	path, suffix := "", r.path
	if prefix, known := b.routes.prefix(r.router, make(map[routerValue]bool)); known && !r.unknownPath {
		path, suffix = prefix+r.path, ""
	}
	if r.methods == nil || r.unknownMethod {
		b.appendRouterSite(r.call, "", path, suffix, r.handler)
		return
	}
	for _, method := range slices.Sorted(maps.Keys(r.methods)) {
		b.appendRouterSite(r.call, method, path, suffix, r.handler)
	}
}
