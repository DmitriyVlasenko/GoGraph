package render

import (
	"fmt"
	"slices"
	"strings"

	"github.com/DmitriyVlasenko/GoGraph/internal/graph"
	"github.com/DmitriyVlasenko/GoGraph/internal/query"
)

// Token budgets per tool. Tests assert every golden
// output stays within its budget.
const (
	BudgetOverview   = 800
	BudgetSearch     = 500
	BudgetSymbol     = 600
	BudgetSource     = 1500 // extra, when symbol is asked for source
	BudgetTrace      = 900
	BudgetImplements = 500
	BudgetRefs       = 700
	BudgetPackage    = 900
	BudgetImpact     = 1000
	BudgetReindex    = 60
)

// Output conventions: ASCII only, two-space indentation, one fact per line,
// display names (never absolute paths). Markers in brackets follow a fact:
// [iface] possible dispatch through an interface (a site VTA did not
// resolve), [go]/[defer] call site in such a statement, [dyn] call through an
// interface or func value resolved by VTA, [test] test code,
// [ext] outside the module, [ref] a func used as a value (registered or
// passed, so called from elsewhere).

// Unresolved explains why a name did not resolve to one symbol.
func Unresolved(e *query.Engine, r query.Resolution) string {
	if len(r.Ambiguous) > 0 {
		names := make([]string, len(r.Ambiguous))
		for i, id := range r.Ambiguous {
			names[i] = e.Name(id)
		}
		more := ""
		if r.Total > len(names) {
			more = fmt.Sprintf(" (+%d more; qualify the name)", r.Total-len(names))
		}
		return fmt.Sprintf("ambiguous %q: %d matches. Pass one of: %s%s\n", r.Input, r.Total, strings.Join(names, ", "), more)
	}
	if r.Input == "" {
		return "name is empty\n"
	}
	if len(r.Suggest) == 0 {
		return fmt.Sprintf("not found: %q (try search)\n", r.Input)
	}
	names := make([]string, len(r.Suggest))
	for i, id := range r.Suggest {
		names[i] = e.Name(id)
	}
	return fmt.Sprintf("not found: %q. Did you mean: %s\n", r.Input, strings.Join(names, ", "))
}

// Search renders one page of search results.
func Search(e *query.Engine, q string, res query.SearchResult, offset int) string {
	w := NewWriter(BudgetSearch)
	if res.Total == 0 {
		w.Line("search %q: no matches", q)
		return w.String()
	}
	w.Line("search %q: %d matches", q, res.Total)
	shown := 0
	for _, id := range res.Hits {
		n := e.Node(id)
		if w.Line("%s %s  %s%s%s", n.Kind, e.Name(id), loc(n), sigSuffix(n), testMark(n)) {
			shown++
		}
	}
	if len(res.Hits) == 0 && offset > 0 {
		w.Line("(offset %d is past the last match)", offset)
	}
	// Everything not shown, whether cut by the budget or past this page.
	w.Omit(max(res.Total-offset-shown-w.Omitted(), 0))
	w.MoreHint(fmt.Sprintf("offset=%d", offset+shown))
	return w.String()
}

