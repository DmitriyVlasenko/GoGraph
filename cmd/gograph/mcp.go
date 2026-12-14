package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/signal"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/DmitriyVlasenko/GoGraph/internal/live"
	"github.com/DmitriyVlasenko/GoGraph/internal/mcpserver"
	"github.com/DmitriyVlasenko/GoGraph/internal/version"
	"github.com/DmitriyVlasenko/GoGraph/internal/viz"
)

// cmdMCP serves the module's graph over MCP on stdin/stdout. stdout carries
// protocol frames only; everything else goes to stderr. With --viz, the 3D
// viewer runs in the same process over the same index, and lights up what
// the agent asks about (the agent lens).
func cmdMCP(args []string, stderr io.Writer) int {
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	fs.SetOutput(stderr)
	indexDir := fs.String("index-dir", "", "where the index lives (default: the user cache dir)")
	vizAddr := fs.String("viz", "", "also serve the 3D viewer with the agent lens on this loopback address, e.g. 127.0.0.1:7780 or :7780 (serve uses 7777)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	dir, ok := oneDir(fs, "mcp", stderr)
	if !ok {
		return 2
	}
	var addr string
	if *vizAddr != "" {
		addr = loopbackAddr(*vizAddr)
		if err := loopbackOnly(addr); err != nil {
			fmt.Fprintf(stderr, "%s mcp: --viz: %v\n", version.Name, err)
			return 2
		}
	}
	log := slog.New(slog.NewTextHandler(stderr, nil))
	idx := live.New(dir, *indexDir, log)
	s := mcpserver.NewShared(idx)
	s.Start()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if addr != "" {
		viewer := viz.New(idx)
		s.Snapshot = viewer.Snapshot
		startViewer(ctx, idx, addr, log, viewer)
	}
	if err := s.Run(ctx, &mcp.StdioTransport{}); err != nil && ctx.Err() == nil {
		log.Error("mcp server stopped", "err", err)
		return 1
	}
	return 0
}

// startViewer serves the viewer next to the MCP server and turns the lens
// on. It fails open: when the port is taken (typically by another agent
// session on the same machine), the agent keeps its tools and only the
// viewer is missing, with a warning on stderr. The viewer stops with the
// MCP server, so no process is left holding the port.
func startViewer(ctx context.Context, idx *live.Index, addr string, log *slog.Logger, viewer *viz.Server) net.Addr {
	l, err := net.Listen("tcp", addr)
	if err != nil {
		log.Warn("viewer disabled; the MCP tools still work", "err", err)
		return nil
	}
	idx.Lens().Enable()
	viewer.EnableSnapshots(l.Addr().String())
	log.Info("viewer with agent lens on http://" + l.Addr().String() + "/")
	go func() {
		if err := viewer.Serve(ctx, l); err != nil {
			log.Warn("viewer stopped", "err", err)
		}
	}()
	return l.Addr()
}
