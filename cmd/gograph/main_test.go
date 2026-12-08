package main

import (
	"bytes"
	"strings"
	"testing"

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
		{[]string{"index"}, 1, "", "not implemented"},
		{[]string{"bogus"}, 2, "", `unknown command "bogus"`},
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
