// Package live keeps one module's graph fresh for several consumers in one
// process: the MCP server and the 3D viewer share an Index, so a change on
// disk is reindexed once and both see the same graph. The Index also carries
// the agent lens (Lens): the MCP server's tool calls, streamed to the viewer.
package live

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/DmitriyVlasenko/GoGraph/internal/index"
	"github.com/DmitriyVlasenko/GoGraph/internal/query"
	"github.com/DmitriyVlasenko/GoGraph/internal/store"
	"github.com/DmitriyVlasenko/GoGraph/internal/workspace"
)

// WaitLimit bounds how long a caller waits for the first index build.
const WaitLimit = 90 * time.Second

// Index is a module's graph, loaded or built in the background and rebuilt
// when tracked files change.
type Index struct {
	dir, indexDir string
	root          string // module root, for keeping absolute paths out of output
	log           *slog.Logger

	ready chan struct{} // closed when the first load or build finished
	lens  Lens          // agent tool calls, for a viewer in the same process

	mu      sync.Mutex
	recheck time.Duration // minimum interval between freshness checks
	eng     *query.Engine
	meta    *store.Meta
	checked time.Time
	gen     int // incremented on every graph swap
}

// New returns an Index for the module containing dir. indexDir may be
// empty for the default index location. Logs go to log, never to stdout.
func New(dir, indexDir string, log *slog.Logger) *Index {
	root, _ := index.FindModuleRoot(dir)
	return &Index{dir: dir, indexDir: indexDir, root: root, log: log, recheck: 2 * time.Second, ready: make(chan struct{})}
}

// SetRecheck changes the minimum interval between freshness checks.
func (x *Index) SetRecheck(d time.Duration) {
	x.mu.Lock()
	x.recheck = d
	x.mu.Unlock()
}

// Start loads or builds the index in the background, so that no client
// handshake waits for a cold build. Engine calls wait for it.
func (x *Index) Start() {
	go func() {
		defer close(x.ready)
		start := time.Now()
		idx, err := workspace.Open(x.dir, x.indexDir)
		x.mu.Lock()
		defer x.mu.Unlock()
		if err != nil {
			x.log.Error("index failed", "err", err)
			return // the first Engine call retries
		}
		x.swap(idx)
		x.log.Info("index ready", "module", idx.Meta.Module, "nodes", len(idx.G.Nodes)-1, "took", time.Since(start).Round(time.Millisecond))
	}()
}

func (x *Index) swap(idx *workspace.Index) {
	x.eng = query.New(idx.G, idx.Meta.Root)
	x.meta = idx.Meta
	x.indexDir = idx.Dir
	x.checked = time.Now()
	x.gen++
}

// Consumer is one user of an Index (the MCP server, the viewer). It
// remembers which graph it was told had errors, so that each consumer hears
// about them once.
type Consumer struct {
	x         *Index
	announced int // generation of the last graph whose errors were announced
}

// Consumer returns a new consumer of x.
func (x *Index) Consumer() *Consumer { return &Consumer{x: x} }

// Engine returns a fresh engine: when tracked files changed since the index
// was built, it reindexes first and says so in note. Line numbers and source
// text are therefore never older than the files on disk (modulo recheck).
// force rebuilds even when nothing changed.
func (c *Consumer) Engine(ctx context.Context, force bool) (e *query.Engine, note string, err error) {
	return c.engine(ctx, force, force)
}

// Fresh is Engine without the recheck interval: it looks at the files now,
// and rebuilds only if something changed. Use it when an answer is matched
// against the files as they are this moment, e.g. a git diff's line numbers.
func (c *Consumer) Fresh(ctx context.Context) (e *query.Engine, note string, err error) {
	return c.engine(ctx, true, false)
}

// engine checks the files when check is set or the recheck interval has
// passed, and rebuilds when they changed or force is set.
func (c *Consumer) engine(ctx context.Context, check, force bool) (e *query.Engine, note string, err error) {
	x := c.x
	select {
	case <-x.ready:
	case <-ctx.Done():
		return nil, "", ctx.Err()
	case <-time.After(WaitLimit):
		return nil, "", fmt.Errorf("the index is still being built; retry shortly")
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.eng == nil {
		// The first build failed; try again, the code may be fixed by now.
		return c.rebuild("", 0)
	}
	if check || time.Since(x.checked) >= x.recheck {
		x.checked = time.Now()
		changed, err := store.Changed(x.meta)
		if err == nil && (force || len(changed) > 0) {
			return c.rebuild("reindexed", len(changed))
		}
	}
	return x.eng, c.errorNote(), nil
}

// rebuild indexes again; callers hold x.mu.
func (c *Consumer) rebuild(verb string, changed int) (*query.Engine, string, error) {
	x := c.x
	start := time.Now()
	idx, err := workspace.Build(x.dir, x.indexDir)
	if err != nil {
		msg := x.Sanitize(err.Error())
		if x.eng == nil {
			return nil, "", fmt.Errorf("cannot index the module: %s", msg)
		}
		return x.eng, fmt.Sprintf("stale: %d files changed, reindex failed: %s", changed, msg), nil
	}
	x.swap(idx)
	var notes []string
	if verb != "" {
		notes = append(notes, fmt.Sprintf("%s: %d files changed (%.1fs)", verb, changed, time.Since(start).Seconds()))
	}
	if n := c.errorNote(); n != "" {
		notes = append(notes, n)
	}
	x.log.Info("reindexed", "changed", changed, "errors", idx.Meta.Errors, "took", time.Since(start).Round(time.Millisecond))
	return x.eng, strings.Join(notes, "; "), nil
}

// errorNote tells this consumer, once per graph, that the code did not
// fully type-check, so answers may miss what failed (e.g. code mid-edit).
// Callers hold x.mu.
func (c *Consumer) errorNote() string {
	x := c.x
	if x.meta == nil || x.meta.Errors == 0 || c.announced == x.gen {
		return ""
	}
	c.announced = x.gen
	return fmt.Sprintf("%d load/type errors, results may be incomplete; first: %s",
		x.meta.Errors, x.Sanitize(errorLine(x.meta.FirstErr)))
}

// errorLine picks the informative line of a possibly multi-line error: go
// list prefixes compiler errors with "-: # package", so prefer the first line
// that names a .go file position.
func errorLine(msg string) string {
	lines := strings.Split(strings.TrimSpace(msg), "\n")
	for _, l := range lines {
		if strings.Contains(l, ".go:") {
			return clipLine(strings.TrimSpace(l))
		}
	}
	return clipLine(strings.TrimSpace(lines[0]))
}

func clipLine(s string) string {
	if len(s) > 160 {
		return s[:160] + "..."
	}
	return s
}

// Sanitize keeps absolute paths out of output: paths under the module root
// become module-relative, with forward slashes.
func (x *Index) Sanitize(msg string) string {
	if x.root == "" {
		return msg
	}
	msg = strings.ReplaceAll(msg, x.root+string(filepath.Separator), "")
	msg = strings.ReplaceAll(msg, x.root, ".")
	return filepath.ToSlash(msg)
}

// Revision identifies e within this process. A superseded engine cannot
// certify a screenshot even if the replacement has the same module name.
func (c *Consumer) Revision(e *query.Engine) (int, bool) {
	x := c.x
	x.mu.Lock()
	defer x.mu.Unlock()
	if e == nil || e != x.eng {
		return 0, true
	}
	return x.gen, x.meta.Errors != 0
}
