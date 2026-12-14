package index

import (
	"cmp"
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"strings"

	"github.com/DmitriyVlasenko/GoGraph/internal/graph"
)

// gRPC dependency bodies are unavailable to VTA. Model just the handoff
// from RegisterService to the generated handler's first argument.
type rpcAnalysis struct {
	descriptors map[string]*rpcDescriptor
	inline      []*rpcDescriptor
	functions   map[string]rpcFunction
	wrappers    map[string]rpcWrapper
	forwarded   map[*ast.CallExpr]bool
	allowed     map[*ast.Ident]bool
}

type rpcFunction struct {
	node   graph.NodeID
	info   *types.Info
	params *types.Tuple
	body   *ast.BlockStmt
	call   *ast.CallExpr // candidate for a generated forwarding wrapper
}

type rpcWrapper struct {
	desc *rpcDescriptor
	arg  int
}

type rpcInvoke struct {
	from   graph.NodeID
	line   int32
	method *types.Func
}

type rpcServer struct {
	owner graph.NodeID
	line  int32
	typ   types.Type
	iface types.Type
}

func (d *rpcDescriptor) bind(owner graph.NodeID, line int32, t, iface types.Type) {
	d.servers = append(d.servers, rpcServer{owner: owner, line: line, typ: t, iface: iface})
}

func (r *rpcAnalysis) allow(info *types.Info, id *ast.Ident) {
	// TypesInfo.Uses also records package qualifiers; only the identifier
	// naming the descriptor, wrapper or handler is relevant.
	if info.Uses[id] != nil {
		if r.allowed == nil {
			r.allowed = make(map[*ast.Ident]bool)
		}
		r.allowed[id] = true
	}
}

func (b *builder) collectRPCFunction(id graph.NodeID, info *types.Info, fn *types.Func, body *ast.BlockStmt) {
	sig := fn.Signature()
	params := sig.Params()
	if sig.Recv() != nil || params.Len() == 0 {
		return
	}
	first, _ := params.At(0).Type().Underlying().(*types.Interface)
	callback := first != nil && first.Empty() && (params.Len() == 2 || params.Len() == 4)
	var forward *ast.CallExpr
	if params.Len() >= 2 && len(body.List) == 1 {
		if stmt, ok := body.List[0].(*ast.ExprStmt); ok {
			if call, ok := ast.Unparen(stmt.X).(*ast.CallExpr); ok && len(call.Args) == 2 {
				if sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr); ok && sel.Sel.Name == "RegisterService" {
					forward = call
				}
			}
		}
	}
	if !callback && forward == nil {
		return
	}
	if b.rpc.functions == nil {
		b.rpc.functions = make(map[string]rpcFunction)
	}
	b.rpc.functions[b.g.Node(id).QName] = rpcFunction{id, info, params, body, forward}
}

func (b *builder) prepareRPCBindings() {
	if len(b.rpc.descriptors) == 0 {
		return
	}
	for _, d := range b.rpc.descriptors {
		b.verifyRPCDispatch(d)
	}
	b.rpc.wrappers = make(map[string]rpcWrapper)
	b.rpc.forwarded = make(map[*ast.CallExpr]bool)
	for name, fn := range b.rpc.functions {
		call := fn.call
		if call == nil {
			continue
		}
		sel := ast.Unparen(call.Fun).(*ast.SelectorExpr)
		f, ok := fn.info.Uses[sel.Sel].(*types.Func)
		if !ok || f.Pkg() == nil || f.Pkg().Path() != grpcPackage {
			continue
		}
		op, ok := clientCall(f)
		if !ok || op.action != "register" {
			continue
		}
		param := func(expr ast.Expr) int {
			if id, ok := ast.Unparen(expr).(*ast.Ident); ok {
				for i := range fn.params.Len() {
					if fn.info.Uses[id] == fn.params.At(i) {
						return i
					}
				}
			}
			return -1
		}
		arg := param(call.Args[1])
		if param(sel.X) < 0 || arg < 0 {
			continue
		}
		desc := b.rpcRegistration(fn.info, call.Args[0], false)
		if desc == nil || desc.serverType == nil || !types.Identical(fn.params.At(arg).Type(), desc.serverType) {
			continue
		}
		b.rpc.wrappers[name] = rpcWrapper{desc, arg}
		b.rpc.forwarded[call] = true
	}
}

func (b *builder) verifyRPCDispatch(d *rpcDescriptor) {
	if d.serverType == nil {
		return
	}
	for i := range d.methods {
		m := &d.methods[i]
		fn, ok := b.rpc.functions[m.callback]
		if !ok {
			continue
		}
		name := m.path[strings.LastIndexByte(m.path, '/')+1:]
		perLine := map[int32]int{}
		var verified []rpcInvoke
		serverParam := func(expr ast.Expr) bool {
			id, ok := ast.Unparen(expr).(*ast.Ident)
			return ok && fn.info.Uses[id] == fn.params.At(0)
		}
		mutable := false
		ast.Inspect(fn.body, func(n ast.Node) bool {
			switch stmt := n.(type) {
			case *ast.AssignStmt:
				mutable = mutable || slices.ContainsFunc(stmt.Lhs, serverParam)
			case *ast.RangeStmt:
				mutable = mutable || serverParam(stmt.Key) || serverParam(stmt.Value)
			case *ast.UnaryExpr:
				mutable = mutable || stmt.Op == token.AND && serverParam(stmt.X)
			}
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != name {
				return true
			}
			s := fn.info.Selections[sel]
			if s == nil || s.Kind() != types.MethodVal || !types.IsInterface(s.Recv()) {
				return true
			}
			line, _ := b.lines(sel.Sel.Pos(), sel.Sel.Pos())
			perLine[line]++
			a, ok := ast.Unparen(sel.X).(*ast.TypeAssertExpr)
			if !ok || a.Type == nil || !types.Identical(fn.info.TypeOf(a.Type), d.serverType) {
				return true
			}
			if !serverParam(a.X) {
				return true
			}
			if method, ok := s.Obj().(*types.Func); ok {
				verified = append(verified, rpcInvoke{fn.node, line, method})
			}
			return true
		})
		if mutable {
			continue
		}
		for _, call := range verified {
			// The graph keys call sites by line. Do not mask another
			// interface call with the same name on that line.
			if perLine[call.line] == 1 {
				m.dispatch = append(m.dispatch, call)
			}
		}
	}
}

