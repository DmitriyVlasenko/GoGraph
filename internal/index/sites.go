package index

import (
	"go/ast"
	"go/constant"
	"go/types"
	"regexp"
	"strings"

	"github.com/DmitriyVlasenko/GoGraph/internal/graph"
)

var (
	driverName = regexp.MustCompile("^[a-zA-Z0-9_+-]{1,32}$")
	routePath  = regexp.MustCompile("^/[a-zA-Z0-9_./{}$-]{0,159}$")
	methodName = regexp.MustCompile("^[A-Z]{1,16}$")
)

// recordSite runs after declaration indexing, so a handler can be resolved
// even when its declaration is in another file.
func (b *builder) recordSite(w pending, call *ast.CallExpr, request requestEvidence) {
	id := calleeIdent(call.Fun)
	if id == nil {
		return
	}
	fn, ok := w.info.Uses[id].(*types.Func)
	if !ok || fn.Pkg() == nil {
		if op, api, ok := elasticFieldCall(w.info, call.Fun); ok {
			line, _ := b.lines(id.Pos(), id.Pos())
			b.g.Sites = append(b.g.Sites, graph.Site{Kind: "client", Owner: w.owner, Line: line, Product: op.product, Action: op.action, API: api})
		}
		return
	}
	pkg := fn.Pkg().Path()
	if wrapper, ok := b.rpc.wrappers[pkg+"."+fn.Name()]; ok && fn.Signature().Recv() == nil && wrapper.arg < len(call.Args) {
		line, _ := b.lines(id.Pos(), id.Pos())
		b.rpc.allow(w.info, id)
		wrapper.desc.bind(w.owner, line, w.info.TypeOf(call.Args[wrapper.arg]), fn.Signature().Params().At(wrapper.arg).Type())
	}
	op, client := clientCall(fn)
	if !client && pkg != "net/http" && pkg != "database/sql" && pkg != "github.com/jmoiron/sqlx" {
		return
	}
	name, ok := b.qnameOf(fn)
	if !ok {
		return
	}
	args := call.Args
	if sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr); ok && len(args) > 0 {
		if s := w.info.Selections[sel]; s != nil && s.Kind() == types.MethodExpr {
			args = args[1:]
		}
	}
	str := func(i int) string {
		if i < len(args) {
			if v := w.info.Types[args[i]].Value; v != nil && v.Kind() == constant.String {
				return constant.StringVal(v)
			}
		}
		return ""
	}
	line, _ := b.lines(id.Pos(), id.Pos())
	s := graph.Site{Owner: w.owner, Line: line}
	if client {
		s.Kind, s.Product, s.Action, s.API = "client", op.product, op.action, name
		s.Handler = b.integrationHandler(w.info, fn.Name(), args, op)
		if pkg == grpcPackage || pkg == connectPackage {
			b.recordRPCSite(w.info, fn, call, args, s)
			return
		}
		b.g.Sites = append(b.g.Sites, s)
		return
	}
	switch name {
	case "net/http.Handle", "net/http.HandleFunc", "net/http.(*ServeMux).Handle", "net/http.(*ServeMux).HandleFunc":
		s.Kind = "route"
		if len(args) > 0 {
			route := b.routePattern(w.info, args[0], 8)
			if route.exact {
				pattern := strings.Fields(route.value)
				switch len(pattern) {
				case 1:
					s.Path = pattern[0]
				case 2:
					if methodName.MatchString(pattern[0]) {
						s.Method, s.Path = pattern[0], pattern[1]
					}
				}
			} else if validRouterPattern(route.value) {
				s.PathSuffix = route.value
			}
		}
		if len(args) > 1 {
			s.Handler = b.routeHandler(w.info, args[1])
		}
	case "net/http.ListenAndServe", "net/http.ListenAndServeTLS", "net/http.Serve", "net/http.ServeTLS",
		"net/http.(*Server).ListenAndServe", "net/http.(*Server).ListenAndServeTLS", "net/http.(*Server).Serve", "net/http.(*Server).ServeTLS":
		s.Kind = "listen"
	case "net/http.Get", "net/http.Head", "net/http.Post", "net/http.PostForm",
		"net/http.(*Client).Get", "net/http.(*Client).Head", "net/http.(*Client).Post", "net/http.(*Client).PostForm", "net/http.(*Client).Do":
		s.Kind = "http"
		if fn.Name() == "Do" {
			s.Method, s.Path = request.method, request.path
		} else {
			s.Method = strings.ToUpper(strings.TrimSuffix(fn.Name(), "Form"))
			s.Path = literalHTTPPath(str(0))
		}
	case "database/sql.Open", "database/sql.OpenDB", "github.com/jmoiron/sqlx.Open", "github.com/jmoiron/sqlx.Connect", "github.com/jmoiron/sqlx.MustConnect", "github.com/jmoiron/sqlx.ConnectContext", "github.com/jmoiron/sqlx.MustConnectContext":
		s.Kind = "sql"
		driver := str(0)
		if strings.HasSuffix(fn.Name(), "Context") {
			driver = str(1)
		}
		s.API, s.Action, s.Product = name, "setup", sqlProduct(driver)
		if driverName.MatchString(driver) {
			s.Driver = driver
		}
	default:
		if !strings.HasPrefix(name, "database/sql.(*DB).") && !strings.HasPrefix(name, "database/sql.(*Tx).") &&
			!strings.HasPrefix(name, "database/sql.(*Conn).") && !strings.HasPrefix(name, "database/sql.(*Stmt).") {
			return
		}
		switch strings.TrimSuffix(fn.Name(), "Context") {
		case "Query", "QueryRow", "Exec", "Prepare", "Begin", "BeginTx", "Ping":
			s.Kind = "sql"
			s.API = name
			s.Action = strings.ToLower(strings.TrimSuffix(fn.Name(), "Context"))
		default:
			return
		}
	}
	if !routePath.MatchString(s.Path) {
		s.Path = ""
	}
	b.g.Sites = append(b.g.Sites, s)
}