// Symbol renders a symbol card.
func Symbol(e *query.Engine, c query.Card) string {
	n := e.Node(c.ID)
	budget := BudgetSymbol
	if c.Source != nil {
		budget += BudgetSource
	}
	w := NewWriter(budget)
	head := fmt.Sprintf("%s %s", n.Kind, e.Name(c.ID))
	if n.Kind == graph.KindFunc || n.Kind == graph.KindMethod {
		head += n.Sig
	} else if n.Sig != "" {
		head += " " + n.Sig
	}
	w.Line("%s  %s%s", head, span(n), marks(n))
	if n.Doc != "" {
		w.Line("  %s", n.Doc)
	}
	if len(c.Fields) > 0 {
		w.Line("fields: %s", joinCap(e, c.Fields, 12, func(id graph.NodeID) string {
			f := e.Node(id)
			return strings.TrimSpace(f.Name + " " + f.Sig)
		}))
	}
	if len(c.Methods) > 0 {
		w.Line("methods: %s", joinCap(e, c.Methods, 12, func(id graph.NodeID) string {
			m := e.Node(id)
			return m.Name + m.Sig
		}))
	}
	if len(c.Embeds) > 0 {
		w.Line("embeds: %s", joinCap(e, c.Embeds, 8, nameExt(e)))
	}
	if len(c.Implements) > 0 {
		w.Line("implements: %s", joinLinks(e, c.Implements, 8, "(as *"+n.Name+")"))
	}
	if len(c.ImplementedBy) > 0 {
		w.Line("implemented by: %s", joinLinks(e, c.ImplementedBy, 8, ""))
	}
	if len(c.InterfaceOf) > 0 {
		w.Line("implements method of: %s", joinLinks(e, c.InterfaceOf, 8, ""))
	}
	switch n.Kind {
	case graph.KindFunc, graph.KindMethod:
		var via []string
		if c.DynCallers > 0 {
			via = append(via, fmt.Sprintf("+%d dynamic [dyn]", c.DynCallers))
		}
		if c.IfaceCallers > 0 {
			via = append(via, fmt.Sprintf("+%d via interface [iface]", c.IfaceCallers))
		}
		callers, callees := "", ""
		if len(via) > 0 {
			callers = " (" + strings.Join(via, ", ") + ")"
		}
		if c.DynCallees > 0 {
			callees = fmt.Sprintf(" (+%d dynamic [dyn])", c.DynCallees)
		}
		w.Line("used: %d callers%s, %d callees%s, %d other refs", c.Callers, callers, c.Callees, callees, c.Refs)
	case graph.KindPackage, graph.KindFile:
	default:
		w.Line("used: %d refs from %s", c.Refs, plural(c.RefPkgs, "pkg"))
	}
	if c.Source != nil {
		w.Line("source %s:%d-%d", n.File, c.SourceFrom, n.EndLine)
		written := 0
		for i, l := range c.Source {
			if !w.Line("%d %s", int(c.SourceFrom)+i, l) {
				break
			}
			written++
		}
		// Lines cut by the budget or by the line cap: say which, so the agent
		// can read exactly those (the file is on the source line above).
		if first := int(c.SourceFrom) + written; first <= int(n.EndLine) {
			w.Omit(int(n.EndLine) - first + 1 - w.Omitted())
			w.MoreHint(fmt.Sprintf("lines %d-%d", first, n.EndLine))
		}
	}
	return w.String()
}

// Trace renders a call tree.
func Trace(e *query.Engine, t query.Trace) string {
	w := NewWriter(BudgetTrace)
	dir := "callers"
	if t.Out {
		dir = "callees"
	}
	w.Line("%s of %s (depth %d)", dir, e.Name(t.Root.ID), t.Depth)
	w.Line("%s", e.Name(t.Root.ID))
	var walk func(s *query.Step, indent string)
	walk = func(s *query.Step, indent string) {
		for _, k := range s.Kids {
			n := e.Node(k.ID)
			where := loc(n)
			if !t.Out && len(k.Lines) > 0 {
				where = n.File + ":" + lineList(k.Lines)
			}
			m := flagMarks(k.Flags) + testMark(n)
			if k.Iface {
				m += " [iface]"
			}
			if k.Ref {
				m += " [ref]"
			}
			switch {
			case k.Self:
				m += " (recursive)"
			case k.Seen:
				m += " (repeat)"
			}
			w.Line("%s%s  %s%s", indent, e.Name(k.ID), where, m)
			walk(k, indent+"  ")
		}
		if len(s.Ext) > 0 {
			w.Line("%s[ext] %s", indent, joinCap(e, s.Ext, 8, e.Name))
		}
	}
	walk(t.Root, "  ")
	if len(t.Root.Kids) == 0 && len(t.Root.Ext) == 0 {
		w.Line("  (none)")
	}
	if t.HiddenTests > 0 {
		w.Line("(%s hidden; pass tests=true)", plural(t.HiddenTests, "test "+strings.TrimSuffix(dir, "s")))
	}
	if t.Omitted > 0 {
		w.Omit(t.Omitted)
		w.MoreHint("raise limit or lower depth")
	}
	return w.String()
}

