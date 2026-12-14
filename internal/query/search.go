package query

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/DmitriyVlasenko/GoGraph/internal/graph"
)

// SearchOpts filters a search. Query is required; the rest are optional.
type SearchOpts struct {
	Query   string
	Kind    string // a graph.Kind name, e.g. "interface"
	Package string // display or import path prefix, e.g. "shapes"
	Limit   int
	Offset  int
}

// SearchResult is one page of matches, best first.
type SearchResult struct {
	Hits  []graph.NodeID
	Total int
}

// Match ranks, best first. Case matters only as a tie-breaker between
// otherwise equal matches: "Load" ranks LoadMode (prefix, same case) above
// load (exact, other case), since Go case also means exported.
const (
	rankExact = iota
	rankPrefixCase
	rankExactFold
	rankPrefix
	rankCamel
	rankSubstring
	rankQualified
)

// Search finds module declarations by name. Packages are only returned when
// Kind is "package"; files and external symbols never are.
func (e *Engine) Search(o SearchOpts) (SearchResult, error) {
	q := strings.TrimSpace(o.Query)
	if q == "" {
		return SearchResult{}, fmt.Errorf("query is empty")
	}
	var kind graph.Kind
	if o.Kind != "" {
		var ok bool
		if kind, ok = parseKind(o.Kind); !ok {
			return SearchResult{}, fmt.Errorf("unknown kind %q (one of: %s)", o.Kind, kindList())
		}
	}
	ql, qn := strings.ToLower(q), strings.ToLower(normalize(q))
	type hit struct {
		id   graph.NodeID
		rank int
	}
	var hits []hit
	for i := 1; i < len(e.G.Nodes); i++ {
		n := &e.G.Nodes[i]
		id := graph.NodeID(i)
		if n.External || n.Kind == graph.KindFile {
			continue
		}
		if (kind == 0 && n.Kind == graph.KindPackage) || (kind != 0 && n.Kind != kind) {
			continue
		}
		if o.Package != "" && !e.inPackage(n, o.Package) {
			continue
		}
		if r, ok := rank(n.Name, q, ql, strings.ToLower(e.norm[i]), qn); ok {
			hits = append(hits, hit{id, r})
		}
	}
	slices.SortFunc(hits, func(a, b hit) int {
		if c := cmp.Compare(a.rank, b.rank); c != 0 {
			return c
		}
		na, nb := e.Node(a.id), e.Node(b.id)
		if c := boolCmp(na.Test, nb.Test); c != 0 {
			return c
		}
		if c := boolCmp(!na.Exported, !nb.Exported); c != 0 {
			return c
		}
		if c := cmp.Compare(len(e.display[a.id]), len(e.display[b.id])); c != 0 {
			return c
		}
		return cmp.Compare(e.display[a.id], e.display[b.id])
	})
	res := SearchResult{Total: len(hits)}
	for _, h := range page(hits, o.Offset, o.Limit, 20) {
		res.Hits = append(res.Hits, h.id)
	}
	return res, nil
}

// rank scores name against q (ql: q lower-cased). Smart case, as in
// ripgrep: an all-lowercase query ignores case entirely; a query with an
// upper-case letter prefers names in the same case.
func rank(name, q, ql, display, qn string) (int, bool) {
	nl := strings.ToLower(name)
	cased := name
	if q == ql {
		cased = nl
	}
	switch {
	case cased == q:
		return rankExact, true
	case strings.HasPrefix(cased, q):
		return rankPrefixCase, true
	case nl == ql:
		return rankExactFold, true
	case strings.HasPrefix(nl, ql):
		return rankPrefix, true
	case camelMatch(name, ql):
		return rankCamel, true
	case strings.Contains(nl, ql):
		return rankSubstring, true
	case strings.Contains(display, qn):
		return rankQualified, true
	}
	return 0, false
}

// camelMatch reports whether ql (lower case, at least 2 runes) matches the
// initials of name's camel-case words: "nr" matches "NewReader".
func camelMatch(name, ql string) bool {
	if len(ql) < 2 {
		return false
	}
	var initials []rune
	for i, r := range name {
		if i == 0 || unicode.IsUpper(r) {
			initials = append(initials, unicode.ToLower(r))
		}
	}
	return strings.HasPrefix(string(initials), ql)
}

func (e *Engine) inPackage(n *graph.Node, pkg string) bool {
	p := strings.TrimSuffix(pkg, "/")
	d := e.PkgName(n.Pkg)
	return d == p || strings.HasPrefix(d, p+"/") || n.Pkg == p || strings.HasPrefix(n.Pkg, p+"/")
}

func parseKind(s string) (graph.Kind, bool) {
	for k := graph.KindPackage; k <= graph.KindConst; k++ {
		if k.String() == strings.ToLower(s) && k != graph.KindFile {
			return k, true
		}
	}
	return 0, false
}

func kindList() string {
	var names []string
	for k := graph.KindPackage; k <= graph.KindConst; k++ {
		if k != graph.KindFile {
			names = append(names, k.String())
		}
	}
	return strings.Join(names, ", ")
}

// page returns items[offset:offset+limit], with limit defaulting to def.
func page[T any](items []T, offset, limit, def int) []T {
	if limit <= 0 {
		limit = def
	}
	offset = max(offset, 0)
	if offset >= len(items) {
		return nil
	}
	return items[offset:min(len(items), offset+limit)]
}
