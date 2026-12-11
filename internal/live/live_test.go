package live

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Two consumers share one index: a change is reindexed once, and each
// consumer hears about the resulting type errors exactly once.
func TestConsumersShareIndexAndEachHearAboutErrors(t *testing.T) {
	root := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.com/m\n\ngo 1.22\n")
	write("a.go", "package m\n\nfunc A() int { return 1 }\n")

	x := New(root, t.TempDir(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	x.Start()
	mcp, viewer := x.Consumer(), x.Consumer()
	ctx := context.Background()

	e1, note, err := mcp.Engine(ctx, false)
	if err != nil || note != "" || e1 == nil {
		t.Fatalf("first Engine: %v, note %q", err, note)
	}
	x.SetRecheck(0)
	write("b.go", "package m\n\nfunc B( {\n")

	e2, note, err := mcp.Engine(ctx, false)
	if err != nil || e2 == e1 {
		t.Fatalf("no reindex after a change: %v", err)
	}
	if !strings.HasPrefix(note, "reindexed: 1 files changed") || !strings.Contains(note, "b.go:3:9: syntax error") {
		t.Errorf("mcp note = %q", note)
	}
	e3, note, _ := viewer.Engine(ctx, false)
	if e3 != e2 {
		t.Error("the viewer got a different graph: the change was reindexed twice")
	}
	if strings.HasPrefix(note, "reindexed") || !strings.Contains(note, "load/type errors") {
		t.Errorf("viewer note = %q: want the error once, without a second reindex", note)
	}
	if _, note, _ := mcp.Engine(ctx, false); note != "" {
		t.Errorf("mcp heard about the same errors twice: %q", note)
	}
	if _, note, _ := viewer.Engine(ctx, false); note != "" {
		t.Errorf("viewer heard about the same errors twice: %q", note)
	}
}
