package index

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"path"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/tools/go/packages"

	"github.com/DmitriyVlasenko/GoGraph/internal/graph"
)

// builder turns type-checked packages into a graph in three passes:
//  1. package nodes, so that every module package is known;
//  2. declarations (files, types with fields and interface methods, funcs,
//     vars, consts, then methods), queuing every AST region whose uses must
//     become edges, together with the node that owns those uses;
//  3. edges: imports, embeds, and the queued uses (calls and references).
//
// implements edges are computed afterwards, in implements.go.
type builder struct {
	g    *graph.Graph
	fset *token.FileSet
	root string
	pkgs []*packages.Package

	pkgNode map[string]graph.NodeID // module package path → package node
	edgeIdx map[edgeKey]int         // dedupe key → index in g.Edges

	owner   map[*types.Var]*types.TypeName // struct field → declaring named type
	scanned map[*types.Package]bool        // packages whose scope ownerOf has scanned

	work     []pending
	embeds   []embedding
	concrete []typeDecl // module named non-interface types
	ifaces   []typeDecl // module and referenced external interfaces
	routes   routerSites
	rpc      rpcAnalysis

	views            map[*types.Package]map[string]*types.Package // see implements.go
	spans            map[string][]declSpan                        // file → declarations, see dynamic.go
	unresolved       int
	unresolvedSample []string
}

type edgeKey struct {
	from, to graph.NodeID
	kind     graph.EdgeKind
	line     int32
}

// pending is an AST region whose uses are attributed to owner.
type pending struct {
	info  *types.Info
	owner graph.NodeID
	node  ast.Node
	test  bool
}

// embedding is an embedded field or embedded interface element.
type embedding struct {
	info *types.Info
	from graph.NodeID
	expr ast.Expr
	line int32
	test bool
}

type typeDecl struct {
	id  graph.NodeID
	obj *types.TypeName
}

// srcFile is a file of the package being declared.
type srcFile struct {
	rel  string
	id   graph.NodeID
	ast  *ast.File
	test bool
}

func newBuilder(fset *token.FileSet, module, root string, pkgs []*packages.Package) *builder {
	return &builder{
		g:       graph.New(module),
		fset:    fset,
		root:    root,
		pkgs:    pkgs,
		pkgNode: map[string]graph.NodeID{},
		edgeIdx: map[edgeKey]int{},
		owner:   map[*types.Var]*types.TypeName{},
		scanned: map[*types.Package]bool{},
		views:   map[*types.Package]map[string]*types.Package{},
		spans:   map[string][]declSpan{},
	}
}

func (b *builder) extract() int {
	for _, p := range b.pkgs {
		if p.Types != nil && p.TypesInfo != nil {
			b.declarePackage(p)
		}
	}
	for _, p := range b.pkgs {
		if _, ok := b.pkgNode[p.PkgPath]; ok {
			b.declare(p)
		}
	}
	for _, p := range b.pkgs {
		if _, ok := b.pkgNode[p.PkgPath]; ok {
			b.imports(p)
		}
	}
	for _, e := range b.embeds {
		b.embed(e)
	}
	b.prepareRPCBindings()
	for _, w := range b.work {
		b.walk(w)
	}
	b.recordRouterSites()
	rpcEdges := b.finishRPCBindings()
	b.routes = routerSites{}
	b.rpc = rpcAnalysis{}
	b.work, b.embeds = nil, nil // they hold every package's types.Info
	return rpcEdges
}

// ---- pass 1: packages ------------------------------------------------------

func (b *builder) declarePackage(p *packages.Package) {
	dir := "."
	if len(p.GoFiles) > 0 {
		if rel, ok := relPath(b.root, p.GoFiles[0]); ok {
			dir = path.Dir(rel)
		}
	}
	var docText string
	for _, f := range p.Syntax {
		if f.Doc != nil {
			docText = f.Doc.Text()
			break
		}
	}
	b.pkgNode[p.PkgPath] = b.g.AddNode(graph.Node{
		Kind:     graph.KindPackage,
		Name:     p.Name,
		QName:    p.PkgPath,
		Pkg:      p.PkgPath,
		File:     dir,
		Doc:      synopsis(docText),
		Exported: true,
		Test:     isExternalTest(p),
	})
}