// Implements renders implementations of an interface, or the interfaces a
// type satisfies.
func Implements(e *query.Engine, r query.Impls) string {
	w := NewWriter(BudgetImplements)
	n := e.Node(r.ID)
	if r.Interface {
		// Only module types are checked: for an external interface the count
		// is not global, and must not read as if it were.
		scope := ""
		if n.External {
			scope = " in this module"
		}
		w.Line("interface %s  %s: %s%s", e.Name(r.ID), loc(n), plural(len(r.Links), "implementation"), scope)
	} else {
		w.Line("%s %s  %s: satisfies %s", n.Kind, e.Name(r.ID), loc(n), plural(len(r.Links), "interface"))
	}
	for _, l := range r.Links {
		name, via := e.Name(l.ID), ""
		if l.Flags&graph.FlagPointer != 0 {
			// Only the pointer type implements it: *T for an implementer,
			// a note for an interface the type satisfies.
			if r.Interface {
				name = "*" + name
			} else {
				via = fmt.Sprintf(" (as *%s)", n.Name)
			}
		}
		w.Line("  %s  %s%s%s%s", name, loc(e.Node(l.ID)), testMark(e.Node(l.ID)), via, someArgs(l))
	}
	if len(r.Embeds) > 0 {
		w.Line("embeds: %s", joinCap(e, r.Embeds, 8, nameExt(e)))
	}
	if len(r.EmbeddedIn) > 0 {
		w.Line("embedded in: %s", joinCap(e, r.EmbeddedIn, 8, nameExt(e)))
	}
	return w.String()
}

// Refs renders one page of uses, grouped by file.
func Refs(e *query.Engine, id graph.NodeID, r query.Refs, offset int) string {
	w := NewWriter(BudgetRefs)
	dyn := ""
	if r.Dyn > 0 {
		dyn = fmt.Sprintf("; +%d [dyn] calls not listed (see trace)", r.Dyn)
	}
	w.Line("refs to %s: %d in %s%s", e.Name(id), r.Total, plural(r.Files, "file"), dyn)
	file := "\x00"
	shown := 0
	for _, ref := range r.Items {
		if ref.File != file {
			file = ref.File
			label := file
			if label == "" {
				label = "(package-level declarations)"
			}
			if !w.Line("%s", label) {
				break
			}
		}
		kind := ""
		if ref.Call {
			kind = " call"
		}
		text := ""
		if ref.Text != "" {
			text = ": " + ref.Text
		}
		if !w.Line("  %d %s%s%s%s%s", ref.Line, e.Name(ref.From), kind, flagMarks(ref.Flags), testMark(e.Node(ref.From)), text) {
			break
		}
		shown++
	}
	w.Omit(max(r.Total-offset-shown-w.Omitted(), 0))
	w.MoreHint(fmt.Sprintf("offset=%d", offset+shown))
	return w.String()
}

// Package renders a package's surface.
func Package(e *query.Engine, p query.Package) string {
	w := NewWriter(BudgetPackage)
	n := e.Node(p.ID)
	head := fmt.Sprintf("package %s  dir %s  %d files", e.Name(p.ID), n.File, p.Files)
	if p.TestFiles > 0 {
		head += fmt.Sprintf(" (+%d test)", p.TestFiles)
	}
	w.Line("%s%s", head, testMark(n))
	if n.Doc != "" {
		w.Line("  %s", n.Doc)
	}
	var imps, testImps []string
	for _, l := range p.Imports {
		if l.Flags&graph.FlagTest != 0 {
			testImps = append(testImps, e.Name(l.ID))
		} else {
			imps = append(imps, e.Name(l.ID))
		}
	}
	if len(testImps) > 0 {
		imps = append(imps, "(tests: "+strings.Join(testImps, " ")+")")
	}
	if len(imps) > 0 {
		w.Line("imports: %s", strings.Join(imps, " "))
	}
	if len(p.ImportedBy) > 0 {
		w.Line("imported by: %s", joinCap(e, p.ImportedBy, 15, e.Name))
	}

	groups := map[string][]string{}
	var order = []string{"interfaces", "structs", "types", "funcs", "vars", "consts", "methods", "unexported", "tests"}
	for _, id := range p.Members {
		m := e.Node(id)
		switch {
		case m.Test:
			groups["tests"] = append(groups["tests"], m.Name)
			continue
		case !m.Exported:
			groups["unexported"] = append(groups["unexported"], m.Name)
			continue
		}
		switch m.Kind {
		case graph.KindInterface:
			groups["interfaces"] = append(groups["interfaces"], m.Name+m.Sig+braced(e, id))
		case graph.KindStruct:
			groups["structs"] = append(groups["structs"], m.Name+m.Sig+braced(e, id))
		case graph.KindType, graph.KindAlias:
			groups["types"] = append(groups["types"], m.Name+" "+clip(m.Sig, 60))
		case graph.KindFunc:
			groups["funcs"] = append(groups["funcs"], m.Name+clip(m.Sig, 80))
		case graph.KindVar:
			groups["vars"] = append(groups["vars"], m.Name+" "+clip(m.Sig, 40))
		case graph.KindConst:
			groups["consts"] = append(groups["consts"], m.Name+" "+clip(m.Sig, 40))
		}
		if recv := methodList(e, id); recv != "" {
			groups["methods"] = append(groups["methods"], recv)
		}
	}
	// Each group is capped so that one huge group (go/ssa has 60 structs)
	// cannot push every later group out of the budget.
	for _, g := range order {
		items := groups[g]
		if len(items) == 0 {
			continue
		}
		if len(items) > packageGroupCap {
			items = append(items[:packageGroupCap:packageGroupCap], fmt.Sprintf("+%d more", len(items)-packageGroupCap))
		}
		sep := " "
		if g == "funcs" || g == "methods" || g == "types" || g == "vars" || g == "consts" {
			sep = "; "
		}
		w.Line("%s (%d): %s", g, len(groups[g]), strings.Join(items, sep))
	}
	w.MoreHint("use search with package")
	return w.String()
}

