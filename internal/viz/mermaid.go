package viz

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Diagram projects a named Architecture view without a browser, for
// export: overview (the default), flow, services or detailed. Detailed
// can draw up to the viewer's card cap, which is a lot for a static
// diagram; the caption counts what it leaves out. A non-empty message replaces
// the board when the index is unavailable or the view, route or focus is
// invalid, unknown or ambiguous. possible adds the links the board hides by
// default: dynamic dispatch and unresolved interface calls.
func (s *Server) Diagram(ctx context.Context, in SnapshotInput, possible bool) (Architecture, string) {
	if in.View == "" {
		in.View = "overview"
	}
	if in.View != "overview" && in.View != "flow" && in.View != "services" && in.View != "detailed" {
		return Architecture{}, "Choose view overview, flow, services or detailed."
	}
	e, note, err := s.use.Engine(ctx, false)
	if err != nil {
		return Architecture{}, "Index unavailable: " + err.Error()
	}
	return s.named(e, note, in, possible)
}

// Mermaid renders a board as a Mermaid flowchart and a caption for the
// text around it. Links without a mark are proven by the type checker and
// drawn solid. A marked link or card is only possible: it is dashed and its
// label says why, because a dash alone is easy to miss. Cards are coloured
// by what they are; arrows carry dark slate edge-label badges with padded
// 12px text so they read cleanly on both light and dark themes. Mermaid
// comments do not render, so the caption carries the legend and every
// omission.
func Mermaid(a Architecture) (chart, caption string) {
	var c strings.Builder
	dir := "LR"
	if a.Mode == "flow" {
		dir = "TD"
	}
	c.WriteString("---\nconfig:\n  theme: base\n  themeVariables:\n    edgeLabelBackground: \"#1e293b\"\n    lineColor: \"#64748b\"\n    textColor: \"#e2e8f0\"\n---\n")
	fmt.Fprintf(&c, "flowchart %s\n", dir)
	ids := make(map[string]string, len(a.Nodes))
	marks := map[string]bool{}
	classes := map[string][]string{}
	var possible []string
	for i, n := range a.Nodes {
		id := fmt.Sprintf("n%d", i)
		ids[n.ID] = id
		if loc := evidenceComment(n.Evidence, n.More); loc != "" {
			fmt.Fprintf(&c, "  %%%% %s\n", loc)
		}
		label := mermaidText(n.Name)
		detail := n.Detail
		if strings.EqualFold(detail, n.Kind) {
			detail = ""
		}
		if n.Mark != "" {
			detail = strings.TrimSpace(detail + " " + markText(n.Mark))
			possible = append(possible, id)
			marks[n.Mark] = true
		}
		if detail != "" {
			label += "<br/>" + mermaidText(detail)
		}
		look := lookOf(n.Kind)
		if look.class == "code" && n.Routes > 0 {
			look.class = "route" // the code where requests enter
		}
		classes[look.class] = append(classes[look.class], id)
		fmt.Fprintf(&c, "  %s%s\"%s\"%s\n", id, look.open, label, look.end)
	}
	proven := map[[3]string]bool{}
	for _, l := range a.Links {
		if l.Mark == "" {
			proven[[3]string{l.Source, l.Target, l.Label}] = true
		}
	}
	skipped, merged, drawn, bare := 0, 0, 0, false
	var faint []string // linkStyle counts the links drawn, from 0
	for _, l := range a.Links {
		from, to := ids[l.Source], ids[l.Target]
		if from == "" || to == "" {
			// Mermaid would draw an undeclared endpoint as a new box
			// labelled with its raw ID.
			skipped++
			continue
		}
		if l.Mark != "" && proven[[3]string{l.Source, l.Target, l.Label}] {
			merged++
			continue
		}
		label, arrow := l.Label, "-->"
		if l.Mark == "" && label == "calls" {
			// The most common link; the caption says what a bare arrow is.
			label, bare = "", true
		}
		if l.Mark != "" {
			label, arrow = strings.TrimSpace(label+" "+markText(l.Mark)), "-.->"
			marks[l.Mark] = true
			faint = append(faint, strconv.Itoa(drawn))
		}
		drawn++
		if loc := evidenceComment(l.Evidence, l.More); loc != "" {
			fmt.Fprintf(&c, "  %%%% %s\n", loc)
		}
		if label == "" {
			fmt.Fprintf(&c, "  %s %s %s\n", from, arrow, to)
		} else {
			fmt.Fprintf(&c, "  %s %s|\"#160;%s#160;\"| %s\n", from, arrow, mermaidText(label), to)
		}
	}
	for _, p := range palette {
		if members := classes[p.class]; len(members) > 0 {
			fmt.Fprintf(&c, "  classDef %s %s\n", p.class, p.style)
			fmt.Fprintf(&c, "  class %s %s\n", strings.Join(members, ","), p.class)
		}
	}
	if len(possible) > 0 {
		c.WriteString("  classDef possible stroke-dasharray: 5 4\n")
		fmt.Fprintf(&c, "  class %s possible\n", strings.Join(possible, ","))
	}
	if drawn > 0 {
		c.WriteString("  linkStyle default stroke:#64748b,stroke-width:1.5px,color:#e2e8f0,font-size:12px\n")
	}
	if len(faint) > 0 {
		fmt.Fprintf(&c, "  linkStyle %s stroke:#94a3b8,stroke-width:1.5px,color:#94a3b8,font-size:12px\n", strings.Join(faint, ","))
	}
	return c.String(), describe(a, skipped, merged, marks, bare)
}