// ---- pass 2: declarations --------------------------------------------------

func (b *builder) declare(p *packages.Package) {
	pkgID := b.pkgNode[p.PkgPath]
	xtest := isExternalTest(p)

	var files []srcFile
	for _, f := range p.Syntax {
		abs := b.fset.PositionFor(f.Package, false).Filename
		rel, ok := relPath(b.root, abs)
		if !ok {
			continue // generated outside the module, e.g. cgo
		}
		test := xtest || strings.HasSuffix(rel, "_test.go")
		last := int32(b.fset.File(f.Pos()).LineCount())
		id := b.g.AddNode(graph.Node{
			Kind: graph.KindFile, Name: path.Base(rel), QName: "file:" + rel,
			Pkg: p.PkgPath, File: rel, Line: 1, EndLine: last, Test: test,
		})
		b.addEdge(pkgID, id, graph.EdgeContains, 0, 0)
		files = append(files, srcFile{rel: rel, id: id, ast: f, test: test})
	}
	// Non-test files first, then by name: init funcs are numbered in this
	// order, so production init.N names never shift when a test file is added.
	slices.SortFunc(files, func(a, b srcFile) int {
		if a.test != b.test {
			if a.test {
				return 1
			}
			return -1
		}
		return strings.Compare(a.rel, b.rel)
	})

	// Types first: methods and fields hang off type nodes.
	for _, f := range files {
		for _, decl := range f.ast.Decls {
			if d, ok := decl.(*ast.GenDecl); ok && d.Tok == token.TYPE {
				for _, spec := range d.Specs {
					b.declareType(p, f, d, spec.(*ast.TypeSpec))
				}
			}
		}
	}
	// Then funcs, vars and consts; init funcs are numbered in this order.
	initN := 0
	for _, f := range files {
		for _, decl := range f.ast.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil {
					b.declareFunc(p, f, d, &initN)
				}
			case *ast.GenDecl:
				if d.Tok == token.VAR || d.Tok == token.CONST {
					b.declareValues(p, f, d)
				}
			}
		}
	}
	// Then methods.
	for _, f := range files {
		for _, decl := range f.ast.Decls {
			if d, ok := decl.(*ast.FuncDecl); ok && d.Recv != nil {
				b.declareFunc(p, f, d, nil)
			}
		}
	}
}

func (b *builder) declareType(p *packages.Package, f srcFile, d *ast.GenDecl, s *ast.TypeSpec) {
	info := p.TypesInfo
	tn, _ := info.Defs[s.Name].(*types.TypeName)
	if tn == nil {
		return
	}
	if s.Name.Name == "_" {
		b.queue(info, b.pkgNode[p.PkgPath], s.Type, f.test)
		return
	}
	kind := kindOf(tn)
	doc := s.Doc
	if doc == nil && len(d.Specs) == 1 {
		doc = d.Doc
	}
	line, end := b.lines(s.Pos(), s.End())
	id := b.g.AddNode(graph.Node{
		Kind: kind, Name: tn.Name(), QName: p.PkgPath + "." + tn.Name(), Pkg: p.PkgPath,
		File: f.rel, Line: line, EndLine: end, Sig: sigOf(tn), Doc: synopsis(doc.Text()),
		Exported: tn.Exported(), Test: f.test,
	})
	b.addEdge(f.id, id, graph.EdgeContains, 0, 0)

	switch kind {
	case graph.KindInterface:
		b.ifaces = append(b.ifaces, typeDecl{id, tn})
	case graph.KindStruct, graph.KindType:
		b.concrete = append(b.concrete, typeDecl{id, tn})
	}
	if s.TypeParams != nil {
		b.queue(info, id, s.TypeParams, f.test)
	}
	if kind == graph.KindAlias {
		b.queue(info, id, s.Type, f.test)
		return
	}
	switch t := ast.Unparen(s.Type).(type) {
	case *ast.StructType:
		b.declareFields(p, f, tn, id, t)
	case *ast.InterfaceType:
		b.declareInterfaceMethods(p, f, id, t)
	default:
		b.queue(info, id, s.Type, f.test)
	}
}

