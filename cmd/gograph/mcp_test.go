package main

import (
	"context"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// TestMCPOverStdio runs the real binary as an MCP server, the way an agent
// client does. Any stray write to stdout would corrupt the protocol and fail
// this test.
func TestMCPOverStdio(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs the binary")
	}
	bin := filepath.Join(t.TempDir(), "gograph")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	fixture, err := filepath.Abs("../../testdata/fixture")
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.Command(bin, "mcp", "--index-dir", t.TempDir(), fixture)
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "smoke"}, nil).Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer cs.Close()

	if got := cs.InitializeResult().Instructions; !strings.Contains(got, "Go code graph") {
		t.Errorf("instructions = %q", got)
	}
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "implements", Arguments: map[string]any{"name": "shapes.Shape"}})
	if err != nil {
		t.Fatal(err)
	}
	text := res.Content[0].(*mcp.TextContent).Text
	if !strings.HasPrefix(text, "interface shapes.Shape  shapes/shape.go:9: 4 implementations") {
		t.Errorf("implements over stdio = %q", text)
	}
}
