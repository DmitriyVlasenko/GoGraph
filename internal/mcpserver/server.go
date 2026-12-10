package mcpserver

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"gograph/internal/index"
	"gograph/internal/query"
	"gograph/internal/store"
	"gograph/internal/version"
	"gograph/internal/workspace"
)

// Instructions tell the agent when to reach for these tools. They are sent
// once per session, so they are worth their tokens; keep them short.
const Instructions = `Go code graph of this module, built by the Go type checker. For Go code, prefer these tools to grep and reading files:
search: find declarations. symbol: signature, doc, members, usage counts; source=true for the code.
trace: call tree (direction in = callers, out = callees). implements: interface <-> types (grep cannot answer this in Go).
refs: every use with its line. package: a package's API. impact: what a change affects. overview: module map.
Names are Go-style and module-relative, e.g. shapes.Total, shapes.(*Square).Area; partial names like Square.Area work.
[iface] marks a possible call through an interface; [ref] a func passed or registered as a value. Lists are paged: follow "... N more (offset=K)" only if needed.`

// waitLimit bounds how long a tool call waits for the first index build.
const waitLimit = 90 * time.Second

// Server serves one module's graph over MCP.
type Server struct {
	dir, indexDir string
	root          string // module root, for keeping absolute paths out of output
	log           *slog.Logger
	recheck       time.Duration // minimum interval between freshness checks

	ready chan struct{} // closed when the first load or build finished

	mu       sync.Mutex
	eng      *query.Engine
	meta     *store.Meta
	checked  time.Time
	announce bool // the current graph has errors the agent has not been told about
}

// New returns a server for the module containing dir. indexDir may be empty
// for the default index location. Logs go to log, never to stdout.
func New(dir, indexDir string, log *slog.Logger) *Server {
	root, _ := index.FindModuleRoot(dir)
	return &Server{dir: dir, indexDir: indexDir, root: root, log: log, recheck: 2 * time.Second, ready: make(chan struct{})}
}

// Start loads or builds the index in the background, so that the MCP
// handshake never waits for a cold build. Tool calls wait for it.
func (s *Server) Start() {
	go func() {
		defer close(s.ready)
		start := time.Now()
		idx, err := workspace.Open(s.dir, s.indexDir)
		s.mu.Lock()
		defer s.mu.Unlock()
		if err != nil {
			s.log.Error("index failed", "err", err)
			return // the first tool call retries
		}
		s.swap(idx)
		s.log.Info("index ready", "module", idx.Meta.Module, "nodes", len(idx.G.Nodes)-1, "took", time.Since(start).Round(time.Millisecond))
	}()
}

func (s *Server) swap(idx *workspace.Index) {
	s.eng = query.New(idx.G, idx.Meta.Root)
	s.meta = idx.Meta
	s.indexDir = idx.Dir
	s.checked = time.Now()
	s.announce = idx.Meta.Errors > 0
}

// errorNote tells the agent, once per graph, that the code did not fully
// type-check, so answers may miss what failed (e.g. code mid-edit).
func (s *Server) errorNote() string {
	if !s.announce {
		return ""
	}
	s.announce = false
	return fmt.Sprintf("%d load/type errors, results may be incomplete; first: %s",
		s.meta.Errors, s.sanitize(errorLine(s.meta.FirstErr)))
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

// engine returns a fresh engine: when tracked files changed since the index
// was built, it reindexes first and says so in note. Line numbers and source
// text are therefore never older than the files on disk (modulo recheck).
func (s *Server) engine(ctx context.Context, force bool) (e *query.Engine, note string, err error) {
	select {
	case <-s.ready:
	case <-ctx.Done():
		return nil, "", ctx.Err()
	case <-time.After(waitLimit):
		return nil, "", fmt.Errorf("the index is still being built; retry shortly")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.eng == nil {
		// The first build failed; try again, the code may be fixed by now.
		return s.rebuild("", 0)
	}
	if force || time.Since(s.checked) >= s.recheck {
		s.checked = time.Now()
		changed, err := store.Changed(s.meta)
		if err == nil && (force || len(changed) > 0) {
			return s.rebuild("reindexed", len(changed))
		}
	}
	return s.eng, s.errorNote(), nil
}

// rebuild indexes again; callers hold s.mu.
func (s *Server) rebuild(verb string, changed int) (*query.Engine, string, error) {
	start := time.Now()
	idx, err := workspace.Build(s.dir, s.indexDir)
	if err != nil {
		msg := s.sanitize(err.Error())
		if s.eng == nil {
			return nil, "", fmt.Errorf("cannot index the module: %s", msg)
		}
		return s.eng, fmt.Sprintf("stale: %d files changed, reindex failed: %s", changed, msg), nil
	}
	s.swap(idx)
	var notes []string
	if verb != "" {
		notes = append(notes, fmt.Sprintf("%s: %d files changed (%.1fs)", verb, changed, time.Since(start).Seconds()))
	}
	if n := s.errorNote(); n != "" {
		notes = append(notes, n)
	}
	s.log.Info("reindexed", "changed", changed, "errors", idx.Meta.Errors, "took", time.Since(start).Round(time.Millisecond))
	return s.eng, strings.Join(notes, "; "), nil
}

// sanitize keeps absolute paths out of tool output: paths under the module
// root become module-relative, with forward slashes.
func (s *Server) sanitize(msg string) string {
	if s.root == "" {
		return msg
	}
	msg = strings.ReplaceAll(msg, s.root+string(filepath.Separator), "")
	msg = strings.ReplaceAll(msg, s.root, ".")
	return filepath.ToSlash(msg)
}

// MCP returns the MCP server with every tool registered.
func (s *Server) MCP() *mcp.Server {
	srv := mcp.NewServer(&mcp.Implementation{Name: version.Name, Version: version.Version},
		&mcp.ServerOptions{Instructions: Instructions, Capabilities: &mcp.ServerCapabilities{}})
	registerTools(s, srv)
	return srv
}

// Run serves over t until the client disconnects or ctx ends.
func (s *Server) Run(ctx context.Context, t mcp.Transport) error {
	return s.MCP().Run(ctx, t)
}
