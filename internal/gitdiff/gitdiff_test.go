package gitdiff

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// A diff with the cases git produces: hunks with and without lengths, a
// deletion, an added and a deleted file, a removed line that looks like a
// file header, a name with a space (git appends a tab, written <TAB> here), a quoted name, a
// binary file, a mode change and a missing final newline.
const sample = `diff --git a/shapes/square.go b/shapes/square.go
index 1111111..2222222 100644
--- a/shapes/square.go
+++ b/shapes/square.go
@@ -5 +5 @@ type Square struct {
-	Side float64
+	Side int
@@ -12,2 +11,0 @@ func (s *Square) Area() float64 { return s.Side * s.Side }
--- not a header, a removed line starting with dashes
-// Perimeter
@@ -20,0 +19,3 @@ func x() {
+a
+b
+c
\ No newline at end of file
diff --git a/new.go b/new.go
new file mode 100644
index 0000000..3333333
--- /dev/null
+++ b/new.go
@@ -0,0 +1,2 @@
+package x
+func N() {}
diff --git a/gone.go b/gone.go
deleted file mode 100644
index 4444444..0000000
--- a/gone.go
+++ /dev/null
@@ -1,2 +0,0 @@
-package x
-func G() {}
diff --git a/dir with space/a.go b/dir with space/a.go
index 5555555..6666666 100644
--- a/dir with space/a.go<TAB>
+++ b/dir with space/a.go<TAB>
@@ -3 +3 @@
-x
+y
diff --git "a/q\"uote.go" "b/q\"uote.go"
index 7777777..8888888 100644
--- "a/q\"uote.go"
+++ "b/q\"uote.go"
@@ -1 +1 @@
-x
+y
diff --git a/img.png b/img.png
index 9999999..aaaaaaa 100644
Binary files a/img.png and b/img.png differ
diff --git a/run.sh b/run.sh
old mode 100644
new mode 100755
`

func TestParse(t *testing.T) {
	got, err := Parse(strings.ReplaceAll(sample, "<TAB>", "\t"))
	if err != nil {
		t.Fatal(err)
	}
	want := []File{
		{Path: "shapes/square.go", Hunks: []Hunk{{5, 1}, {11, 0}, {19, 3}}},
		{Path: "new.go", Hunks: []Hunk{{1, 2}}},
		{Path: "gone.go", Deleted: true, Hunks: []Hunk{{0, 0}}},
		{Path: "dir with space/a.go", Hunks: []Hunk{{3, 1}}},
		{Path: `q"uote.go`, Hunks: []Hunk{{1, 1}}},
		{Path: "img.png"},
		{Path: "run.sh"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestParseRejectsShortHunk(t *testing.T) {
	_, err := Parse("diff --git a/x.go b/x.go\n--- a/x.go\n+++ b/x.go\n@@ -1,2 +1,2 @@\n-a\n+b\ndiff --git a/y.go b/y.go\n")
	if err == nil || !strings.Contains(err.Error(), "hunk ends early") {
		t.Errorf("err = %v, want hunk ends early", err)
	}
}

func TestValidRef(t *testing.T) {
	for _, ok := range []string{"HEAD", "main", "origin/main", "HEAD~2", "HEAD^", "v1.2.3", "@{u}", "a1b2c3d", "feature/x-y_z"} {
		if !ValidRef(ok) {
			t.Errorf("ValidRef(%q) = false", ok)
		}
	}
	for _, bad := range []string{"", "-p", "--output=x", "main..HEAD", "a b", "main;rm", "$(x)", strings.Repeat("a", 201)} {
		if ValidRef(bad) {
			t.Errorf("ValidRef(%q) = true", bad)
		}
	}
}

// TestRun drives a real git in a temporary repository with a nested module
// directory: the diff is relative to that directory, a branch base means its
// merge-base, and untracked .go files come back as new.
func TestRun(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	root := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	write := func(rel, body string) {
		t.Helper()
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run("init", "-q", "-b", "main")
	run("config", "user.email", "t@example.com")
	run("config", "user.name", "t")
	run("config", "core.autocrlf", "false")
	run("config", "commit.gpgsign", "false")
	// Mid sits 3 lines from both changes below: diff.interHunkContext=3
	// would merge them into one hunk that spans it.
	write("mod/a.go", "package a\n\nfunc A() int {\n\treturn 1\n}\nfunc Mid() {}\nfunc Z() int {\n\treturn 1\n}\n")
	write("mod/b.go", "package a\n\nfunc B() {}\n")
	write("other.go", "package other\n")
	run("add", ".")
	run("commit", "-q", "-m", "base")
	run("checkout", "-q", "-b", "topic")
	write("mod/a.go", "package a\n\nfunc A() int {\n\treturn 2\n}\nfunc Mid() {}\nfunc Z() int {\n\treturn 2\n}\n")
	run("commit", "-q", "-am", "topic")
	run("checkout", "-q", "main")
	write("mod/m.go", "package a\n") // on main after the fork: not in a diff against the merge-base
	run("add", ".")
	run("commit", "-q", "-m", "main moves")
	run("checkout", "-q", "topic")
	write("mod/c.go", "package a\n")      // untracked
	write("mod/notes.txt", "x\n")         // untracked, not Go
	write("other.go", "package other2\n") // outside dir
	if err := os.Remove(filepath.Join(root, "mod", "b.go")); err != nil {
		t.Fatal(err)
	}

	// User settings that would change the format Run parses.
	run("config", "diff.interHunkContext", "3")
	run("config", "diff.noprefix", "true")
	run("config", "diff.mnemonicPrefix", "true")
	run("config", "diff.external", "no-such-diff-tool")
	run("config", "color.ui", "always")
	run("config", "core.quotePath", "true")

	dir := filepath.Join(root, "mod")
	res, err := Run(context.Background(), dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	want := []File{
		{Path: "a.go", Hunks: []Hunk{{4, 1}, {8, 1}}},
		{Path: "b.go", Deleted: true, Hunks: []Hunk{{0, 0}}},
		{Path: "c.go", New: true},
	}
	if !reflect.DeepEqual(res.Files, want) {
		t.Errorf("files vs main:\ngot  %+v\nwant %+v", res.Files, want)
	}
	if res.Base != "main" || len(res.Commit) != 9 {
		t.Errorf("base %q commit %q", res.Base, res.Commit)
	}

	for _, bad := range []string{"nope", "-p"} {
		if _, err := Run(context.Background(), dir, bad); err == nil {
			t.Errorf("Run(%q) succeeded", bad)
		}
	}
}