// declareFields walks the struct literal and its *types.Struct in step: both
// list fields in source order, an embedded field counting as one.
func (b *builder) declareFields(p *packages.Package, f srcFile, tn *types.TypeName, typeID graph.NodeID, st *ast.StructType) {
	tst, ok := tn.Type().Underlying().(*types.Struct)
	if !ok {
		return
	}
	i := 0
	for _, field := range st.Fields.List {
		n := max(len(field.Names), 1)
		for range n {
			if i >= tst.NumFields() {
				return // type errors left the struct incomplete
			}
			v := tst.Field(i)
			i++
			b.owner[v] = tn // authoritative for the extracted universe
			if v.Name() == "_" {
				continue
			}
			line, _ := b.lines(v.Pos(), v.Pos())
			fid := b.g.AddNode(graph.Node{
				Kind: graph.KindField, Name: v.Name(), QName: p.PkgPath + "." + tn.Name() + "." + v.Name(),
				Pkg: p.PkgPath, File: f.rel, Line: line, EndLine: line, Sig: sigOf(v),
				Doc: synopsis(field.Doc.Text()), Exported: v.Exported(), Test: f.test,
			})
			b.addEdge(typeID, fid, graph.EdgeContains, 0, 0)
			if v.Embedded() {
				b.embeds = append(b.embeds, embedding{p.TypesInfo, typeID, field.Type, line, f.test})
			} else {
				b.queue(p.TypesInfo, fid, field.Type, f.test)
			}
		}
	}
}

func (b *builder) declareInterfaceMethods(p *packages.Package, f srcFile, typeID graph.NodeID, it *ast.InterfaceType) {
	info := p.TypesInfo
	for _, field := range it.Methods.List {
		if len(field.Names) == 0 {
			line, _ := b.lines(field.Pos(), field.Pos())
			b.embeds = append(b.embeds, embedding{info, typeID, field.Type, line, f.test})
			continue
		}
		for _, name := range field.Names {
			fn, _ := info.Defs[name].(*types.Func)
			if fn == nil {
				continue
			}
			q, ok := b.qnameOf(fn)
			if !ok {
				continue
			}
			line, end := b.lines(field.Pos(), field.End())
			mid := b.g.AddNode(graph.Node{
				Kind: graph.KindMethod, Name: fn.Name(), QName: q, Pkg: p.PkgPath,
				File: f.rel, Line: line, EndLine: end, Sig: sigOf(fn),
				Doc: synopsis(field.Doc.Text()), Exported: fn.Exported(), Test: f.test,
			})
			b.addEdge(typeID, mid, graph.EdgeContains, 0, 0)
			b.queue(info, mid, field.Type, f.test)
		}
	}
}

// declareFunc declares a function or method. initN is nil for methods.
func (b *builder) declareFunc(p *packages.Package, f srcFile, d *ast.FuncDecl, initN *int) {
	info := p.TypesInfo
	fn, _ := info.Defs[d.Name].(*types.Func)
	if fn == nil {
		return
	}
	owner := b.pkgNode[p.PkgPath] // blank funcs attribute their uses to the package
	if d.Name.Name != "_" {
		var q string
		if d.Recv == nil && d.Name.Name == "init" {
			q = fmt.Sprintf("%s.init.%d", p.PkgPath, *initN)
			*initN++
		} else {
			var ok bool
			if q, ok = b.qnameOf(fn); !ok {
				return
			}
		}
		kind := graph.KindFunc
		if d.Recv != nil {
			kind = graph.KindMethod
		}
		line, end := b.lines(d.Pos(), d.End())
		id := b.g.AddNode(graph.Node{
			Kind: kind, Name: fn.Name(), QName: q, Pkg: p.PkgPath,
			File: f.rel, Line: line, EndLine: end, Sig: sigOf(fn),
			Doc: synopsis(d.Doc.Text()), Exported: fn.Exported(), Test: f.test,
		})
		parent := f.id
		if d.Recv != nil {
			if tid, ok := b.receiverType(fn); ok {
				parent = tid
			}
		}
		b.addEdge(parent, id, graph.EdgeContains, 0, 0)
		owner = id
		if !f.test && d.Body != nil {
			b.routes.declareParams(id, fn.Signature().Params())
			b.declareRouteJoin(info, fn, d.Body)
			b.collectRPCFunction(id, info, fn, d.Body)
		}
	}
	b.span(f.rel, d.Pos(), d.End(), owner)
	// The receiver is not walked: a method's own receiver type is not a reference.
	b.queue(info, owner, d.Type, f.test)
	if d.Body != nil {
		b.queue(info, owner, d.Body, f.test)
	}
}

