package query

import (
	"cmp"
	"path"
	"slices"
	"strings"
	"sync"

	"gograph/internal/graph"
)

// Engine answers questions over one immutable graph. Build a new Engine
// whenever the graph is replaced: display names and lookup tables are derived
// from it once, here.
type Engine struct {
	G    *graph.Graph
	Root string // module root on disk, for source lines

	display    []string          // node ID → display name
	norm       []string          // node ID → normalized display name, see normalize
	pkgDisplay map[string]string // package import path → display path
	byDisplay  map[string]graph.NodeID
	parent     []graph.NodeID   // node ID → container (contains in-edge), 0 if none
	resolved   map[siteKey]bool // call sites with [dyn] edges, see Resolved
	rpcWired   map[siteKey]bool // program walks use the command's registrations for these sites
	src        *sourceCache
	byFile     struct { // file → declarations with a line span, built on first use (see Changes)
		once  sync.Once
		decls map[string][]graph.NodeID
	}
}

// New derives the lookup tables for g. root is the module root on disk.
func New(g *graph.Graph, root string) *Engine {
	e := &Engine{
		G:          g,
		Root:       root,
		display:    make([]string, len(g.Nodes)),
		norm:       make([]string, len(g.Nodes)),
		pkgDisplay: displayPackages(g),
		byDisplay:  make(map[string]graph.NodeID, len(g.Nodes)),
		parent:     make([]graph.NodeID, len(g.Nodes)),
		resolved:   map[siteKey]bool{},
		rpcWired:   map[siteKey]bool{},
		src:        newSourceCache(root),
	}
	for i := 1; i < len(g.Nodes); i++ {
		n := &g.Nodes[i]
		d := e.displayOf(n)
		e.display[i] = d
		e.norm[i] = normalize(d)
		e.byDisplay[d] = graph.NodeID(i)
	}
	for _, ed := range g.Edges {
		switch {
		case ed.Kind == graph.EdgeContains:
			e.parent[ed.To] = ed.From
		case ed.Kind == graph.EdgeCalls && ed.Has(graph.FlagDynamic):
			k := siteKey{ed.From, ed.Line, g.Nodes[ed.To].Name}
			e.resolved[k] = true
			if ed.Has(graph.FlagRPCWiring) {
				e.rpcWired[k] = true
			}
		}
	}
	return e
}

// displayPackages maps every package path in g to its display path
// (ARCHITECTURE.md "Qualified names", D-009): module packages relative to the
// module, the root package by the module's last path element, external
// packages in full. A module package whose short form collides with an
// external package or another module package is shown in full.
func displayPackages(g *graph.Graph) map[string]string {
	mod := g.Module
	short := func(p string) string {
		if p == mod {
			return path.Base(mod)
		}
		return strings.TrimPrefix(p, mod+"/")
	}
	external := map[string]bool{}
	var module []string
	for _, n := range g.Nodes[1:] {
		switch {
		case n.External && n.Pkg != "":
			external[n.Pkg] = true
		case n.Kind == graph.KindPackage:
			module = append(module, n.QName)
		}
	}
	uses := map[string]int{}
	for _, p := range module {
		uses[short(p)]++
	}
	out := make(map[string]string, len(module)+len(external))
	for p := range external {
		out[p] = p
	}
	for _, p := range module {
		s := short(p)
		if external[s] || uses[s] > 1 {
			s = p
		}
		out[p] = s
	}
	return out
}

func (e *Engine) displayOf(n *graph.Node) string {
	switch {
	case n.Kind == graph.KindFile:
		return strings.TrimPrefix(n.QName, "file:")
	case n.Kind == graph.KindPackage:
		return e.PkgName(n.QName)
	case n.Pkg != "" && strings.HasPrefix(n.QName, n.Pkg):
		return e.PkgName(n.Pkg) + n.QName[len(n.Pkg):]
	}
	return n.QName // e.g. "error"
}

// Name returns the display name of a node, e.g. "shapes.(*Square).Area".
func (e *Engine) Name(id graph.NodeID) string { return e.display[id] }

// PkgName returns the display path of a package, e.g. "shapes".
func (e *Engine) PkgName(path string) string {
	if d, ok := e.pkgDisplay[path]; ok {
		return d
	}
	return path
}

// Node returns the node with the given ID.
func (e *Engine) Node(id graph.NodeID) *graph.Node { return e.G.Node(id) }

// Parent returns the container of id (type of a method or field, file of a
// declaration, package of a file), or 0.
func (e *Engine) Parent(id graph.NodeID) graph.NodeID { return e.parent[id] }

// children returns the IDs id contains, sorted by display name.
func (e *Engine) children(id graph.NodeID) []graph.NodeID {
	var out []graph.NodeID
	for ed := range e.G.Out(id, graph.EdgeContains) {
		out = append(out, ed.To)
	}
	e.sortByName(out)
	return out
}

// sortByName orders IDs deterministically: module before external, non-test
// before test, then by display name.
func (e *Engine) sortByName(ids []graph.NodeID) {
	slices.SortFunc(ids, func(a, b graph.NodeID) int { return e.compare(a, b) })
}

func (e *Engine) compare(a, b graph.NodeID) int {
	na, nb := e.Node(a), e.Node(b)
	if na.External != nb.External {
		return boolCmp(na.External, nb.External)
	}
	if na.Test != nb.Test {
		return boolCmp(na.Test, nb.Test)
	}
	return cmp.Compare(e.display[a], e.display[b])
}

func boolCmp(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	}
	return -1
}

// normalize drops pointer-receiver punctuation so that "Square.Area",
// "shapes.Square.Area" and "shapes.(*Square).Area" compare equal.
func normalize(s string) string {
	s = strings.ReplaceAll(s, "(*", "")
	return strings.ReplaceAll(s, ").", ".")
}

// isSymbol reports whether n is a declaration (not a package or file).
func isSymbol(n *graph.Node) bool {
	return n.Kind != graph.KindPackage && n.Kind != graph.KindFile
}
