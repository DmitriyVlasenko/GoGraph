// Command lensdemo checks the agent lens in a browser without a real agent
// session. It serves the viewer with the lens on, as gograph mcp --viz does,
// and plays a scripted agent against the same index over an in-memory MCP
// connection, one tool call every -gap, in a loop.
//
// It is a development tool for examples/bookshop (the script names bookshop
// symbols); it is not part of the product. The real wiring, stdio and
// --viz included, is tested in cmd/gograph (TestMCPWithViewer).
//
//	go run ./internal/devtools/lensdemo [-addr 127.0.0.1:7781] [-gap 3s] [dir]
//
// .claude/launch.json runs it as "lens-demo".
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/DmitriyVlasenko/GoGraph/internal/live"
	"github.com/DmitriyVlasenko/GoGraph/internal/mcpserver"
	"github.com/DmitriyVlasenko/GoGraph/internal/viz"
)

// script is what a short agent session on bookshop might ask, misses included.
var script = []struct {
	tool string
	args map[string]any
}{
	{"overview", nil},
	{"search", map[string]any{"query": "order"}},
	{"symbol", map[string]any{"name": "PlaceOrder"}},
	{"trace", map[string]any{"name": "PlaceOrder", "depth": 3}},
	{"implements", map[string]any{"name": "store.Repository"}},
	{"refs", map[string]any{"name": "catalog.ErrNotFound"}},
	{"impact", map[string]any{"names": []string{"store.Repository.Save"}}},
	{"symbol", map[string]any{"name": "Nope"}},
	{"package", map[string]any{"path": "orders"}},
}

func main() {
	addr := flag.String("addr", "127.0.0.1:7781", "loopback address of the viewer")
	gap := flag.Duration("gap", 3*time.Second, "pause before each tool call")
	flag.Parse()
	dir := "examples/bookshop"
	if flag.NArg() > 0 {
		dir = flag.Arg(0)
	}
	if err := run(dir, *addr, *gap); err != nil {
		fmt.Fprintln(os.Stderr, "lensdemo:", err)
		os.Exit(1)
	}
}

func run(dir, addr string, gap time.Duration) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	idx := live.New(dir, "", log)
	idx.Lens().Enable()
	srv := mcpserver.NewShared(idx)
	srv.Start()

	l, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	go func() {
		if err := viz.New(idx).Serve(ctx, l); err != nil {
			log.Error("viewer stopped", "err", err)
		}
	}()
	fmt.Fprintf(os.Stderr, "viewer with agent lens on http://%s/\n", l.Addr())

	st, ct := mcp.NewInMemoryTransports()
	if _, err := srv.MCP().Connect(ctx, st, nil); err != nil {
		return err
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "lensdemo"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		return err
	}
	defer cs.Close()
	for {
		for _, c := range script {
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(gap):
			}
			if _, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: c.tool, Arguments: c.args}); err != nil {
				return err
			}
		}
	}
}
