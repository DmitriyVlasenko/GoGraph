package index

import (
	"cmp"
	"fmt"
	"go/token"
	"go/types"
	"runtime"
	"slices"
	"strings"
	"sync"

	"golang.org/x/tools/go/callgraph"
	"golang.org/x/tools/go/callgraph/vta"
	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/ssa"
	"golang.org/x/tools/go/ssa/ssautil"

	"github.com/DmitriyVlasenko/GoGraph/internal/graph"
)

// Dynamic calls. A call through an interface or a func value
// has no static target, so the AST pass records it only as a call of the
// interface method (or not at all, for a func value). Here the whole module
// is built in SSA form and VTA (Variable Type Analysis) works out which
// concrete functions can flow to each such call site. Every target it finds
// becomes a calls edge with FlagDynamic.
//
// What is built: every loaded variant of every module package (plain, test
// variant, external test, and variants recompiled for another package's
// tests), so that flows from main packages and from tests are both seen.
// Dependencies are created from their type information only: they have no
// bodies, so flows through them are not seen. Each variant maps onto the same
// graph nodes, because nodes are keyed by QName.
//
// Callers are found by source position, not by SSA function: the innermost
// declaration whose span contains the call site. This folds closures into the
// enclosing declaration, maps generic instances onto their origin, and puts
// calls made while initializing a package-level var on that var, exactly as
// the AST pass attributes uses. Targets are mapped by their declared object;
// anonymous targets (closures) are dropped.
//
// Calls through a type parameter (x.Area() with x of type S, S constrained by
// Shape) are static inside each instantiation. They are kept too, as dynamic
// edges from the generic declaration to each instantiation's method: like an
// interface call, the target depends on the value's type.

// declSpan is the byte range of a declaration in its file, for mapping call
// sites to their enclosing declaration.
type declSpan struct {
	from, to int
	id       graph.NodeID
}

// span records that the declaration id occupies [from, to) of file rel.
func (b *builder) span(rel string, from, to token.Pos, id graph.NodeID) {
	f, t := b.fset.PositionFor(from, false), b.fset.PositionFor(to, false)
	if f.Filename == "" || t.Filename != f.Filename {
		return
	}
	b.spans[rel] = append(b.spans[rel], declSpan{f.Offset, t.Offset, id})
}

// site is the module position of a call site: its declaration(s), file and line.
type site struct {
	owners []graph.NodeID
	rel    string
	line   int32
}

// siteAt maps pos to the declarations containing it. Declarations are
// top-level, so spans never nest; several owners share one span only when one
// var spec declares several names (var a, b = f()).
func (b *builder) siteAt(pos token.Pos) (site, bool) {
	if !pos.IsValid() {
		return site{}, false
	}
	p := b.fset.PositionFor(pos, false)
	rel, ok := relPath(b.root, p.Filename)
	if !ok {
		return site{}, false
	}
	s := site{rel: rel, line: int32(p.Line)}
	for _, sp := range b.spans[rel] {
		if sp.from <= p.Offset && p.Offset < sp.to {
			s.owners = append(s.owners, sp.id)
		}
	}
	return s, len(s.owners) > 0
}

// DynamicStats counts dynamic edges and reports a skipped SSA/VTA pass.
type DynamicStats struct {
	Edges int    // dynamic calls edges added
	Err   string // why SSA/VTA was skipped; the remaining graph is kept
}

// dynEdge is a resolved dynamic call before it is added to the graph.
type dynEdge struct {
	from   graph.NodeID
	target *types.Func
	qname  string
	flags  graph.EdgeFlag
	line   int32
}

// dynamic runs SSA + VTA over all loaded variants and adds dynamic calls
// edges. A panic anywhere in the pass (SSA on unusual code) is reported, not
// fatal: no dynamic edge is added, and the query layer falls back to [iface]
// bridging.
func (b *builder) dynamic(all []*packages.Package) (st DynamicStats) {
	defer func() {
		if r := recover(); r != nil {
			st = DynamicStats{Err: fmt.Sprintf("SSA/VTA calls skipped: %v", r)}
		}
	}()
	prog := b.ssaProgram(all)
	if err := buildAll(prog); err != nil {
		return DynamicStats{Err: "SSA/VTA calls skipped: " + err.Error()}
	}
	// SSA has dropped its own references to the type info; drop ours too,
	// so that VTA does not run with every package's types.Info still live.
	// Extraction is done, and nothing after this pass reads them.
	for _, p := range all {
		p.TypesInfo = nil
	}
	cg := vta.CallGraph(ssautil.AllFunctions(prog), nil)
	edges := b.dynamicEdges(cg)
	// Map iteration made the order random; sort before adding, so that new
	// external stubs get the same IDs on every build.
	slices.SortFunc(edges, func(x, y dynEdge) int {
		return cmp.Or(cmp.Compare(x.qname, y.qname), cmp.Compare(x.from, y.from),
			cmp.Compare(x.line, y.line), cmp.Compare(x.flags, y.flags))
	})
	for _, e := range edges {
		to, ok := b.dynTargetNode(e.target, e.qname)
		if ok && b.addDynamic(e.from, to, e.flags, e.line) {
			st.Edges++
		}
	}
	return st
}

