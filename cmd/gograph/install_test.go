package main

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestInstallMCP(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "gograph.exe")
	if err := os.WriteFile(bin, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	onPath := func(string) (string, error) { return bin, nil }
	notOnPath := func(string) (string, error) { return "", errors.New("not found") }
	module := func(t *testing.T, sub string) string {
		t.Helper()
		project := t.TempDir()
		if err := os.MkdirAll(filepath.Join(project, sub), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(project, sub, "go.mod"), []byte("module example.com/m\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return project
	}
	read := func(t *testing.T, project string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(project, ".mcp.json"))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	write := func(t *testing.T, project, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(project, ".mcp.json"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("created, then unchanged", func(t *testing.T) {
		project := module(t, ".")
		r, err := installMCP(project, ".", bin, onPath, false)
		if err != nil || r.Status != "created" || r.Command != "gograph" || !r.Shared {
			t.Fatalf("first install: %+v, %v", r, err)
		}
		want := "{\n  \"mcpServers\": {\n    \"gograph\": {\n      \"command\": \"gograph\",\n      \"args\": [\n        \"mcp\",\n        \".\"\n      ]\n    }\n  }\n}\n"
		if got := read(t, project); got != want {
			t.Errorf(".mcp.json:\n%s\nwant:\n%s", got, want)
		}
		r, err = installMCP(project, ".", bin, onPath, false)
		if err != nil || r.Status != "unchanged" || read(t, project) != want {
			t.Errorf("second install: %+v, %v", r, err)
		}
	})

	t.Run("other servers and keys are kept", func(t *testing.T) {
		project := module(t, ".")
		write(t, project, `{"x-note": "keep & <me>", "mcpServers": {"other": {"command": "o", "env": {"K": "v"}}}}`)
		r, err := installMCP(project, ".", bin, onPath, false)
		if err != nil || r.Status != "added" {
			t.Fatalf("%+v, %v", r, err)
		}
		got := read(t, project)
		for _, s := range []string{`"x-note": "keep & <me>"`, `"other": {`, `"K": "v"`, `"gograph": {`} {
			if !strings.Contains(got, s) {
				t.Errorf("missing %s in:\n%s", s, got)
			}
		}
	})

	t.Run("a different entry needs --force", func(t *testing.T) {
		project := module(t, ".")
		old := `{"mcpServers": {"gograph": {"command": "gograph", "args": ["mcp", "--viz", "127.0.0.1:7780", "."]}}}`
		write(t, project, old)
		_, err := installMCP(project, ".", bin, onPath, false)
		if err == nil || !strings.Contains(err.Error(), "runs gograph mcp --viz 127.0.0.1:7780 .") || read(t, project) != old {
			t.Fatalf("without --force: err %v, file %s", err, read(t, project))
		}
		r, err := installMCP(project, ".", bin, onPath, true)
		if err != nil || r.Status != "updated" || r.Old != "gograph mcp --viz 127.0.0.1:7780 ." || strings.Contains(read(t, project), "--viz") {
			t.Errorf("with --force: %+v, %v", r, err)
		}
	})

	t.Run("malformed JSON is left alone", func(t *testing.T) {
		project := module(t, ".")
		write(t, project, `{"mcpServers": `)
		if _, err := installMCP(project, ".", bin, onPath, false); err == nil || read(t, project) != `{"mcpServers": ` {
			t.Errorf("err %v", err)
		}
		write(t, project, `{"mcpServers": []}`)
		if _, err := installMCP(project, ".", bin, onPath, false); err == nil {
			t.Error("mcpServers as an array was accepted")
		}
	})

	t.Run("a module in a subdirectory", func(t *testing.T) {
		project := module(t, "backend")
		r, err := installMCP(project, "backend", bin, onPath, false)
		if err != nil || !slices.Equal(r.Args, []string{"mcp", "backend"}) {
			t.Errorf("%+v, %v", r, err)
		}
	})

	t.Run("refusals", func(t *testing.T) {
		project := t.TempDir()
		if _, err := installMCP(project, ".", bin, onPath, false); err == nil || !strings.Contains(err.Error(), "no go.mod") {
			t.Errorf("no module: %v", err)
		}
		project = module(t, ".")
		tmp := filepath.Join(os.TempDir(), "go-build123", "b001", "exe", "gograph.exe")
		if _, err := installMCP(project, ".", tmp, onPath, false); err == nil || !strings.Contains(err.Error(), "go run") {
			t.Errorf("go run build: %v", err)
		}
		if _, err := os.Stat(filepath.Join(project, ".mcp.json")); err == nil {
			t.Error("a refusal wrote .mcp.json")
		}
	})

	t.Run("not on PATH: full path", func(t *testing.T) {
		project := module(t, ".")
		r, err := installMCP(project, ".", bin, notOnPath, false)
		if err != nil || r.Shared || r.Command != bin || !strings.Contains(read(t, project), `"command": `) {
			t.Errorf("%+v, %v", r, err)
		}
	})
}
