package main

import (
	"context"
	"flag"
	"io"
	"log/slog"
	"os"
	"os/signal"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"gograph/internal/mcpserver"
)

// cmdMCP serves the module's graph over MCP on stdin/stdout. stdout carries
// protocol frames only; everything else goes to stderr.
func cmdMCP(args []string, stderr io.Writer) int {
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	fs.SetOutput(stderr)
	indexDir := fs.String("index-dir", "", "where the index lives (default: the user cache dir)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	dir, ok := oneDir(fs, "mcp", stderr)
	if !ok {
		return 2
	}
	log := slog.New(slog.NewTextHandler(stderr, nil))
	s := mcpserver.New(dir, *indexDir, log)
	s.Start()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := s.Run(ctx, &mcp.StdioTransport{}); err != nil && ctx.Err() == nil {
		log.Error("mcp server stopped", "err", err)
		return 1
	}
	return 0
}