func (b *builder) receiverType(fn *types.Func) (graph.NodeID, bool) {
	t := fn.Signature().Recv().Type()
	if p, ok := t.(*types.Pointer); ok {
		t = p.Elem()
	}
	named, ok := types.Unalias(t).(*types.Named)
	if !ok {
		return 0, false
	}
	obj := named.Origin().Obj()
	return b.g.Lookup(obj.Pkg().Path() + "." + obj.Name())
}

func (b *builder) declareValues(p *packages.Package, f srcFile, d *ast.GenDecl) {
	info := p.TypesInfo
	for _, spec := range d.Specs {
		s := spec.(*ast.ValueSpec)
		doc := s.Doc
		if doc == nil && len(d.Specs) == 1 {
			doc = d.Doc
		}
		var owners []graph.NodeID
		for _, name := range s.Names {
			obj := info.Defs[name]
			if obj == nil {
				continue
			}
			q, ok := b.qnameOf(obj)
			if !ok {
				continue // blank
			}
			line, _ := b.lines(name.Pos(), name.Pos())
			_, end := b.lines(s.Pos(), s.End())
			id := b.g.AddNode(graph.Node{
				Kind: kindOf(obj), Name: obj.Name(), QName: q, Pkg: p.PkgPath,
				File: f.rel, Line: line, EndLine: end, Sig: sigOf(obj),
				Doc: synopsis(doc.Text()), Exported: obj.Exported(), Test: f.test,
			})
			b.addEdge(f.id, id, graph.EdgeContains, 0, 0)
			owners = append(owners, id)
		}
		if len(owners) == 0 { // only blank names: uses belong to the package
			owners = []graph.NodeID{b.pkgNode[p.PkgPath]}
		}
		for _, o := range owners {
			b.span(f.rel, s.Pos(), s.End(), o)
			if s.Type != nil {
				b.queue(info, o, s.Type, f.test)
			}
			for _, v := range s.Values {
				b.queue(info, o, v, f.test)
			}
		}
		if !f.test {
			for i, name := range s.Names {
				b.routes.bind(info, name, s.Values, i, len(s.Names))
				if len(s.Names) == len(s.Values) {
					b.declareRPCDescriptor(info, name, s.Values[i])
				}
			}
		}
	}
}

func (b *builder) queue(info *types.Info, owner graph.NodeID, n ast.Node, test bool) {
	b.work = append(b.work, pending{info, owner, n, test})
}

// ---- pass 3: edges ---------------------------------------------------------

// imports adds one edge per imported package, flagged test when only test
// files import it.
func (b *builder) imports(p *packages.Package) {
	from := b.pkgNode[p.PkgPath]
	onlyTest := map[graph.NodeID]bool{}
	var order []graph.NodeID
	for _, f := range p.Syntax {
		rel, ok := relPath(b.root, b.fset.PositionFor(f.Package, false).Filename)
		if !ok {
			continue
		}
		test := isExternalTest(p) || strings.HasSuffix(rel, "_test.go")
		for _, imp := range f.Imports {
			ipath, err := strconv.Unquote(imp.Path.Value)
			if err != nil || ipath == "C" {
				continue
			}
			to, ok := b.pkgNode[ipath]
			if !ok {
				name := path.Base(ipath)
				if pn := p.TypesInfo.PkgNameOf(imp); pn != nil {
					name = pn.Imported().Name()
				}
				to = b.g.AddNode(graph.Node{
					Kind: graph.KindPackage, Name: name, QName: ipath, Pkg: ipath,
					Exported: true, External: true,
				})
			} else if !test {
				if b.g.ImportSites == nil {
					b.g.ImportSites = make(map[[2]graph.NodeID]graph.ImportSite)
				}
				key := [2]graph.NodeID{from, to}
				if _, seen := b.g.ImportSites[key]; !seen {
					file, _ := b.g.Lookup("file:" + rel)
					line, _ := b.lines(imp.Pos(), imp.End())
					b.g.ImportSites[key] = graph.ImportSite{File: file, Line: line}
				}
			}
			if prev, seen := onlyTest[to]; seen {
				onlyTest[to] = prev && test
			} else {
				onlyTest[to] = test
				order = append(order, to)
			}
		}
	}
	for _, to := range order {
		b.addEdge(from, to, graph.EdgeImports, testFlag(onlyTest[to]), 0)
	}
}