// Overview renders the module map.
func Overview(e *query.Engine, o query.Overview) string {
	w := NewWriter(BudgetOverview)
	w.Line("module %s: %d pkgs, %d files, %d symbols, %d edges", e.G.Module, len(o.Packages), o.Files, o.Symbols, o.Edges)
	if len(o.Entries) > 0 {
		w.Line("entry: %s", joinCap(e, o.Entries, 10, e.Name))
	}
	if len(o.Hubs) > 0 {
		var hs []string
		for _, h := range o.Hubs {
			hs = append(hs, fmt.Sprintf("%s (%d)", e.Name(h.ID), h.Count))
		}
		w.Line("most called: %s", strings.Join(hs, ", "))
	}
	if len(o.Ifaces) > 0 {
		var is []string
		for _, h := range o.Ifaces {
			is = append(is, fmt.Sprintf("%s (%d impl)", e.Name(h.ID), h.Count))
		}
		w.Line("interfaces: %s", strings.Join(is, ", "))
	}
	if len(o.Packages) > overviewMaxPackages {
		overviewByDirectory(e, w, o)
		return w.String()
	}
	w.Line("packages (files, symbols, module imports):")
	for _, p := range o.Packages {
		n := e.Node(p.ID)
		tag := ""
		if p.Main {
			tag = " [main]"
		}
		imps := ""
		if len(p.Imports) > 0 {
			imps = " -> " + joinCap(e, p.Imports, 6, e.Name)
		}
		w.Line("  %s%s%s %d, %d%s", e.Name(p.ID), tag, testMark(n), p.Files, p.Symbols, imps)
	}
	w.MoreHint("use package or search")
	return w.String()
}

// overviewMaxPackages is the most packages the overview lists one by one;
// above it, packages are summarized by top-level directory.
const overviewMaxPackages = 40

// overviewByDirectory summarizes a large module: packages and symbols per
// top-level directory, then the largest packages.
func overviewByDirectory(e *query.Engine, w *Writer, o query.Overview) {
	type group struct {
		name          string
		pkgs, symbols int
		mains, tests  int
	}
	groups := map[string]*group{}
	var order []string
	for _, p := range o.Packages {
		// Group by top-level directory: "blog" and "blog/atom" are both
		// "blog/", and an external test package joins its package.
		name := strings.TrimSuffix(e.Name(p.ID), "_test")
		if i := strings.IndexByte(name, '/'); i >= 0 {
			name = name[:i]
		}
		name += "/"
		g := groups[name]
		if g == nil {
			g = &group{name: name}
			groups[name] = g
			order = append(order, name)
		}
		g.pkgs++
		g.symbols += p.Symbols
		if p.Main {
			g.mains++
		}
		if e.Node(p.ID).Test {
			g.tests++
		}
	}
	slices.Sort(order)
	w.Line("packages by top-level directory (packages, symbols):")
	for _, name := range order {
		g := groups[name]
		extra := ""
		if g.mains > 0 {
			extra += fmt.Sprintf(", %d main", g.mains)
		}
		if g.tests > 0 {
			extra += fmt.Sprintf(", %d test-only", g.tests)
		}
		w.Line("  %s %d, %d%s", g.name, g.pkgs, g.symbols, extra)
	}
	largest := slices.Clone(o.Packages)
	slices.SortStableFunc(largest, func(a, b query.PkgInfo) int { return b.Symbols - a.Symbols })
	var top []string
	for _, p := range largest[:min(len(largest), 10)] {
		top = append(top, fmt.Sprintf("%s (%d)", e.Name(p.ID), p.Symbols))
	}
	w.Line("largest packages: %s", strings.Join(top, ", "))
	w.MoreHint("use package or search")
}

