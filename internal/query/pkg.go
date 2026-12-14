package query

import (
	"cmp"
	"slices"
	"strings"

	"github.com/DmitriyVlasenko/GoGraph/internal/graph"
)

// Package describes one package's surface and dependencies.
type Package struct {
	ID         graph.NodeID
	Files      int
	TestFiles  int
	Imports    []Link         // with FlagTest when only tests import it
	ImportedBy []graph.NodeID // module packages importing it
	Members    []graph.NodeID // top-level declarations, sorted by name
}

// FindPackage resolves a package by display path, import path or directory.
func (e *Engine) FindPackage(p string) (graph.NodeID, bool) {
	p = strings.TrimSuffix(strings.TrimSpace(p), "/")
	if id, ok := e.byDisplay[p]; ok && e.Node(id).Kind == graph.KindPackage {
		return id, true
	}
	if id, ok := e.G.Lookup(p); ok && e.Node(id).Kind == graph.KindPackage {
		return id, true
	}
	for i := 1; i < len(e.G.Nodes); i++ {
		n := &e.G.Nodes[i]
		if n.Kind == graph.KindPackage && !n.External && !n.Test && n.File == p {
			return graph.NodeID(i), true
		}
	}
	return 0, false
}

// Package lists the members and dependencies of package id.
func (e *Engine) Package(id graph.NodeID) Package {
	r := Package{ID: id}
	for _, f := range e.children(id) {
		if e.Node(f).Kind != graph.KindFile {
			continue
		}
		if e.Node(f).Test {
			r.TestFiles++
		} else {
			r.Files++
		}
		for _, m := range e.children(f) {
			r.Members = append(r.Members, m)
		}
	}
	e.sortByName(r.Members)
	r.Imports = e.links(e.G.Out(id, graph.EdgeImports), true)
	for ed := range e.G.In(id, graph.EdgeImports) {
		r.ImportedBy = append(r.ImportedBy, ed.From)
	}
	e.sortByName(r.ImportedBy)
	return r
}

// PkgInfo is one line of the overview.
type PkgInfo struct {
	ID      graph.NodeID
	Files   int
	Symbols int
	Imports []graph.NodeID // module packages it imports
	Main    bool
}

// Hub is a symbol with a count (callers, implementations).
type Hub struct {
	ID    graph.NodeID
	Count int
}

// Overview summarizes the module.
type Overview struct {
	Packages []PkgInfo
	Files    int
	Symbols  int
	Edges    int
	Hubs     []Hub          // most-called non-test symbols, by distinct static callers
	Entries  []graph.NodeID // main funcs
	Ifaces   []Hub          // module interfaces with the most implementations
}

// Overview computes the module map.
func (e *Engine) Overview() Overview {
	var o Overview
	o.Edges = len(e.G.Edges)
	callers := map[graph.NodeID]map[graph.NodeID]bool{}
	for _, ed := range e.G.Edges {
		// [dyn] fan-in is left out: it would rank the implementations of one
		// busy interface method (every (*ssa.X).Type) above the method itself.
		if ed.Kind != graph.EdgeCalls || ed.Has(graph.FlagDynamic) || e.Node(ed.From).Test {
			continue
		}
		if callers[ed.To] == nil {
			callers[ed.To] = map[graph.NodeID]bool{}
		}
		callers[ed.To][ed.From] = true
	}
	for i := 1; i < len(e.G.Nodes); i++ {
		n := &e.G.Nodes[i]
		id := graph.NodeID(i)
		if n.External {
			continue
		}
		switch {
		case n.Kind == graph.KindPackage:
			info := PkgInfo{ID: id, Main: n.Name == "main"}
			for _, f := range e.children(id) {
				info.Files++
				info.Symbols += len(e.children(f))
			}
			for ed := range e.G.Out(id, graph.EdgeImports) {
				if !e.Node(ed.To).External && ed.Flags&graph.FlagTest == 0 {
					info.Imports = append(info.Imports, ed.To)
				}
			}
			e.sortByName(info.Imports)
			o.Packages = append(o.Packages, info)
		case n.Kind == graph.KindFile:
			o.Files++
		default:
			o.Symbols++
			if n.Kind == graph.KindFunc && n.Name == "main" && !n.Test {
				o.Entries = append(o.Entries, id)
			}
			if c := len(callers[id]); c > 1 && !n.Test {
				o.Hubs = append(o.Hubs, Hub{id, c})
			}
			if n.Kind == graph.KindInterface {
				c := 0
				for range e.G.In(id, graph.EdgeImplements) {
					c++
				}
				o.Ifaces = append(o.Ifaces, Hub{id, c})
			}
		}
	}
	slices.SortFunc(o.Packages, func(a, b PkgInfo) int { return e.compare(a.ID, b.ID) })
	e.sortByName(o.Entries)
	byCount := func(a, b Hub) int {
		if c := cmp.Compare(b.Count, a.Count); c != 0 {
			return c
		}
		return e.compare(a.ID, b.ID)
	}
	slices.SortFunc(o.Hubs, byCount)
	slices.SortFunc(o.Ifaces, byCount)
	o.Hubs = o.Hubs[:min(len(o.Hubs), 5)]
	o.Ifaces = o.Ifaces[:min(len(o.Ifaces), 5)]
	return o
}
