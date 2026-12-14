package main

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/DmitriyVlasenko/GoGraph/internal/live"
	"github.com/DmitriyVlasenko/GoGraph/internal/viz"
)

// TestMCPOverStdio runs the real binary as an MCP server, the way an agent
// client does. Any stray write to stdout would corrupt the protocol and fail
// this test.
func TestMCPOverStdio(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs the binary")
	}
	bin, fixture := buildBinary(t)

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

func buildBinary(t *testing.T) (bin, fixture string) {
	t.Helper()
	bin = filepath.Join(t.TempDir(), "gograph")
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
	return bin, fixture
}

// lockedBuffer collects a child's stderr while the test reads it.
type lockedBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// TestMCPWithViewer runs mcp --viz the way an agent client starts it: the
// protocol stays clean on stdout, the viewer's address goes to stderr, and a
// tool call over stdio shows up on the viewer's event stream.
func TestMCPWithViewer(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs the binary")
	}
	bin, fixture := buildBinary(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	var stderr lockedBuffer
	cmd := exec.Command(bin, "mcp", "--viz", "127.0.0.1:0", "--index-dir", t.TempDir(), fixture)
	cmd.Stderr = &stderr
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "smoke"}, nil).Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer cs.Close()

	addr := regexp.MustCompile(`http://(127\.0\.0\.1:\d+)/`)
	var base string
	for deadline := time.Now().Add(30 * time.Second); base == "" && time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if m := addr.FindStringSubmatch(stderr.String()); m != nil {
			base = "http://" + m[1]
		}
	}
	if base == "" {
		t.Fatalf("no viewer address on stderr:\n%s", stderr.String())
	}
	result, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "architecture_snapshot", Arguments: map[string]any{"view": "overview", "image": false}})
	if err != nil || len(result.Content) != 1 || !strings.Contains(result.Content[0].(*mcp.TextContent).Text, "No connected board") {
		t.Fatalf("snapshot fallback %v %v", result, err)
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", base+"/api/events", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("event stream: %v %v", err, resp)
	}
	defer resp.Body.Close()

	if _, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "trace", Arguments: map[string]any{"name": "shapes.Total"}}); err != nil {
		t.Fatal(err)
	}
	data := make(chan string, 1)
	go func() {
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			if d, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
				data <- d
				return
			}
		}
	}()
	select {
	case d := <-data:
		var ev live.Event
		if err := json.Unmarshal([]byte(d), &ev); err != nil {
			t.Fatal(err)
		}
		if ev.Tool != "trace" || !ev.OK || len(ev.Nodes) < 2 || ev.Nodes[0].ID != "example.com/fixture/shapes.Total" {
			t.Errorf("event = %+v", ev)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the tool call never reached the viewer")
	}
}

// A taken port costs the viewer, never the MCP server: several agent
// sessions on one machine each start mcp --viz with the same address.
func TestViewerFailsOpen(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	var logs strings.Builder
	log := slog.New(slog.NewTextHandler(&logs, nil))
	idx := live.New("../../testdata/fixture", t.TempDir(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if got := startViewer(context.Background(), idx, l.Addr().String(), log, viz.New(idx)); got != nil {
		t.Fatalf("startViewer on a taken port = %v, want nil", got)
	}
	if !strings.Contains(logs.String(), "viewer disabled; the MCP tools still work") {
		t.Errorf("no warning: %q", logs.String())
	}
	if idx.Lens().On() {
		t.Error("the lens is on without a viewer: tool calls would pay for events nobody reads")
	}
}
