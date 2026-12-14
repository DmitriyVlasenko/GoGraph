package main

import (
	"flag"
	"fmt"
	"io"
	"runtime"
	"strings"
	"time"

	"github.com/DmitriyVlasenko/GoGraph/internal/graph"
	"github.com/DmitriyVlasenko/GoGraph/internal/version"
	"github.com/DmitriyVlasenko/GoGraph/internal/workspace"
)

// cmdIndex builds the graph of a module and saves it to the index directory.
func cmdIndex(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("index", flag.ContinueOnError)
	fs.SetOutput(stderr)
	indexDir := fs.String("index-dir", "", "where to store the index (default: the user cache dir)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	dir, ok := oneDir(fs, "index", stderr)
	if !ok {
		return 2
	}

	start := time.Now()
	idx, err := workspace.Build(dir, *indexDir)
	if err != nil {
		fmt.Fprintf(stderr, "%s index: %v\n", version.Name, err)
		return 1
	}
	rep, g := idx.Report, idx.G

	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	s := g.Stats()
	fmt.Fprintf(stdout, "indexed %s in %.2fs\n", rep.Module, time.Since(start).Seconds())
	fmt.Fprintf(stdout, "  %d packages · %d files · %d symbols · %d external\n",
		rep.Packages, s.ByKind[graph.KindFile], s.Symbols, external(g))
	fmt.Fprintf(stdout, "  edges %d: %s (%d dynamic)\n", s.Edges, edgeBreakdown(s), rep.Dynamic.Edges)
	fmt.Fprintf(stdout, "  load %.2fs · extract %.2fs · implements %.2fs · dynamic %.2fs · save %.2fs · %d MB from the OS\n",
		rep.Load.Seconds(), rep.Extract.Seconds(), rep.Implements.Seconds(), rep.DynamicTime.Seconds(), idx.Saved.Seconds(), mem.Sys>>20)
	fmt.Fprintf(stdout, "  saved to %s\n", idx.Dir)
	if rep.ErrorCount > 0 {
		fmt.Fprintf(stderr, "warning: %d load/type errors; the graph covers what type-checked. First:\n", rep.ErrorCount)
		for _, e := range rep.Errors[:min(3, len(rep.Errors))] {
			fmt.Fprintf(stderr, "  %s\n", e)
		}
	}
	if rep.Dynamic.Err != "" {
		fmt.Fprintf(stderr, "warning: %s; calls through interfaces fall back to [iface]\n", rep.Dynamic.Err)
	}
	if rep.Unresolved > 0 {
		fmt.Fprintf(stderr, "warning: %d uses of module symbols could not be resolved, e.g. %s\n",
			rep.Unresolved, strings.Join(rep.UnresolvedSample[:min(3, len(rep.UnresolvedSample))], ", "))
	}
	return 0
}

// oneDir returns the optional directory argument, "." by default.
func oneDir(fs *flag.FlagSet, cmd string, stderr io.Writer) (string, bool) {
	switch fs.NArg() {
	case 0:
		return ".", true
	case 1:
		return fs.Arg(0), true
	}
	fmt.Fprintf(stderr, "%s %s: at most one directory, got %v\n", version.Name, cmd, fs.Args())
	return "", false
}

func external(g *graph.Graph) int {
	n := 0
	for _, node := range g.Nodes[1:] {
		if node.External {
			n++
		}
	}
	return n
}

func edgeBreakdown(s graph.Stats) string {
	var parts []string
	for _, k := range []graph.EdgeKind{graph.EdgeCalls, graph.EdgeReferences, graph.EdgeContains,
		graph.EdgeImplements, graph.EdgeEmbeds, graph.EdgeImports} {
		if s.ByEdge[k] > 0 {
			parts = append(parts, fmt.Sprintf("%s %d", k, s.ByEdge[k]))
		}
	}
	return strings.Join(parts, " · ")
}
