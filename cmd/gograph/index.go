package main

import (
	"flag"
	"fmt"
	"io"
	"runtime"
	"slices"
	"strings"
	"time"

	"gograph/internal/graph"
	"gograph/internal/index"
	"gograph/internal/store"
	"gograph/internal/version"
)

// cmdIndex builds the graph of a module and saves it to the index directory.
func cmdIndex(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("index", flag.ContinueOnError)
	fs.SetOutput(stderr)
	indexDir := fs.String("index-dir", "", "where to store the index (default: the user cache dir)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	dir := "."
	if fs.NArg() > 1 {
		fmt.Fprintf(stderr, "%s index: at most one directory, got %v\n", version.Name, fs.Args())
		return 2
	}
	if fs.NArg() == 1 {
		dir = fs.Arg(0)
	}

	start := time.Now()
	g, rep, err := index.Build(dir)
	if err != nil {
		fmt.Fprintf(stderr, "%s index: %v\n", version.Name, err)
		return 1
	}
	built := time.Since(start)

	out := *indexDir
	if out == "" {
		if out, err = store.DefaultDir(rep.Root); err != nil {
			fmt.Fprintf(stderr, "%s index: %v\n", version.Name, err)
			return 1
		}
	}
	// Stamp what store.Changed will compare against: everything Scan finds,
	// plus whatever go list reported.
	tracked, err := store.Scan(rep.Root)
	if err != nil {
		fmt.Fprintf(stderr, "%s index: %v\n", version.Name, err)
		return 1
	}
	tracked = append(tracked, rep.Files...)
	tracked = append(tracked, rep.Ignored...)
	slices.Sort(tracked)
	stamps, err := store.Stamp(rep.Root, slices.Compact(tracked))
	if err != nil {
		fmt.Fprintf(stderr, "%s index: %v\n", version.Name, err)
		return 1
	}
	saveStart := time.Now()
	meta := &store.Meta{
		Tool: version.String(), GoVersion: runtime.Version(), Module: rep.Module,
		Root: rep.Root, IndexedAt: time.Now().UTC(), Files: stamps,
	}
	if err := store.Save(out, g, meta); err != nil {
		fmt.Fprintf(stderr, "%s index: save: %v\n", version.Name, err)
		return 1
	}
	saved := time.Since(saveStart)

	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	s := g.Stats()
	fmt.Fprintf(stdout, "indexed %s in %.2fs\n", rep.Module, (built + saved).Seconds())
	fmt.Fprintf(stdout, "  %d packages · %d files · %d symbols · %d external\n",
		rep.Packages, s.ByKind[graph.KindFile], s.Symbols, external(g))
	fmt.Fprintf(stdout, "  edges %d: %s\n", s.Edges, edgeBreakdown(s))
	fmt.Fprintf(stdout, "  load %.2fs · extract %.2fs · implements %.2fs · save %.2fs · %d MB from the OS\n",
		rep.Load.Seconds(), rep.Extract.Seconds(), rep.Implements.Seconds(), saved.Seconds(), mem.Sys>>20)
	fmt.Fprintf(stdout, "  saved to %s\n", out)
	if rep.ErrorCount > 0 {
		fmt.Fprintf(stderr, "warning: %d load/type errors; the graph covers what type-checked. First:\n", rep.ErrorCount)
		for _, e := range rep.Errors[:min(3, len(rep.Errors))] {
			fmt.Fprintf(stderr, "  %s\n", e)
		}
	}
	if rep.Unresolved > 0 {
		fmt.Fprintf(stderr, "warning: %d uses of module symbols could not be resolved, e.g. %s\n",
			rep.Unresolved, strings.Join(rep.UnresolvedSample[:min(3, len(rep.UnresolvedSample))], ", "))
	}
	return 0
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
