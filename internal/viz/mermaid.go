package viz

import (
	"context"
	"fmt"
	"slices"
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
// label says why, because a dash alone is easy to miss. Mermaid comments do
// not render, so the caption carries the legend and every omission.
func Mermaid(a Architecture) (chart, caption string) {
	var c strings.Builder
	dir := "LR"
	if a.Mode == "flow" {
		dir = "TD"
	}
	fmt.Fprintf(&c, "flowchart %s\n", dir)
	ids := make(map[string]string, len(a.Nodes))
	marks := map[string]bool{}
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
		open, end := shape(n.Kind)
		fmt.Fprintf(&c, "  %s%s\"%s\"%s\n", id, open, label, end)
	}
	proven := map[[3]string]bool{}
	for _, l := range a.Links {
		if l.Mark == "" {
			proven[[3]string{l.Source, l.Target, l.Label}] = true
		}
	}
	skipped, merged := 0, 0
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
		if l.Mark != "" {
			label, arrow = strings.TrimSpace(label+" "+markText(l.Mark)), "-.->"
			marks[l.Mark] = true
		}
		if loc := evidenceComment(l.Evidence, l.More); loc != "" {
			fmt.Fprintf(&c, "  %%%% %s\n", loc)
		}
		if label == "" {
			fmt.Fprintf(&c, "  %s %s %s\n", from, arrow, to)
		} else {
			fmt.Fprintf(&c, "  %s %s|\"%s\"| %s\n", from, arrow, mermaidText(label), to)
		}
	}
	if len(possible) > 0 {
		c.WriteString("  classDef possible stroke-dasharray: 5 4\n")
		fmt.Fprintf(&c, "  class %s possible\n", strings.Join(possible, ","))
	}
	return c.String(), describe(a, skipped, merged, marks)
}

// legend explains each mark a diagram can carry, in a fixed order.
var legend = []struct{ mark, text string }{
	{"dyn", "[dyn] is a call through an interface or func value, resolved by data-flow analysis"},
	{"iface", "[iface] is a call through an interface that the analysis could not resolve"},
	{"inferred", "[possible HTTP match] is an outgoing request matched to a route by method and path"},
}

// describe states the legend for the marks drawn and what the board left
// out.
func describe(a Architecture, skipped, merged int, marks map[string]bool) string {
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

// shape keeps to the classic flowchart shapes: renderers that embed an
// older Mermaid, GitHub's included, may not know the newer shape syntax.
func shape(kind string) (open, end string) {
	switch kind {
	case "route":
		return "([", "])"
	case "service", "command":
		return "[[", "]]"
	case "database", "cache", "sql", "storage", "search":
		return "[(", ")]"
	case "messaging", "tasks":
		return "[/", "/]"
	case "http", "rpc":
		return "{{", "}}"
	default:
		return "[", "]"
	}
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
