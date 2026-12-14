package index

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"net/url"
	"regexp"

	"github.com/DmitriyVlasenko/GoGraph/internal/graph"
)

const (
	grpcPackage    = "google.golang.org/grpc"
	connectPackage = "connectrpc.com/connect"
)

var rpcProcedure = regexp.MustCompile(`^/[A-Za-z_][A-Za-z0-9_]*(\.[A-Za-z_][A-Za-z0-9_]*)*/[A-Za-z_][A-Za-z0-9_]*$`)

func rpcPath(s string) string {
	if len(s) <= 160 && rpcProcedure.MatchString(s) {
		return s
	}
	return ""
}

func clientString(info *types.Info, expr ast.Expr) string {
	if v := info.Types[expr].Value; v != nil && v.Kind() == constant.String {
		return constant.StringVal(v)
	}
	return ""
}

func (b *builder) recordRPCSite(info *types.Info, fn *types.Func, call *ast.CallExpr, args []ast.Expr, site graph.Site) {
	stringAt := func(i int) string {
		if i < len(args) {
			return clientString(info, args[i])
		}
		return ""
	}
	if fn.Pkg().Path() == grpcPackage {
		switch fn.Name() {
		case "Invoke":
			site.Path = rpcPath(stringAt(1))
		case "NewStream":
			site.Path = rpcPath(stringAt(2))
			if len(args) > 1 {
				b.allowRPCStreamUse(info, args[1], site.Path)
			}
		case "NewClientStream":
			site.Path = rpcPath(stringAt(3))
			if len(args) > 1 {
				b.allowRPCStreamUse(info, args[1], site.Path)
			}
		case "RegisterService":
			if len(args) > 0 {
				desc := b.rpcRegistration(info, args[0], true)
				if desc == nil {
					break
				}
				if len(args) > 1 && !b.rpc.forwarded[call] {
					desc.bind(site.Owner, site.Line, info.TypeOf(args[1]), desc.serverType)
				}
				for _, method := range desc.methods {
					site.Path = method.path
					b.g.Sites = append(b.g.Sites, site)
				}
				if len(desc.methods) > 0 {
					return
				}
			}
		}
	} else {
		switch site.Action {
		case "register":
			site.Path = rpcPath(stringAt(0))
		case "setup":
			if u, err := url.Parse(stringAt(1)); err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" {
				site.Path = rpcPath(u.EscapedPath())
			}
			// Generated Connect clients append a constant procedure to the
			// configured URL. Keep the procedure, never the URL prefix.
			if len(args) > 1 {
				if expr, ok := ast.Unparen(args[1]).(*ast.BinaryExpr); ok && expr.Op == token.ADD {
					if path := rpcPath(clientString(info, expr.Y)); path != "" {
						site.Path = path
					}
				}
			}
		}
	}
	b.g.Sites = append(b.g.Sites, site)
}

func (b *builder) declareRPCDescriptor(info *types.Info, name *ast.Ident, expr ast.Expr) {
	if desc := b.rpcDescriptorLiteral(info, expr); len(desc.methods) > 0 {
		if q, ok := b.qnameOf(info.Defs[name]); ok {
			if b.rpc.descriptors == nil {
				b.rpc.descriptors = make(map[string]*rpcDescriptor)
			}
			b.rpc.descriptors[q] = &desc
		}
	}
}

type rpcMethod struct {
	path, callback string
	ref            token.Pos // reference to the named handler in the descriptor
	dispatch       []rpcInvoke
}

type rpcDescriptor struct {
	serverType types.Type
	methods    []rpcMethod
	servers    []rpcServer
	streams    map[int64]string // positions in a generated, unkeyed Streams literal
}

func unaddr(expr ast.Expr) ast.Expr {
	expr = ast.Unparen(expr)
	if addr, ok := expr.(*ast.UnaryExpr); ok && addr.Op == token.AND {
		return ast.Unparen(addr.X)
	}
	return expr
}

