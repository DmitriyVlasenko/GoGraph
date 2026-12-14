package viz

import (
	"cmp"
	"path"
	"slices"
	"strings"

	"github.com/DmitriyVlasenko/GoGraph/internal/graph"
	"github.com/DmitriyVlasenko/GoGraph/internal/query"
)

// Node is a vertex of a view. ID is the identity QName: stable across
// reindexes, unlike graph.NodeID, so an open page keeps pointing at the same
// declarations after the graph is rebuilt.
type Node struct {
	ID    string `json:"id"`
	Name  string `json:"name"`           // display name
	Kind  string `json:"kind"`           // graph.Kind name
	Group string `json:"group"`          // colour group: top-level directory, or the owning package
	Size  int    `json:"size,omitempty"` // relative size: symbols (packages), members (types), 1 otherwise
	File  string `json:"file,omitempty"` // slash path relative to the module root
	Line  int32  `json:"line,omitempty"`
	Main  bool   `json:"main,omitempty"`
	Test  bool   `json:"test,omitempty"`
	Outer bool   `json:"outer,omitempty"` // in a symbol view: a neighbour from another package
}

// Link is an edge of a view. Kind is a graph.EdgeKind name, or "dispatch"
// for a possible call through an interface (query-layer bridging, [iface]):
// a guess, drawn differently from proven edges.
type Link struct {
	Source string `json:"source"`
	Target string `json:"target"`
	Kind   string `json:"kind"`
	Weight int    `json:"weight,omitempty"` // parallel edges folded into one
	Flags  string `json:"flags,omitempty"`  // graph.EdgeFlag names, e.g. "go,ptr"
}

// View is a graph to draw.
type View struct {
	View    string `json:"view"`
	Title   string `json:"title"`
	Nodes   []Node `json:"nodes"`
	Links   []Link `json:"links"`
	Omitted int    `json:"omitted"`        // nodes left out by the cap
	Note    string `json:"note,omitempty"` // reindex or type-error note
}

// maxNodes caps any view: a browser draws a few thousand points smoothly,
// and a bigger hairball is unreadable anyway.
const maxNodes = 2000

// packagesView is the galaxy: module packages sized by symbols, linked by
// imports between module packages. External packages are left out; they
// would dominate the picture.
func packagesView(e *query.Engine, limit int) View {
	v := View{View: "packages", Title: e.G.Module}
	o := e.Overview()
	pkgs := o.Packages
	if len(pkgs) > limit {
		// Keep the largest packages; the rest are counted, not drawn.
		pkgs = slices.Clone(pkgs)
		slices.SortStableFunc(pkgs, func(a, b query.PkgInfo) int { return b.Symbols - a.Symbols })
		v.Omitted = len(pkgs) - limit
		pkgs = pkgs[:limit]
	}
	in := map[graph.NodeID]bool{}
	for _, p := range pkgs {
		n := e.Node(p.ID)
		in[p.ID] = true
		v.Nodes = append(v.Nodes, Node{
			ID: n.QName, Name: e.Name(p.ID), Kind: n.Kind.String(), Group: group(e, n),
			Size: max(p.Symbols, 1), File: n.File, Main: p.Main, Test: n.Test,
		})
	}
	for _, p := range pkgs {
		for ed := range e.G.Out(p.ID, graph.EdgeImports) {
			if in[ed.To] {
				v.Links = append(v.Links, Link{Source: e.Node(p.ID).QName, Target: e.Node(ed.To).QName,
					Kind: ed.Kind.String(), Weight: 1, Flags: ed.Flags.String()})
			}
		}
	}
	sortView(&v)
	return v
}

