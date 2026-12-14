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
	"strings"

	"github.com/DmitriyVlasenko/GoGraph/internal/live"
	"github.com/DmitriyVlasenko/GoGraph/internal/version"
	"github.com/DmitriyVlasenko/GoGraph/internal/viz"
)

// cmdServe serves the 3D viewer for the module containing dir on a loopback
// address. The graph stays fresh the same way as in mcp mode.
func cmdServe(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	addrFlag := fs.String("addr", "127.0.0.1:7777", "loopback address to listen on")
	indexDir := fs.String("index-dir", "", "where the index lives (default: the user cache dir)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	dir, ok := oneDir(fs, "serve", stderr)
	if !ok {
		return 2
	}
	addr := loopbackAddr(*addrFlag)
	if err := loopbackOnly(addr); err != nil {
		fmt.Fprintf(stderr, "%s serve: --addr: %v\n", version.Name, err)
		return 2
	}
	l, err := net.Listen("tcp", addr)
	if err != nil {
		fmt.Fprintf(stderr, "%s serve: %v\n", version.Name, err)
		return 1
	}
	log := slog.New(slog.NewTextHandler(stderr, nil))
	idx := live.New(dir, *indexDir, log)
	idx.Start()
	fmt.Fprintf(stdout, "%s viewer on http://%s/\n", version.Name, l.Addr())
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := viz.New(idx).Serve(ctx, l); err != nil {
		fmt.Fprintf(stderr, "%s serve: %v\n", version.Name, err)
		return 1
	}
	return 0
}

// loopbackAddr fills in the host of a bare port (":7777" or "7777") with
// 127.0.0.1. Go would otherwise listen on every interface.
func loopbackAddr(addr string) string {
	if !strings.Contains(addr, ":") {
		return "127.0.0.1:" + addr
	}
	if strings.HasPrefix(addr, ":") {
		return "127.0.0.1" + addr
	}
	return addr
}

// loopbackOnly refuses addresses other machines could reach: the viewer
// serves source code and has no authentication.
func loopbackOnly(addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	if host == "localhost" {
		return nil
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return nil
	}
	return fmt.Errorf("%s is not a loopback address; the viewer serves source code, so it only listens on 127.0.0.1, ::1 or localhost", addr)
}
