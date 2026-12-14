// Package workspace ties indexing and storage together: build a module's
// graph and save it, or load the saved graph when it is still fresh. Both
// the CLI and the MCP server go through here, so they agree on where an
// index lives and on what "fresh" means.
package workspace

import (
	"errors"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/DmitriyVlasenko/GoGraph/internal/graph"
	"github.com/DmitriyVlasenko/GoGraph/internal/index"
	"github.com/DmitriyVlasenko/GoGraph/internal/store"
	"github.com/DmitriyVlasenko/GoGraph/internal/version"
)

// Index is a graph ready to query.
type Index struct {
	G      *graph.Graph
	Meta   *store.Meta
	Dir    string        // where the snapshot lives
	Report *index.Report // nil when loaded from disk
	Saved  time.Duration // time spent saving (Build only)
}

// Build indexes the module containing dir and saves the snapshot to
// indexDir, or to the default location when indexDir is empty.
func Build(dir, indexDir string) (*Index, error) {
	g, rep, err := index.Build(dir)
	if err != nil {
		return nil, err
	}
	if indexDir == "" {
		if indexDir, err = store.DefaultDir(rep.Root); err != nil {
			return nil, err
		}
	}
	// Stamp what store.Changed compares against: everything Scan finds,
	// plus whatever go list reported.
	tracked, err := store.Scan(rep.Root)
	if err != nil {
		return nil, err
	}
	tracked = append(tracked, rep.Files...)
	tracked = append(tracked, rep.Ignored...)
	slices.Sort(tracked)
	stamps, err := store.Stamp(rep.Root, slices.Compact(tracked))
	if err != nil {
		return nil, err
	}
	meta := &store.Meta{
		Tool: version.String(), GoVersion: runtime.Version(), Module: rep.Module,
		Root: rep.Root, IndexedAt: time.Now().UTC(), Files: stamps, Errors: rep.ErrorCount,
	}
	if len(rep.Errors) > 0 {
		meta.FirstErr = rep.Errors[0]
	}
	start := time.Now()
	if err := store.Save(indexDir, g, meta); err != nil {
		return nil, err
	}
	return &Index{G: g, Meta: meta, Dir: indexDir, Report: rep, Saved: time.Since(start)}, nil
}

// Open returns the saved index of the module containing dir if it exists,
// was written by a compatible build and no tracked file changed since;
// otherwise it builds a new one.
func Open(dir, indexDir string) (*Index, error) {
	root, err := index.FindModuleRoot(dir)
	if err != nil {
		return nil, err
	}
	if indexDir == "" {
		if indexDir, err = store.DefaultDir(root); err != nil {
			return nil, err
		}
	}
	g, meta, err := store.Load(indexDir)
	switch {
	case err == nil && sameDir(meta.Root, root):
		if changed, err := store.Changed(meta); err == nil && len(changed) == 0 {
			return &Index{G: g, Meta: meta, Dir: indexDir}, nil
		}
	case err != nil && !errors.Is(err, store.ErrNotFound):
		// An unreadable or incompatible snapshot is rebuilt, not fatal.
	}
	return Build(root, indexDir)
}

func sameDir(a, b string) bool {
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return strings.EqualFold(a, b)
	}
	return a == b
}
