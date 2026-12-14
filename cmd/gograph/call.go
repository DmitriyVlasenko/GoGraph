package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log/slog"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/DmitriyVlasenko/GoGraph/internal/mcpserver"
	"github.com/DmitriyVlasenko/GoGraph/internal/version"
)

// cmdCall runs one MCP tool in-process, through a real MCP client session,
// and prints its text result: for trying tools from a shell and for
// scripted benchmarks.
func cmdCall(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("call", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dir := fs.String("C", ".", "directory inside the module to query")
	indexDir := fs.String("index-dir", "", "where the index lives (default: the user cache dir)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() < 1 || fs.NArg() > 2 {
		fmt.Fprintf(stderr, "usage: %s call [-C dir] [--index-dir D] <tool> ['{\"arg\": value}']\n", version.Name)
		return 2
	}
	tool := fs.Arg(0)
	var arguments map[string]any
	if fs.NArg() == 2 {
		if err := json.Unmarshal([]byte(fs.Arg(1)), &arguments); err != nil {
			fmt.Fprintf(stderr, "%s call: arguments must be a JSON object: %v\n", version.Name, err)
			return 2
		}
	}

	ctx := context.Background()
	s := mcpserver.New(*dir, *indexDir, slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelWarn})))
	s.Start()
	st, ct := mcp.NewInMemoryTransports()
	if _, err := s.MCP().Connect(ctx, st, nil); err != nil {
		fmt.Fprintf(stderr, "%s call: %v\n", version.Name, err)
		return 1
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: version.Name + "-call"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		fmt.Fprintf(stderr, "%s call: %v\n", version.Name, err)
		return 1
	}
	defer cs.Close()
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: arguments})
	if err != nil {
		fmt.Fprintf(stderr, "%s call: %v\n", version.Name, err)
		return 1
	}
	for _, c := range res.Content {
		if t, ok := c.(*mcp.TextContent); ok {
			fmt.Fprint(stdout, t.Text)
		}
	}
	if res.IsError {
		return 1
	}
	return 0
}