// Impact renders a blast radius.
func Impact(e *query.Engine, r query.Impact) string {
	w := NewWriter(BudgetImpact)
	w.MoreHint("lower depth, or pass fewer names")
	w.Line("impact of %s (depth %d)", joinCap(e, r.Targets, 8, e.Name), r.Depth)
	impactBody(w, e, r)
	return w.String()
}

// ImpactDiff renders the blast radius of a working tree's changes since
// base: the changed declarations, the impact of those, then what the diff
// held that maps to no declaration. The Writer drops lines from the end, so
// the impact comes before those notes. r is unused when c has no targets.
func ImpactDiff(e *query.Engine, base, commit string, c query.Changes, r query.Impact) string {
	w := NewWriter(BudgetImpact)
	w.MoreHint("lower depth, or pass names from the changed list")
	w.Line("impact of changes since %s (%s), depth %d: %s", base, commit, r.Depth, plural(c.Files, "Go file"))
	if len(c.Targets) > 0 {
		w.Line("changed (%d): %s", len(c.Targets), joinCap(e, c.Targets, 15, e.Name))
		impactBody(w, e, r)
	} else {
		w.Line("changed: no declarations")
	}
	paths := func(label string, ps []string) {
		if len(ps) > 0 {
			w.Line("%s (%d): %s", label, len(ps), joinStrings(ps, 5))
		}
	}
	paths("outside declarations", c.Outside)
	paths("deleted files", c.Deleted)
	paths("not in the graph", c.Unindexed)
	if c.Other > 0 {
		w.Line("not Go: %s", plural(c.Other, "file"))
	}
	return w.String()
}

// impactBody writes the hits, packages and tests of r.
func impactBody(w *Writer, e *query.Engine, r query.Impact) {
	hits := func(label string, hs []query.Hit) {
		if len(hs) == 0 {
			w.Line("%s: none", label)
			return
		}
		ids := make([]graph.NodeID, len(hs))
		mark := map[graph.NodeID]string{}
		for i, h := range hs {
			ids[i] = h.ID
			switch {
			case h.Iface:
				mark[h.ID] = " [iface]"
			case h.Dyn:
				mark[h.ID] = " [dyn]"
			}
		}
		w.Line("%s (%d): %s", label, len(hs), joinCap(e, ids, 30, func(id graph.NodeID) string {
			return e.Name(id) + mark[id]
		}))
	}
	hits("direct", r.Direct)
	hits("transitive", r.Transitive)
	w.Line("packages: %s", strings.Join(r.Packages, ", "))
	if len(r.Tests) > 0 {
		w.Line("tests to run (%d): %s", len(r.Tests), joinCap(e, r.Tests, 20, e.Name))
	} else {
		w.Line("tests to run: none reach it")
	}
	if len(r.TestCode) > 0 {
		w.Line("test helpers (%d): %s", len(r.TestCode), joinCap(e, r.TestCode, 10, e.Name))
	}
}

// ---- helpers ---------------------------------------------------------------

func loc(n *graph.Node) string {
	switch {
	case n.External:
		return "[ext]"
	case n.Line > 0:
		return fmt.Sprintf("%s:%d", n.File, n.Line)
	}
	return n.File
}

func span(n *graph.Node) string {
	if n.External || n.Line == 0 || n.EndLine == n.Line {
		return loc(n)
	}
	return fmt.Sprintf("%s:%d-%d", n.File, n.Line, n.EndLine)
}

func sigSuffix(n *graph.Node) string {
	if n.Sig == "" {
		return ""
	}
	return "  " + clip(n.Sig, 80)
}

func testMark(n *graph.Node) string {
	if n.Test {
		return " [test]"
	}
	return ""
}

func marks(n *graph.Node) string {
	if n.External {
		return ""
	}
	return testMark(n)
}

func flagMarks(f graph.EdgeFlag) string {
	var b strings.Builder
	for _, p := range []struct {
		f graph.EdgeFlag
		s string
	}{{graph.FlagDynamic, " [dyn]"}, {graph.FlagGo, " [go]"}, {graph.FlagDefer, " [defer]"}, {graph.FlagHeuristic, " [guess]"}} {
		if f&p.f != 0 {
			b.WriteString(p.s)
		}
	}
	return b.String()
}