// legend explains each mark a diagram can carry, in a fixed order.
var legend = []struct{ mark, text string }{
	{"dyn", "[dyn] is a call through an interface or func value, resolved by data-flow analysis"},
	{"iface", "[iface] is a call through an interface that the analysis could not resolve"},
	{"inferred", "[possible HTTP match] is an outgoing request matched to a route by method and path"},
}

// describe states the legend for the marks drawn and what the board left
// out. bare says whether some arrows were drawn without a label.
func describe(a Architecture, skipped, merged int, marks map[string]bool, bare bool) string {
	var s []string
	if len(marks) == 0 {
		s = append(s, "Every arrow is proven by the Go type checker.")
	} else {
		var why, other []string
		for _, l := range legend {
			if marks[l.mark] {
				why = append(why, l.text)
			}
		}
		for m := range marks {
			if !slices.ContainsFunc(legend, func(l struct{ mark, text string }) bool { return l.mark == m }) {
				other = append(other, markText(m)+" is possible")
			}
		}
		slices.Sort(other)
		why = append(why, other...)
		s = append(s, "Solid arrows are proven by the Go type checker. Dashed ones are possible: "+strings.Join(why, "; ")+".")
	}
	if bare {
		s = append(s, "Unlabelled arrows are calls.")
	}
	if a.Dependencies > 0 {
		s = append(s, "A technology box groups every client of that technology; it does not show that they share one instance.")
	}
	var left []string
	add := func(n int, one, many string) {
		switch {
		case n == 1:
			left = append(left, "1 "+one)
		case n > 1:
			left = append(left, fmt.Sprintf("%d %s", n, many))
		}
	}
	add(a.Omitted, "card", "cards")
	add(a.MoreLinks+skipped, "link", "links")
	add(a.Filtered, "card outside the focus", "cards outside the focus")
	add(a.Possible, "possible link", "possible links")
	add(a.Hidden, "call cut to keep the flow short", "calls cut to keep the flow short")
	add(a.Startup, "startup symbol", "startup symbols")
	if len(left) > 0 {
		s = append(s, "Not shown: "+strings.Join(left, ", ")+".")
	}
	if merged == 1 {
		s = append(s, "1 possible link repeats a proven arrow and is not drawn.")
	} else if merged > 1 {
		s = append(s, fmt.Sprintf("%d possible links repeat a proven arrow and are not drawn.", merged))
	}
	if a.Collapsed > 0 {
		s = append(s, fmt.Sprintf("%d cards are folded into package groups.", a.Collapsed))
	}
	if a.Note != "" && a.Note != "Index refreshed" {
		s = append(s, a.Note)
	}
	if a.Gap != "" {
		s = append(s, a.Gap)
	}
	return strings.Join(s, " ")
}

func markText(mark string) string {
	if mark == "inferred" {
		return "[possible HTTP match]"
	}
	return "[" + mark + "]"
}

// evidenceComment names the first source location behind a card or link
// and how many more there are.
func evidenceComment(ev []Evidence, more int) string {
	if len(ev) == 0 || ev[0].File == "" {
		return ""
	}
	loc := fmt.Sprintf("%s:%d", ev[0].File, ev[0].Line)
	if n := len(ev) - 1 + more; n > 0 {
		loc += fmt.Sprintf(" (+%d)", n)
	}
	return loc
}

// look is how a card of some kind is drawn. It keeps to the classic
// flowchart shapes and to classDef styling: renderers that embed an older
// Mermaid, GitHub's included, may not know the newer shape syntax.
type look struct{ open, end, class string }

func lookOf(kind string) look {
	switch kind {
	case "route":
		return look{"([", "])", "route"}
	case "service", "command":
		return look{"[[", "]]", "program"}
	case "database", "cache", "sql", "storage", "search":
		return look{"[(", ")]", "store"}
	case "messaging", "tasks":
		return look{"[/", "/]", "queue"}
	case "http", "rpc":
		return look{"{{", "}}", "external"}
	case "metrics", "logging", "observability":
		return look{"(", ")", "external"}
	default:
		return look{"[", "]", "code"}
	}
}

// palette sets the fill, stroke and text of every class, so a card reads
// the same on GitHub's light and dark themes: pale fills, dark text, and a
// mid-tone stroke that shows on either background.
var palette = []struct{ class, style string }{
	{"program", "fill:#dbeafe,stroke:#2563eb,color:#1e3a8a,stroke-width:1.5px"},
	{"route", "fill:#d1fae5,stroke:#059669,color:#064e3b,stroke-width:1.5px"},
	{"code", "fill:#ede9fe,stroke:#7c3aed,color:#3b0764,stroke-width:1.5px"},
	{"store", "fill:#fef3c7,stroke:#d97706,color:#78350f,stroke-width:1.5px"},
	{"queue", "fill:#fce7f3,stroke:#db2777,color:#831843,stroke-width:1.5px"},
	{"external", "fill:#f1f5f9,stroke:#64748b,color:#1e293b,stroke-width:1.5px"},
}

// mermaidText escapes a label for a quoted Mermaid string. The replacer
// makes one pass, so the entities it writes are not escaped again.
var mermaidText = strings.NewReplacer(
	"#", "#35;",
	`"`, "#quot;",
	"<", "#lt;",
	">", "#gt;",
	"|", "#124;",
	"`", "#96;",
	"\r", " ",
	"\n", " ",
).Replace
