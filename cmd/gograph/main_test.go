package main

import (
	"bytes"
	"strings"
	"testing"

	"gograph/internal/store"
	"gograph/internal/version"
)

func TestRun(t *testing.T) {
	for _, tc := range []struct {
		args       []string
		code       int
		wantStdout string
		wantStderr string
	}{
		{nil, 2, "", "Usage:"},
		{[]string{"version"}, 0, version.String(), ""},
		{[]string{"help"}, 0, "Usage:", ""},
		{[]string{"serve", "--addr", "0.0.0.0:7777"}, 2, "", "not a loopback address"},
		{[]string{"mcp", "--viz", "0.0.0.0:7777"}, 2, "", "--viz: 0.0.0.0:7777 is not a loopback address"},
		{[]string{"bogus"}, 2, "", `unknown command "bogus"`},
		{[]string{"index", "a", "b"}, 2, "", "at most one directory"},
		{[]string{"install", "a", "b"}, 2, "", "at most one directory"},
	} {
		var out, errb bytes.Buffer
		code := run(tc.args, &out, &errb)
		if code != tc.code {
			t.Errorf("run(%v) = %d, want %d", tc.args, code, tc.code)
		}
		if !strings.Contains(out.String(), tc.wantStdout) {
			t.Errorf("run(%v) stdout = %q, want it to contain %q", tc.args, out.String(), tc.wantStdout)
		}
		if !strings.Contains(errb.String(), tc.wantStderr) {
			t.Errorf("run(%v) stderr = %q, want it to contain %q", tc.args, errb.String(), tc.wantStderr)
		}
		if tc.wantStdout == "" && out.Len() != 0 {
			t.Errorf("run(%v) wrote to stdout: %q", tc.args, out.String())
		}
	}
}

func TestIndexFixture(t *testing.T) {
	dir := t.TempDir()
	var out, errb bytes.Buffer
	if code := run([]string{"index", "--index-dir", dir, "../../testdata/fixture/shapes"}, &out, &errb); code != 0 {
		t.Fatalf("index exited %d\nstdout: %s\nstderr: %s", code, out.String(), errb.String())
	}
	if !strings.Contains(out.String(), "indexed example.com/fixture in") {
		t.Errorf("stdout = %q", out.String())
	}
	if errb.Len() != 0 {
		t.Errorf("unexpected warnings: %s", errb.String())
	}

	g, meta, err := store.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := g.Lookup("example.com/fixture/shapes.Total"); !ok {
		t.Error("saved graph lacks shapes.Total")
	}
	changed, err := store.Changed(meta)
	if err != nil {
		t.Fatal(err)
	}
	if len(changed) != 0 {
		t.Errorf("index is stale right after indexing: %v", changed)
	}
}

func TestCall(t *testing.T) {
	idx := t.TempDir()
	for _, tc := range []struct {
		args   []string
		code   int
		stdout string
		stderr string
	}{
		{[]string{"call", "-C", "../../testdata/fixture", "--index-dir", idx, "implements", `{"name":"shapes.Shape"}`}, 0, "interface shapes.Shape  shapes/shape.go:9: 4 implementations", ""},
		{[]string{"call", "-C", "../../testdata/fixture", "--index-dir", idx, "overview"}, 0, "module example.com/fixture:", ""},
		{[]string{"call", "-C", "../../testdata/fixture", "--index-dir", idx, "nosuchtool"}, 1, "", "nosuchtool"},
		{[]string{"call", "-C", "../../testdata/fixture", "trace", "{not json"}, 2, "", "must be a JSON object"},
		{[]string{"call"}, 2, "", "usage:"},
	} {
		var out, errb bytes.Buffer
		if code := run(tc.args, &out, &errb); code != tc.code {
			t.Errorf("run(%v) = %d, want %d; stderr: %s", tc.args, code, tc.code, errb.String())
		}
		if !strings.Contains(out.String(), tc.stdout) || !strings.Contains(errb.String(), tc.stderr) {
			t.Errorf("run(%v):\nstdout %q\nstderr %q", tc.args, out.String(), errb.String())
		}
	}
}

func TestLoopbackAddr(t *testing.T) {
	for in, want := range map[string]string{
		":7777":          "127.0.0.1:7777", // Go alone would listen on every interface
		"7777":           "127.0.0.1:7777",
		"localhost:7777": "localhost:7777",
		"[::1]:7777":     "[::1]:7777",
		"0.0.0.0:7777":   "0.0.0.0:7777", // left for loopbackOnly to refuse
	} {
		if got := loopbackAddr(in); got != want {
			t.Errorf("loopbackAddr(%q) = %q, want %q", in, got, want)
		}
	}
}
