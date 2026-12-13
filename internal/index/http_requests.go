package index

import (
	"go/ast"
	"go/constant"
	"go/types"
	"net/url"
)

type requestEvidence struct {
	method, path string
}

func literalHTTPPath(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" {
		return ""
	}
	if p := u.EscapedPath(); p != "" {
		return p
	}
	return "/"
}

func httpCall(info *types.Info, expr ast.Expr) (*ast.CallExpr, *types.Func) {
	call, ok := ast.Unparen(expr).(*ast.CallExpr)
	if !ok {
		return nil, nil
	}
	fn, _ := info.Uses[calleeIdent(call.Fun)].(*types.Func)
	if fn == nil || fn.Pkg() == nil || fn.Pkg().Path() != "net/http" {
		return nil, nil
	}
	return call, fn
}

func httpReceiver(fn *types.Func, name string) bool {
	if recv := fn.Signature().Recv(); recv != nil {
		ptr, ok := types.Unalias(recv.Type()).(*types.Pointer)
		if ok {
			n, ok := types.Unalias(ptr.Elem()).(*types.Named)
			return ok && n.Obj().Pkg() == fn.Pkg() && n.Obj().Name() == name
		}
	}
	return false
}

// Bound the analysis to local requests built by net/http. If a request
// escapes, is reassigned, or may be modified, don't attribute its original
// method or URL to the later Do call.
func httpRequests(info *types.Info, root ast.Node) map[*ast.CallExpr]requestEvidence {
	if _, ok := root.(*ast.BlockStmt); !ok {
		return nil
	}
	var candidates map[*types.Var]requestEvidence
	declare := func(id *ast.Ident, rhs []ast.Expr) {
		if id == nil || len(rhs) != 1 {
			return
		}
		v, ok := info.Defs[id].(*types.Var)
		if !ok || id.Name == "_" {
			return // not a new local request binding
		}
		call, fn := httpCall(info, rhs[0])
		if fn == nil || fn.Signature().Recv() != nil {
			return
		}
		i := 0
		switch fn.Name() {
		case "NewRequest":
		case "NewRequestWithContext":
			i = 1
		default:
			return
		}
		if len(call.Args) < i+2 {
			return
		}
		var ev requestEvidence
		if method := info.Types[call.Args[i]].Value; method != nil && method.Kind() == constant.String {
			switch name := constant.StringVal(method); {
			case name == "":
				ev.method = "GET" // net/http's default
			case methodName.MatchString(name):
				ev.method = name
			}
		}
		ev.path = literalHTTPPath(clientString(info, call.Args[i+1]))
		if ev.method != "" || ev.path != "" {
			if candidates == nil {
				candidates = make(map[*types.Var]requestEvidence)
			}
			candidates[v] = ev
		}
	}
	ast.Inspect(root, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.AssignStmt:
			if len(n.Lhs) == 2 {
				id, _ := n.Lhs[0].(*ast.Ident)
				declare(id, n.Rhs)
			}
		case *ast.ValueSpec:
			if len(n.Names) == 2 {
				declare(n.Names[0], n.Values)
			}
		}
		return true
	})
	if len(candidates) == 0 {
		return nil
	}
	allowed := map[*ast.Ident]bool{}
	unsafe := map[*types.Var]bool{}
	sends := map[*ast.CallExpr]*types.Var{}
	ast.Inspect(root, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CallExpr:
			_, fn := httpCall(info, n)
			if fn != nil && fn.Name() == "Do" && httpReceiver(fn, "Client") {
				_, args := httpSelection(info, n)
				if len(args) == 1 {
					id := httpRequestIdent(info, args[0])
					v, _ := info.Uses[id].(*types.Var)
					if _, ok := candidates[v]; ok {
						allowed[id] = true
						sends[n] = v
					}
				}
			}
		case *ast.SelectorExpr:
			// Editing headers cannot change the path or method.
			if n.Sel.Name == "Header" {
				if id, ok := ast.Unparen(n.X).(*ast.Ident); ok {
					allowed[id] = true
				}
			}
		case *ast.Ident:
			if v, ok := info.Uses[n].(*types.Var); ok {
				if _, tracked := candidates[v]; tracked && !allowed[n] {
					unsafe[v] = true
				}
			}
		}
		return true
	})
	evidence := make(map[*ast.CallExpr]requestEvidence, len(sends))
	for send, v := range sends {
		if !unsafe[v] {
			evidence[send] = candidates[v]
		}
	}
	return evidence
}

func httpSelection(info *types.Info, c *ast.CallExpr) (ast.Expr, []ast.Expr) {
	if sel, ok := ast.Unparen(c.Fun).(*ast.SelectorExpr); ok {
		if selection := info.Selections[sel]; selection != nil {
			if selection.Kind() == types.MethodExpr && len(c.Args) > 0 {
				return c.Args[0], c.Args[1:]
			}
			return sel.X, c.Args
		}
	}
	return nil, nil
}

func httpRequestIdent(info *types.Info, expr ast.Expr) *ast.Ident {
	for expr != nil {
		if id, ok := ast.Unparen(expr).(*ast.Ident); ok {
			return id
		}
		call, fn := httpCall(info, expr)
		if fn == nil || (fn.Name() != "WithContext" && fn.Name() != "Clone") || !httpReceiver(fn, "Request") {
			return nil
		}
		expr, _ = httpSelection(info, call)
	}
	return nil
}
