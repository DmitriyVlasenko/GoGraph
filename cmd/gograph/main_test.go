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
		{[]string{"serve"}, 1, "", "not implemented"},
		{[]string{"bogus"}, 2, "", `unknown command "bogus"`},
		{[]string{"index", "a", "b"}, 2, "", "at most one directory"},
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