// ssaProgram creates an SSA program: module packages from source (unless
// they failed to type-check), everything they import from type information.
func (b *builder) ssaProgram(all []*packages.Package) *ssa.Program {
	prog := ssa.NewProgram(b.fset, ssa.InstantiateGenerics)
	created := map[*types.Package]bool{}
	var roots []*types.Package
	for _, p := range all {
		if p.Types == nil || isTestMain(p) || created[p.Types] {
			continue
		}
		created[p.Types] = true
		roots = append(roots, p.Types)
		plain := p.ForTest == "" // test variants share the plain package's path
		if p.IllTyped || p.TypesInfo == nil {
			prog.CreatePackage(p.Types, nil, nil, plain)
		} else {
			prog.CreatePackage(p.Types, p.Syntax, p.TypesInfo, plain)
		}
	}
	var deps func(*types.Package)
	deps = func(t *types.Package) {
		for _, imp := range t.Imports() {
			if !created[imp] {
				created[imp] = true
				prog.CreatePackage(imp, nil, nil, true)
				deps(imp)
			}
		}
	}
	for _, t := range roots {
		deps(t)
	}
	return prog
}

// buildAll builds every package of prog in parallel, like Program.Build, but
// turns a panic in any of them into an error instead of a crash.
func buildAll(prog *ssa.Program) error {
	var (
		wg    sync.WaitGroup
		mu    sync.Mutex
		first error
		sem   = make(chan struct{}, runtime.GOMAXPROCS(0))
	)
	for _, p := range prog.AllPackages() {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() {
				if r := recover(); r != nil {
					mu.Lock()
					if first == nil {
						first = fmt.Errorf("ssa build of %s: %v", p.Pkg.Path(), r)
					}
					mu.Unlock()
				}
				<-sem
				wg.Done()
			}()
			p.Build()
		}()
	}
	wg.Wait()
	return first
}

// dynamicEdges collects the resolved dynamic call sites of module code.
func (b *builder) dynamicEdges(cg *callgraph.Graph) []dynEdge {
	var out []dynEdge
	for fn, n := range cg.Nodes {
		if fn == nil || !fromSource(fn) {
			continue
		}
		instance := isInstance(fn)
		for _, e := range n.Out {
			if e.Site == nil {
				continue
			}
			if callee := e.Site.Common().StaticCallee(); callee != nil {
				// Static calls are the AST pass's, except a method call
				// through a type parameter, which only an instance resolves.
				if !instance || callee.Signature.Recv() == nil {
					continue
				}
			}
			s, ok := b.siteAt(e.Site.Pos())
			if !ok {
				continue
			}
			flags := graph.FlagDynamic | testFlag(strings.HasSuffix(s.rel, "_test.go"))
			switch e.Site.(type) {
			case *ssa.Go:
				flags |= graph.FlagGo
			case *ssa.Defer:
				flags |= graph.FlagDefer
			}
			for _, t := range b.dynTargets(cg, e.Callee.Func, 0) {
				for _, o := range s.owners {
					out = append(out, dynEdge{o, t.obj, t.qname, flags, s.line})
				}
			}
		}
	}
	return out
}

// fromSource reports whether fn's call sites are module source: a declared
// function, a closure, a generic instance, a range-over-func body, or the
// package initializer (var initializers). Wrappers have no syntax; their
// calls are followed from the call site that reaches them (dynTargets).
func fromSource(fn *ssa.Function) bool {
	return fn.Synthetic == "" || fn.Syntax() != nil || fn.Synthetic == "package initializer"
}

// isInstance reports whether fn is, or is nested in, an instantiation of a
// generic function.
func isInstance(fn *ssa.Function) bool {
	for fn.Parent() != nil {
		fn = fn.Parent()
	}
	return fn.Origin() != nil
}

type dynTarget struct {
	obj   *types.Func
	qname string
}

// dynTargets maps a callee to the declarations it stands for. Closures are
// anonymous and dropped. A wrapper (a promoted method, a bound method value
// such as s.Area, a method expression) is looked through to what it calls, so
// a method value of an interface reaches the concrete methods VTA found for
// it; a wrapper calling nothing resolvable stands for its declared method.
func (b *builder) dynTargets(cg *callgraph.Graph, fn *ssa.Function, depth int) []dynTarget {
	if fn.Parent() != nil {
		return nil
	}
	if fn.Synthetic != "" && fn.Syntax() == nil && depth < 3 {
		if n := cg.Nodes[fn]; n != nil {
			var out []dynTarget
			for _, e := range n.Out {
				out = append(out, b.dynTargets(cg, e.Callee.Func, depth+1)...)
			}
			if len(out) > 0 {
				return out
			}
		}
	}
	obj, _ := fn.Object().(*types.Func)
	if obj == nil {
		return nil
	}
	q, ok := b.qnameOf(obj)
	if !ok {
		return nil // init funcs, methods of local types
	}
	return []dynTarget{{obj, q}}
}

// dynTargetNode returns the node of a dynamic call target. A module
// declaration without a node (in a file that failed to load) is skipped; an
// external one gets a stub, as for static calls.
func (b *builder) dynTargetNode(obj *types.Func, q string) (graph.NodeID, bool) {
	if id, ok := b.g.Lookup(q); ok {
		return id, true
	}
	if _, inModule := b.pkgNode[obj.Pkg().Path()]; inModule {
		return 0, false
	}
	return b.nodeFor(obj)
}

// addDynamic adds a dynamic calls edge. An existing static edge with the same
// key is a proven fact and is left as it is, never re-flagged dynamic.
func (b *builder) addDynamic(from, to graph.NodeID, flags graph.EdgeFlag, line int32) bool {
	k := edgeKey{from, to, graph.EdgeCalls, line}
	if i, ok := b.edgeIdx[k]; ok {
		if b.g.Edges[i].Has(graph.FlagDynamic) {
			b.g.Edges[i].Flags |= flags
		}
		return false
	}
	b.edgeIdx[k] = len(b.g.Edges)
	b.g.AddEdge(graph.Edge{From: from, To: to, Kind: graph.EdgeCalls, Flags: flags, Line: line})
	return true
}
