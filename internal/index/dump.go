package index

import (
	"fmt"
	"slices"
	"strings"

	"github.com/DmitriyVlasenko/GoGraph/internal/graph"
)

// Dump renders g as sorted text, one line per node and per edge, using
// identity QNames. It is the golden-file format and a debugging aid.
//
//	node <kind> <qname> <file>:<line>-<end> [test,ext] :: <sig>
//	<edge kind> <from> -> <to> @<line> [flags]
func Dump(g *graph.Graph) string {
	lines := make([]string, 0, len(g.Nodes)+len(g.Edges))
	for _, n := range g.Nodes[1:] {
		var b strings.Builder
		fmt.Fprintf(&b, "node %s %s", n.Kind, n.QName)
		switch {
		case n.Line > 0:
			fmt.Fprintf(&b, " %s:%d-%d", n.File, n.Line, n.EndLine)
		case n.File != "":
			fmt.Fprintf(&b, " %s", n.File)
		}
		var flags []string
		if n.Test {
			flags = append(flags, "test")
		}
		if n.External {
			flags = append(flags, "ext")
		}
		if len(flags) > 0 {
			fmt.Fprintf(&b, " [%s]", strings.Join(flags, ","))
		}
		if n.Sig != "" {
			fmt.Fprintf(&b, " :: %s", n.Sig)
		}
		lines = append(lines, b.String())
	}
	for _, e := range g.Edges {
		var b strings.Builder
		fmt.Fprintf(&b, "%s %s -> %s", e.Kind, g.Node(e.From).QName, g.Node(e.To).QName)
		if e.Line > 0 {
			fmt.Fprintf(&b, " @%d", e.Line)
		}
		if e.Flags != 0 {
			fmt.Fprintf(&b, " [%s]", e.Flags)
		}
		lines = append(lines, b.String())
	}
	slices.Sort(lines)
	return strings.Join(lines, "\n") + "\n"
}
