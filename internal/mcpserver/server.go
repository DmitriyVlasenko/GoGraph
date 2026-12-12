package mcpserver

import (
	"context"
	"log/slog"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"gograph/internal/live"
	"gograph/internal/query"
	"gograph/internal/version"
)

// Instructions tell the agent when to reach for these tools. They are sent
// once per session, so they are worth their tokens; keep them short.
const Instructions = `Go code graph of this module, built by the Go type checker. For Go code, prefer these tools to grep and reading files:
search: find declarations. symbol: signature, doc, members, usage counts; source=true for the code.
trace: call tree (direction in = callers, out = callees). implements: interface <-> types (grep cannot answer this in Go).
refs: every use with its line. package: a package's API. impact: what a change affects. overview: module map.
Names are Go-style and module-relative, e.g. shapes.Total, shapes.(*Square).Area; partial names like Square.Area work.
[dyn] marks a call through an interface or func value, resolved by data-flow analysis; [iface] a possible one it could not resolve; [ref] a func passed or registered as a value. Lists are paged: follow "... N more (offset=K)" only if needed.`

// Server serves one module's graph over MCP.
type Server struct {
	idx *live.Index
	use *live.Consumer
}

// New returns a server for the module containing dir, with its own live
// index. indexDir may be empty for the default index location. Logs go to
// log, never to stdout. Call Start before serving.
func New(dir, indexDir string, log *slog.Logger) *Server {
	return NewShared(live.New(dir, indexDir, log))
}

// NewShared returns a server over an existing live index, e.g. one the 3D
// viewer also uses.
func NewShared(idx *live.Index) *Server {
	return &Server{idx: idx, use: idx.Consumer()}
}

// Start loads or builds the index in the background (see live.Index.Start).
// With a shared index, start it once, from either side.
func (s *Server) Start() { s.idx.Start() }

func (s *Server) engine(ctx context.Context, force bool) (*query.Engine, string, error) {
	return s.use.Engine(ctx, force)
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
