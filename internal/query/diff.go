package query

import (
	"fmt"
	"strings"

	"github.com/DmitriyVlasenko/GoGraph/internal/gitdiff"
	"github.com/DmitriyVlasenko/GoGraph/internal/graph"
)

// Changes is a diff mapped onto the graph's declarations, for impact diff=.
type Changes struct {
	Targets   []graph.NodeID // changed declarations, innermost; a member of a changed type is folded into the type
	Files     int            // changed Go files the graph has
	Outside   []string       // "file:line" of hunks that touch no declaration: imports, comments, removed declarations
	Deleted   []string       // removed Go files
	Unindexed []string       // changed Go files the graph does not have: another module, or excluded by build tags
	Other     int            // changed files that are not Go
}

// Changes maps changed lines onto the innermost declaration that spans
// them: a field before its struct, an interface method before its
// interface. Line numbers are the new side's, so the graph must be built
// from the same working tree. A deletion changes the declaration spanning
// the lines on both sides of it; a deletion between declarations, like any
// hunk that touches none, is listed in Outside. Untracked files count as
// wholly new.
func (e *Engine) Changes(files []gitdiff.File) Changes {
	var c Changes
	changed := map[graph.NodeID]bool{}
	for _, f := range files {
		switch {
		case !strings.HasSuffix(f.Path, ".go"):
			c.Other++
			continue
		case f.Deleted:
			c.Deleted = append(c.Deleted, f.Path)
			continue
		}
		fid, ok := e.G.Lookup("file:" + f.Path)
		if !ok {
			c.Unindexed = append(c.Unindexed, f.Path)
			continue
		}
		hunks := f.Hunks
		if f.New {
			hunks = []gitdiff.Hunk{{Start: 1, Count: max(int(e.Node(fid).EndLine), 1)}}
		}
		if len(hunks) == 0 {
			continue // a mode change
		}
		c.Files++
		decls := e.declsIn(f.Path)
		for _, h := range hunks {
			hit := false
			mark := func(from, to int) {
				if d := e.innermost(decls, from, to); d != 0 {
					changed[d] = true
					hit = true
				}
			}
			if h.Count == 0 {
				mark(h.Start, h.Start+1)
			}
			for l := h.Start; l < h.Start+h.Count; l++ {
				mark(l, l)
			}
			if !hit {
				c.Outside = append(c.Outside, fmt.Sprintf("%s:%d", f.Path, h.Start))
			}
		}
	}
	for id := range changed {
		folded := false
		for p := e.parent[id]; p != 0 && !folded; p = e.parent[p] {
			folded = changed[p]
		}
		if !folded {
			c.Targets = append(c.Targets, id)
		}
	}
	e.sortByName(c.Targets)
	return c
}

// innermost returns the declaration among decls with the smallest span
// covering lines from..to, or 0. Of two with the same span (a one-line
// struct and its field), the container wins: it covers the other.
func (e *Engine) innermost(decls []graph.NodeID, from, to int) graph.NodeID {
	var best graph.NodeID
	bestSpan := 0
	for _, id := range decls {
		n := e.Node(id)
		end := max(n.EndLine, n.Line)
		if int(n.Line) > from || to > int(end) {
			continue
		}
		span := int(end - n.Line)
		switch {
		case best == 0, span < bestSpan, span == bestSpan && e.parent[best] == id:
			best, bestSpan = id, span
		}
	}
	return best
}

// declsIn returns the module declarations in file that have a line span.
func (e *Engine) declsIn(file string) []graph.NodeID {
	e.byFile.once.Do(func() {
		m := map[string][]graph.NodeID{}
		for i := 1; i < len(e.G.Nodes); i++ {
			n := &e.G.Nodes[i]
			if n.External || n.File == "" || n.Line == 0 || n.Kind == graph.KindPackage || n.Kind == graph.KindFile {
				continue
			}
			m[n.File] = append(m[n.File], graph.NodeID(i))
		}
		e.byFile.decls = m
	})
	return e.byFile.decls[file]
}