// rpcEscapes finds production uses outside the modeled handoff: aliases,
// edits, directly calling a handler, and taking a wrapper as a func value.
func (b *builder) rpcEscapes(names map[string]bool) map[string]bool {
	short := map[string]bool{}
	for q := range names {
		short[q[strings.LastIndexByte(q, '.')+1:]] = true
	}
	escaped := make(map[string]bool)
	for _, p := range b.pkgs {
		if p.TypesInfo == nil || isExternalTest(p) {
			continue
		}
		for id, obj := range p.TypesInfo.Uses {
			if !short[id.Name] || b.rpc.allowed[id] || obj.Pkg() == nil || obj.Parent() != obj.Pkg().Scope() {
				continue
			}
			q, _ := b.qnameOf(obj)
			if names[q] && !strings.HasSuffix(b.fset.PositionFor(id.Pos(), false).Filename, "_test.go") {
				escaped[q] = true
			}
		}
	}
	return escaped
}

func (b *builder) finishRPCBindings() int {
	descs := b.rpc.inline
	names := map[string]bool{}
	for q, d := range b.rpc.descriptors {
		names[q] = true
		descs = append(descs, d)
	}
	for _, d := range descs {
		for _, m := range d.methods {
			if m.callback != "" {
				names[m.callback] = true
			}
		}
	}
	if len(names) == 0 {
		return 0
	}
	for q := range b.rpc.wrappers {
		names[q] = true
	}
	escaped := b.rpcEscapes(names)
	uncertain := map[*rpcDescriptor]bool{}
	for q, d := range b.rpc.descriptors {
		uncertain[d] = escaped[q]
	}
	for q, w := range b.rpc.wrappers {
		if escaped[q] {
			uncertain[w.desc] = true
		}
	}
	type edge struct {
		from, to graph.NodeID
		line     int32
		flags    graph.EdgeFlag
		regOwner graph.NodeID
		regLine  int32
		ref      token.Pos
	}
	var edges []edge
	for _, d := range descs {
		if !uncertain[d] && len(d.servers) == 0 {
			continue
		}
		for _, m := range d.methods {
			if m.callback == "" || escaped[m.callback] {
				continue
			}
			if uncertain[d] || len(m.dispatch) == 0 {
				escaped[m.callback] = true
				continue
			}
			for _, invoke := range m.dispatch {
				q, _ := b.qnameOf(invoke.method)
				ifaceMethod, _ := b.g.Lookup(q)
				idx, ok := b.edgeIdx[edgeKey{invoke.from, ifaceMethod, graph.EdgeCalls, invoke.line}]
				if !ok {
					escaped[m.callback] = true
					continue
				}
				flags := b.g.Edges[idx].Flags | graph.FlagDynamic | graph.FlagRPCWiring
				for _, server := range d.servers {
					to := b.rpcTarget(server, invoke.method)
					if to == 0 {
						escaped[m.callback] = true
						break
					}
					edges = append(edges, edge{invoke.from, to, invoke.line, flags, server.owner, server.line, m.ref})
				}
			}
		}
	}
	slices.SortFunc(edges, func(a, b edge) int {
		return cmp.Or(cmp.Compare(a.from, b.from), cmp.Compare(a.line, b.line), cmp.Compare(a.to, b.to),
			cmp.Compare(a.regOwner, b.regOwner), cmp.Compare(a.regLine, b.regLine), cmp.Compare(a.ref, b.ref))
	})
	count := 0
	for _, e := range edges {
		if escaped[b.g.Node(e.from).QName] {
			continue
		}
		if b.addDynamic(e.from, e.to, e.flags, e.line) {
			count++
		}
		// Trace still sees the callback and the modeled call. An architecture
		// program instead follows where this particular receiver was wired.
		b.addEdge(e.regOwner, e.from, graph.EdgeRegisters, 0, e.regLine)
		b.addEdge(e.regOwner, e.to, graph.EdgeRegisters, 0, e.regLine)
		if s, ok := b.siteAt(e.ref); ok {
			for _, owner := range s.owners {
				if idx, ok := b.edgeIdx[edgeKey{owner, e.from, graph.EdgeReferences, s.line}]; ok {
					b.g.Edges[idx].Flags |= graph.FlagRPCWiring
				}
			}
		}
	}
	return count
}

func (b *builder) rpcTarget(server rpcServer, method *types.Func) graph.NodeID {
	if server.typ == nil || types.IsInterface(server.typ) || server.iface == nil {
		return 0
	}
	iface, ok := server.iface.Underlying().(*types.Interface)
	if !ok || !types.Implements(server.typ, iface) {
		return 0
	}
	obj, _, _ := types.LookupFieldOrMethod(server.typ, false, method.Pkg(), method.Name())
	fn, ok := obj.(*types.Func)
	if !ok || types.IsInterface(fn.Signature().Recv().Type()) {
		return 0 // a promoted interface method still has an unknown receiver
	}
	q, _ := b.qnameOf(fn)
	id, _ := b.g.Lookup(q)
	if n := b.g.Node(id); n != nil && !n.External && !n.Test {
		return id
	}
	return 0
}