func lineList(ls []int32) string {
	var parts []string
	for _, l := range ls[:min(len(ls), 3)] {
		parts = append(parts, fmt.Sprint(l))
	}
	s := strings.Join(parts, ",")
	if len(ls) > 3 {
		s += fmt.Sprintf(",+%d", len(ls)-3)
	}
	return s
}

func joinCap(e *query.Engine, ids []graph.NodeID, n int, name func(graph.NodeID) string) string {
	parts := make([]string, 0, min(len(ids), n)+1)
	for _, id := range ids[:min(len(ids), n)] {
		parts = append(parts, name(id))
	}
	if len(ids) > n {
		parts = append(parts, fmt.Sprintf("+%d more", len(ids)-n))
	}
	return strings.Join(parts, ", ")
}

// joinStrings joins the first n items and counts the rest.
func joinStrings(items []string, n int) string {
	s := strings.Join(items[:min(len(items), n)], ", ")
	if len(items) > n {
		s += fmt.Sprintf(", +%d more", len(items)-n)
	}
	return s
}

// someArgs marks an implements link of a generic type that holds only for
// some of its type arguments: Box[int] is an IntGetter, Box[string] is not.
func someArgs(l query.Link) string {
	if l.Flags&graph.FlagSomeArgs != 0 {
		return " [some type args]"
	}
	return ""
}

// joinLinks renders implements links. FlagPointer means only *T implements
// the interface: implementers are shown as *T; for the interfaces a type
// satisfies, ptrNote (e.g. "(as *Pass)") follows the interface instead.
func joinLinks(e *query.Engine, ls []query.Link, n int, ptrNote string) string {
	ids := make([]graph.NodeID, len(ls))
	ptr := map[graph.NodeID]bool{}
	some := map[graph.NodeID]string{}
	for i, l := range ls {
		ids[i] = l.ID
		some[l.ID] = someArgs(l)
		ptr[l.ID] = l.Flags&graph.FlagPointer != 0
	}
	return joinCap(e, ids, n, func(id graph.NodeID) string {
		s := e.Name(id)
		if ptr[id] && ptrNote == "" {
			s = "*" + s
		}
		if e.Node(id).External {
			s += " [ext]"
		}
		if ptr[id] && ptrNote != "" {
			s += " " + ptrNote
		}
		return s + some[id]
	})
}

// braced lists a struct's fields, or an interface's embeds and methods:
// "Circle{R}", "Named{shapes.Shape fmt.Stringer}". Struct methods are not
// repeated here; the methods line has them.
func braced(e *query.Engine, id graph.NodeID) string {
	var names []string
	c := e.Symbol(id, false)
	if e.Node(id).Kind == graph.KindInterface {
		for _, x := range c.Embeds {
			names = append(names, e.Name(x))
		}
		for _, m := range c.Methods {
			names = append(names, e.Node(m).Name)
		}
	}
	for _, f := range c.Fields {
		names = append(names, e.Node(f).Name)
	}
	if len(names) > 8 {
		names = append(names[:8], fmt.Sprintf("+%d", len(names)-8))
	}
	return "{" + strings.Join(names, " ") + "}"
}

// methodList renders the exported methods of a concrete type, grouping
// pointer-receiver methods under *T: "Circle: Area Perimeter String".
func methodList(e *query.Engine, id graph.NodeID) string {
	n := e.Node(id)
	if n.Kind != graph.KindStruct && n.Kind != graph.KindType {
		return ""
	}
	var val, ptr []string
	for _, m := range e.Symbol(id, false).Methods {
		mn := e.Node(m)
		if !mn.Exported {
			continue
		}
		if strings.Contains(mn.QName, ".(*") {
			ptr = append(ptr, mn.Name)
		} else {
			val = append(val, mn.Name)
		}
	}
	var parts []string
	if len(val) > 0 {
		parts = append(parts, n.Name+": "+strings.Join(val, " "))
	}
	if len(ptr) > 0 {
		parts = append(parts, "*"+n.Name+": "+strings.Join(ptr, " "))
	}
	return strings.Join(parts, "; ")
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

// nameExt renders a display name, marking external symbols.
func nameExt(e *query.Engine) func(graph.NodeID) string {
	return func(id graph.NodeID) string {
		if e.Node(id).External {
			return e.Name(id) + " [ext]"
		}
		return e.Name(id)
	}
}

// plural renders "1 interface", "3 interfaces".
func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}

// packageGroupCap is the most items one group of the package tool lists.
const packageGroupCap = 15
