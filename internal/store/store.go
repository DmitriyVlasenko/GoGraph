package store

import (
	"bufio"
	"crypto/sha1"
	"encoding/gob"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/DmitriyVlasenko/GoGraph/internal/graph"
	"github.com/DmitriyVlasenko/GoGraph/internal/version"
)

// Format is the snapshot format version. Bump it whenever graph.Node,
// graph.Edge or their meaning changes; Load rejects other versions so that a
// stale binary never misreads an index.
//
// Format 2: calls edges with FlagDynamic, resolved by VTA. A format-1
// snapshot would load fine but answer with [iface] guesses only.
// Format 3: typed HTTP and SQL call sites and local import locations.
// Format 4: typed infrastructure client operations.
// Format 5: typed chi and Gorilla mux route registrations.
// Format 6: typed Cassandra, Prometheus and logging operations.
// Format 7: additional integration sites and RPC procedure names.
// Format 8: generated gRPC callback dispatch inferred from typed registrations.
// Format 9: command-specific framework registration edges.
// Format 10: partial route paths and HTTP request evidence.
// Format 11: implements edges of generic types and interfaces.
const Format = 11

const (
	graphFile = "graph.gob"
	metaFile  = "meta.json"
)

// ErrNotFound means no index exists in the directory.
var ErrNotFound = errors.New("no index found")

// FileStamp identifies the content of a file cheaply. Content hashes come
// with incremental reindexing.
type FileStamp struct {
	Size    int64 `json:"size"`
	ModTime int64 `json:"mtime"` // Unix nanoseconds
}

// Meta describes a snapshot and the inputs it was built from.
type Meta struct {
	Format    int                  `json:"format"`
	Tool      string               `json:"tool"`
	GoVersion string               `json:"go"`
	Module    string               `json:"module"`
	Root      string               `json:"root"`
	IndexedAt time.Time            `json:"indexed_at"`
	Nodes     int                  `json:"nodes"`
	Edges     int                  `json:"edges"`
	Errors    int                  `json:"errors,omitempty"`      // load/type errors: the graph covers what type-checked
	FirstErr  string               `json:"first_error,omitempty"` // the first of them, as reported
	Files     map[string]FileStamp `json:"files"`                 // slash path relative to Root
}

// DefaultDir is where the index of the module at root lives:
// <user cache dir>/<tool name>/<first 16 hex of sha1(root key)>.
// The key resolves symlinks and, on case-insensitive file systems (Windows,
// macOS), ignores case: "C:\Repo" and "c:\repo" share one index.
func DefaultDir(root string) (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		abs = real
	}
	key := filepath.Clean(abs)
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		key = strings.ToLower(key)
	}
	sum := sha1.Sum([]byte(key))
	return filepath.Join(cache, version.Name, hex.EncodeToString(sum[:8])), nil
}

// Stamp records the size and modification time of each file (slash paths
// relative to root).
func Stamp(root string, files []string) (map[string]FileStamp, error) {
	out := make(map[string]FileStamp, len(files))
	for _, f := range files {
		st, err := os.Stat(filepath.Join(root, filepath.FromSlash(f)))
		if err != nil {
			return nil, err
		}
		out[f] = FileStamp{Size: st.Size(), ModTime: st.ModTime().UnixNano()}
	}
	return out, nil
}

// Save writes the snapshot atomically: each file is written to a temporary
// name and renamed into place, meta.json last.
func Save(dir string, g *graph.Graph, m *Meta) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	m.Format = Format
	m.Nodes, m.Edges = len(g.Nodes)-1, len(g.Edges)
	if err := writeAtomic(filepath.Join(dir, graphFile), func(w *bufio.Writer) error {
		return gob.NewEncoder(w).Encode(g)
	}); err != nil {
		return err
	}
	return writeAtomic(filepath.Join(dir, metaFile), func(w *bufio.Writer) error {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(m)
	})
}

func writeAtomic(path string, write func(*bufio.Writer) error) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // no-op after a successful rename
	w := bufio.NewWriterSize(tmp, 1<<20)
	if err := write(w); err != nil {
		tmp.Close()
		return err
	}
	if err := w.Flush(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// LoadMeta reads only the metadata of a snapshot.
func LoadMeta(dir string) (*Meta, error) {
	data, err := os.ReadFile(filepath.Join(dir, metaFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	var m Meta
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("%s: %w", metaFile, err)
	}
	if m.Format != Format {
		return nil, fmt.Errorf("index format %d, this build reads %d: reindex", m.Format, Format)
	}
	return &m, nil
}

// Load reads a snapshot and rebuilds the graph's lookup indexes.
func Load(dir string) (*graph.Graph, *Meta, error) {
	m, err := LoadMeta(dir)
	if err != nil {
		return nil, nil, err
	}
	f, err := os.Open(filepath.Join(dir, graphFile))
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	var g graph.Graph
	if err := gob.NewDecoder(bufio.NewReaderSize(f, 1<<20)).Decode(&g); err != nil {
		return nil, nil, fmt.Errorf("%s: %w", graphFile, err)
	}
	g.BuildIndexes()
	return &g, m, nil
}

// Scan lists the files whose changes can change the graph of the module at
// root: go.mod, go.sum and every .go file the go command could ever build.
// Like "go list ./..." it skips testdata and vendor, files and directories
// whose names start with "." or "_", and nested modules. Unlike go list it
// keeps files excluded by build constraints (e.g. a //go:build tools
// package), so that both sides of the staleness check see the same set.
func Scan(root string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		name := d.Name()
		if d.IsDir() {
			if rel == "." {
				return nil
			}
			if name == "testdata" || name == "vendor" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") {
				return filepath.SkipDir
			}
			if _, err := os.Stat(filepath.Join(path, "go.mod")); err == nil {
				return filepath.SkipDir // nested module
			}
			return nil
		}
		switch {
		case rel == "go.mod" || rel == "go.sum":
			files = append(files, rel)
		case strings.HasSuffix(name, ".go") && !strings.HasPrefix(name, ".") && !strings.HasPrefix(name, "_"):
			files = append(files, rel)
		}
		return nil
	})
	slices.Sort(files)
	return files, err
}

// Changed lists the files that were modified, added or removed since the
// snapshot, sorted: every stamped file whose size or mtime differs or which
// is gone, plus every file Scan finds that was not stamped.
func Changed(m *Meta) ([]string, error) {
	var changed []string
	for rel, stamp := range m.Files {
		st, err := os.Stat(filepath.Join(m.Root, filepath.FromSlash(rel)))
		if err != nil || st.Size() != stamp.Size || st.ModTime().UnixNano() != stamp.ModTime {
			changed = append(changed, rel)
		}
	}
	current, err := Scan(m.Root)
	if err != nil {
		return nil, err
	}
	for _, rel := range current {
		if _, ok := m.Files[rel]; !ok {
			changed = append(changed, rel)
		}
	}
	slices.Sort(changed)
	return changed, nil
}