func (b *builder) embed(e embedding) {
	t := e.info.TypeOf(e.expr)
	if p, ok := t.(*types.Pointer); ok {
		t = p.Elem()
	}
	var obj *types.TypeName
	switch tt := t.(type) {
	case *types.Named:
		obj = tt.Origin().Obj()
	case *types.Alias:
		obj = tt.Origin().Obj()
	}
	if obj == nil {
		return // type-set elements of constraint interfaces, unnamed types
	}
	if to, ok := b.nodeFor(obj); ok {
		b.addEdge(e.from, to, graph.EdgeEmbeds, testFlag(e.test), e.line)
	}
}

// walk records the uses inside one queued AST region: a use of a func or
// method in call position is a call; every other use is a reference.
// Conversions T(x) name a type, so they are references.
func (b *builder) walk(w pending) {
	calls := map[*ast.Ident]graph.EdgeFlag{}
	var requests map[*ast.CallExpr]requestEvidence
	if !w.test {
		requests = httpRequests(w.info, w.node)
	}
	mark := func(c *ast.CallExpr, f graph.EdgeFlag) {
		if id := calleeIdent(c.Fun); id != nil {
			if _, seen := calls[id]; !seen {
				calls[id] = f
			}
		}
	}
	ast.Inspect(w.node, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.AssignStmt:
			if !w.test {
				for i, lhs := range x.Lhs {
					id, _ := lhs.(*ast.Ident)
					b.routes.bind(w.info, id, x.Rhs, i, len(x.Lhs))
					b.routes.bindRouteString(w.info, lhs, x.Rhs, i, len(x.Lhs))
				}
			}
		case *ast.ValueSpec:
			if !w.test {
				for i, id := range x.Names {
					b.routes.bind(w.info, id, x.Values, i, len(x.Names))
					b.routes.bindRouteString(w.info, id, x.Values, i, len(x.Names))
				}
			}
		case *ast.RangeStmt:
			if !w.test && x.Tok == token.ASSIGN {
				b.routes.bindRouteString(w.info, x.Key, nil, 0, 1)
				b.routes.bindRouteString(w.info, x.Value, nil, 0, 1)
			}
		case *ast.UnaryExpr:
			if !w.test && x.Op == token.AND {
				b.routes.bindRouteString(w.info, x.X, nil, 0, 1)
			}
		case *ast.GoStmt: // visited before its CallExpr, so the flag sticks
			mark(x.Call, graph.FlagGo)
		case *ast.DeferStmt:
			mark(x.Call, graph.FlagDefer)
		case *ast.CompositeLit:
			if !w.test {
				b.recordClientLiteral(w, x)
			}
		case *ast.CallExpr:
			mark(x, 0)
			if !w.test {
				b.recordSite(w, x, requests[x])
				b.collectRouterCall(w, x)
			}
		}
		return true
	})
	ast.Inspect(w.node, func(n ast.Node) bool {
		id, ok := n.(*ast.Ident)
		if !ok {
			return true
		}
		obj := w.info.Uses[id]
		if obj == nil || obj == universeError {
			return true
		}
		to, ok := b.nodeFor(obj)
		if !ok {
			return true
		}
		kind, flags := graph.EdgeReferences, testFlag(w.test)
		if f, isCall := calls[id]; isCall {
			if _, isFunc := obj.(*types.Func); isFunc {
				kind, flags = graph.EdgeCalls, flags|f
			}
		}
		line, _ := b.lines(id.Pos(), id.Pos())
		b.addEdge(w.owner, to, kind, flags, line)
		return true
	})
}