func (b *builder) rpcRegistration(info *types.Info, expr ast.Expr, inline bool) *rpcDescriptor {
	expr = unaddr(expr)
	if id := calleeIdent(expr); id != nil {
		q, _ := b.qnameOf(info.Uses[id])
		if desc := b.rpc.descriptors[q]; desc != nil {
			b.rpc.allow(info, id)
			return desc
		}
	}
	if inline {
		desc := b.rpcDescriptorLiteral(info, expr)
		if len(desc.methods) > 0 {
			b.verifyRPCDispatch(&desc)
			b.rpc.inline = append(b.rpc.inline, &desc)
			return &desc
		}
	}
	return nil
}

func (b *builder) rpcDescriptorLiteral(info *types.Info, expr ast.Expr) (desc rpcDescriptor) {
	lit, ok := unaddr(expr).(*ast.CompositeLit)
	if !ok {
		return desc
	}
	named, ok := types.Unalias(info.TypeOf(lit)).(*types.Named)
	if !ok || named.Obj().Pkg() == nil || named.Obj().Pkg().Path() != grpcPackage || named.Obj().Name() != "ServiceDesc" {
		return desc
	}
	service := clientString(info, literalField(lit, "ServiceName"))
	if service == "" {
		return desc
	}
	if ptr, ok := types.Unalias(info.TypeOf(literalField(lit, "HandlerType"))).(*types.Pointer); ok && types.IsInterface(ptr.Elem()) {
		desc.serverType = ptr.Elem()
	}
	for _, field := range []struct{ list, name string }{{"Methods", "MethodName"}, {"Streams", "StreamName"}} {
		if list, ok := literalField(lit, field.list).(*ast.CompositeLit); ok {
			streams := field.list == "Streams"
			for i, item := range list.Elts {
				if _, keyed := item.(*ast.KeyValueExpr); keyed {
					streams = false
					desc.streams = nil
				}
				if method, ok := item.(*ast.CompositeLit); ok {
					if path := rpcPath("/" + service + "/" + clientString(info, literalField(method, field.name))); path != "" {
						id := calleeIdent(literalField(method, "Handler"))
						var callback string
						if fn, ok := info.Uses[id].(*types.Func); ok && fn.Signature().Recv() == nil {
							callback, _ = b.qnameOf(fn)
							b.rpc.allow(info, id)
						}
						method := rpcMethod{path: path, callback: callback}
						if callback != "" {
							method.ref = id.Pos()
						}
						desc.methods = append(desc.methods, method)
						if streams {
							if desc.streams == nil {
								desc.streams = make(map[int64]string)
							}
							desc.streams[int64(i)] = path
						}
					}
				}
			}
		}
	}
	return desc
}

// Generated clients reuse exactly one StreamDesc as metadata for NewStream.
// Allow this SDK pattern without allowing writes or arbitrary descriptor aliases.
func (b *builder) allowRPCStreamUse(info *types.Info, expr ast.Expr, path string) {
	idx, ok := unaddr(expr).(*ast.IndexExpr)
	if !ok || path == "" {
		return
	}
	sel, ok := ast.Unparen(idx.X).(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Streams" {
		return
	}
	id := calleeIdent(sel.X)
	q, _ := b.qnameOf(info.Uses[id])
	if d := b.rpc.descriptors[q]; d != nil {
		v := info.Types[idx.Index].Value
		if v != nil && v.Kind() == constant.Int {
			if n, ok := constant.Int64Val(v); ok && d.streams[n] == path {
				b.rpc.allow(info, id)
			}
		}
	}
}

func literalField(lit *ast.CompositeLit, name string) ast.Expr {
	for _, item := range lit.Elts {
		if pair, ok := item.(*ast.KeyValueExpr); ok {
			if key, ok := pair.Key.(*ast.Ident); ok && key.Name == name {
				return pair.Value
			}
		}
	}
	return nil
}