// symbolsView shows one package's declarations and their 1-hop neighbours
// in other module packages: calls, implements and embeds (proven), contains
// (so methods and fields cluster around their type), and dispatch links from
// each interface method to its implementations (possible, [iface]).
// With refs, references between the drawn nodes are added as well.
func symbolsView(e *query.Engine, pkg graph.NodeID, refs bool, limit int) View {
	v := View{View: "symbols", Title: e.Name(pkg)}
	pkgPath := e.Node(pkg).QName
	var own []graph.NodeID
	for i := 1; i < len(e.G.Nodes); i++ {
		n := &e.G.Nodes[i]
		if n.Pkg == pkgPath && !n.External && drawable(n) {
			own = append(own, graph.NodeID(i))
		}
	}
	if len(own) > limit {
		// Over the cap, keep what carries the structure: types and funcs
		// first, then methods, then vars and consts, fields last.
		rank := map[graph.Kind]int{graph.KindInterface: 0, graph.KindStruct: 0, graph.KindType: 0, graph.KindAlias: 0,
			graph.KindFunc: 1, graph.KindMethod: 2, graph.KindVar: 3, graph.KindConst: 3, graph.KindField: 4}
		slices.SortStableFunc(own, func(a, b graph.NodeID) int { return rank[e.Node(a).Kind] - rank[e.Node(b).Kind] })
		v.Omitted = len(own) - limit
		own = own[:limit]
	}
	in := map[graph.NodeID]bool{}
	for _, id := range own {
		in[id] = true
	}

	type key struct {
		from, to graph.NodeID
		kind     string
	}
	links := map[key]*Link{}
	add := func(from, to graph.NodeID, kind string, flags graph.EdgeFlag) {
		k := key{from, to, kind}
		if l := links[k]; l != nil {
			l.Weight++
			return
		}
		links[k] = &Link{Source: e.Node(from).QName, Target: e.Node(to).QName, Kind: kind, Weight: 1, Flags: (flags &^ graph.FlagTest).String()}
	}
	outer := map[graph.NodeID]bool{}
	rejected := map[graph.NodeID]bool{} // neighbours left out by the cap, counted once each
	neighbour := func(id graph.NodeID) bool {
		n := e.Node(id)
		if in[id] || outer[id] {
			return true
		}
		if n.External || !drawable(n) {
			return false
		}
		if len(in)+len(outer) >= limit {
			if !rejected[id] {
				rejected[id] = true
				v.Omitted++
			}
			return false
		}
		outer[id] = true
		return true
	}
	for _, id := range own {
		for _, k := range []graph.EdgeKind{graph.EdgeCalls, graph.EdgeImplements, graph.EdgeEmbeds, graph.EdgeContains} {
			for ed := range e.G.Out(id, k) {
				if neighbour(ed.To) {
					add(id, ed.To, k.String(), ed.Flags)
				}
			}
			if k == graph.EdgeContains {
				continue // containers of own nodes are files and packages
			}
			for ed := range e.G.In(id, k) {
				if neighbour(ed.From) {
					add(ed.From, id, k.String(), ed.Flags)
				}
			}
		}
		if e.IsInterfaceMethod(id) {
			for _, impl := range e.Implementations(id) {
				if neighbour(impl) {
					add(id, impl, "dispatch", 0)
				}
			}
		}
	}
	if refs {
		for _, id := range own {
			for ed := range e.G.Out(id, graph.EdgeReferences) {
				if in[ed.To] || outer[ed.To] {
					add(id, ed.To, graph.EdgeReferences.String(), ed.Flags)
				}
			}
		}
	}

	members := func(id graph.NodeID) int {
		c := 0
		for range e.G.Out(id, graph.EdgeContains) {
			c++
		}
		return c
	}
	for _, set := range []struct {
		ids   []graph.NodeID
		outer bool
	}{{own, false}, {keys(outer), true}} {
		for _, id := range set.ids {
			n := e.Node(id)
			v.Nodes = append(v.Nodes, Node{
				ID: n.QName, Name: e.Name(id), Kind: n.Kind.String(), Group: e.PkgName(n.Pkg),
				Size: max(members(id), 1), File: n.File, Line: n.Line, Test: n.Test, Outer: set.outer,
			})
		}
	}
	for _, l := range links {
		v.Links = append(v.Links, *l)
	}
	sortView(&v)
	return v
}

// drawable reports whether a node belongs in a symbol view: declarations,
// not packages or files.
func drawable(n *graph.Node) bool {
	return n.Kind != graph.KindPackage && n.Kind != graph.KindFile
}

func keys(m map[graph.NodeID]bool) []graph.NodeID {
	out := make([]graph.NodeID, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// topDir is the colour group of a package: its top-level directory.
func topDir(display string) string {
	d := strings.TrimSuffix(display, "_test")
	if i := strings.IndexByte(d, '/'); i >= 0 {
		return d[:i]
	}
	return d
}

func sortView(v *View) {
	slices.SortFunc(v.Nodes, func(a, b Node) int { return cmp.Compare(a.ID, b.ID) })
	slices.SortFunc(v.Links, func(a, b Link) int {
		return cmp.Or(cmp.Compare(a.Source, b.Source), cmp.Compare(a.Target, b.Target), cmp.Compare(a.Kind, b.Kind))
	})
	if v.Nodes == nil {
		v.Nodes = []Node{}
	}
	if v.Links == nil {
		v.Links = []Link{}
	}
}

// group is the colour group of a package node: the top-level directory it
// lives in, or the module's last path element for the root package.
func group(e *query.Engine, n *graph.Node) string {
	if n.File == "" || n.File == "." {
		return path.Base(e.G.Module)
	}
	return topDir(n.File)
}