// calleeIdent returns the identifier naming the called function, or nil when
// the callee is an expression (a func literal, an index into a slice...).
func calleeIdent(fun ast.Expr) *ast.Ident {
	for {
		switch f := fun.(type) {
		case *ast.ParenExpr:
			fun = f.X
		case *ast.IndexExpr: // explicit instantiation f[T](...)
			fun = f.X
		case *ast.IndexListExpr:
			fun = f.X
		case *ast.Ident:
			return f
		case *ast.SelectorExpr:
			return f.Sel
		default:
			return nil
		}
	}
}

// nodeFor returns the node for a used object, creating an external stub for
// objects outside the module. Module objects without a node (declared in a
// file that failed to load) are counted as unresolved.
func (b *builder) nodeFor(obj types.Object) (graph.NodeID, bool) {
	switch obj.(type) {
	case *types.PkgName, *types.Builtin, *types.Nil, *types.Label:
		return 0, false
	}
	if obj == universeError {
		return b.errorNode(), true
	}
	q, ok := b.qnameOf(obj)
	if !ok {
		return 0, false
	}
	if id, ok := b.g.Lookup(q); ok {
		return id, true
	}
	if _, inModule := b.pkgNode[obj.Pkg().Path()]; inModule {
		if len(b.unresolvedSample) < maxErrors && !slices.Contains(b.unresolvedSample, q) {
			b.unresolvedSample = append(b.unresolvedSample, q)
		}
		b.unresolved++
		return 0, false
	}
	id := b.g.AddNode(graph.Node{
		Kind: kindOf(obj), Name: obj.Name(), QName: q, Pkg: obj.Pkg().Path(),
		Sig: sigOf(obj), Exported: obj.Exported(), External: true,
	})
	switch o := obj.(type) {
	case *types.TypeName:
		if kindOf(o) == graph.KindInterface {
			b.ifaces = append(b.ifaces, typeDecl{id, o})
		}
	case *types.Func:
		// A call through io.ReadCloser lands on io.Closer.Close, an embedded
		// interface's method. Give that interface a node too, so it becomes an
		// implements target and [iface] bridging can reach implementations.
		if recv := o.Signature().Recv(); recv != nil {
			if named, ok := types.Unalias(recv.Type()).(*types.Named); ok && types.IsInterface(named) {
				b.nodeFor(named.Origin().Obj())
			}
		}
	}
	return id, true
}

// errorNode returns the node of the predeclared error interface.
func (b *builder) errorNode() graph.NodeID {
	if id, ok := b.g.Lookup("error"); ok {
		return id
	}
	return b.g.AddNode(graph.Node{
		Kind: graph.KindInterface, Name: "error", QName: "error",
		Sig: "interface{ Error() string }", Exported: true, External: true,
	})
}

func (b *builder) addEdge(from, to graph.NodeID, kind graph.EdgeKind, flags graph.EdgeFlag, line int32) {
	k := edgeKey{from, to, kind, line}
	if i, ok := b.edgeIdx[k]; ok {
		b.g.Edges[i].Flags |= flags
		return
	}
	b.edgeIdx[k] = len(b.g.Edges)
	b.g.AddEdge(graph.Edge{From: from, To: to, Kind: kind, Flags: flags, Line: line})
}

// lines returns the 1-based lines of from and to. A declaration broken by a
// syntax error may have no valid end; its end is then clamped to its start.
func (b *builder) lines(from, to token.Pos) (int32, int32) {
	start := int32(b.fset.PositionFor(from, false).Line)
	end := int32(b.fset.PositionFor(to, false).Line)
	return start, max(start, end)
}

func testFlag(test bool) graph.EdgeFlag {
	if test {
		return graph.FlagTest
	}
	return 0
}
