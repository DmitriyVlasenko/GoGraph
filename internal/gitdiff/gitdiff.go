// Package gitdiff reads which lines of a git working tree changed since a
// base commit, for impact diff=. It runs git and parses its zero-context
// unified diff; it knows nothing about Go or the graph.
package gitdiff

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
)

// Hunk is a changed range on the new side: lines Start..Start+Count-1. A
// Count of 0 is a deletion between lines Start and Start+1.
type Hunk struct {
	Start, Count int
}

// File is one changed file.
type File struct {
	Path    string // new path (old path if Deleted), slash-separated, relative to the directory git ran in
	Deleted bool   // the file no longer exists
	New     bool   // the file is untracked: every line is new, Hunks is empty
	Hunks   []Hunk
}

// Result is the change set of a working tree against a base.
type Result struct {
	Base   string // the ref as given
	Commit string // the merge-base of Base and HEAD, abbreviated
	Files  []File
}

var hunkHeader = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@`)

// Parse reads the output of git diff with the a/ and b/ prefixes. Renames
// must be off (--no-renames): a renamed file is then a deletion and an
// addition. Lines inside a hunk are counted, so a removed line that itself
// starts with "--- " is not taken for a file header.
func Parse(text string) ([]File, error) {
	var files []File
	var cur *File
	oldLeft, newLeft := 0, 0 // lines still to come in the current hunk
	var oldPath string
	for n, line := range strings.Split(text, "\n") {
		if oldLeft > 0 || newLeft > 0 {
			switch {
			case strings.HasPrefix(line, "-"):
				oldLeft--
			case strings.HasPrefix(line, "+"):
				newLeft--
			case strings.HasPrefix(line, " "):
				oldLeft--
				newLeft--
			case strings.HasPrefix(line, `\`): // "\ No newline at end of file"
			default:
				return nil, fmt.Errorf("diff line %d: hunk ends early", n+1)
			}
			continue
		}
		switch {
		case strings.HasPrefix(line, "diff --git "):
			files = append(files, File{Path: gitLinePath(line)})
			cur = &files[len(files)-1]
			oldPath = ""
		case cur == nil:
			continue
		case strings.HasPrefix(line, "--- "):
			oldPath = headerPath(line[4:], "a/")
		case strings.HasPrefix(line, "+++ "):
			if p := headerPath(line[4:], "b/"); p != "" {
				cur.Path = p
			} else {
				cur.Deleted = true
				if oldPath != "" {
					cur.Path = oldPath
				}
			}
		case strings.HasPrefix(line, "deleted file mode"):
			cur.Deleted = true
		case strings.HasPrefix(line, "@@ "):
			m := hunkHeader.FindStringSubmatch(line)
			if m == nil {
				return nil, fmt.Errorf("diff line %d: bad hunk header %q", n+1, line)
			}
			oldLeft = count(m[2])
			newLeft = count(m[4])
			start, _ := strconv.Atoi(m[3])
			cur.Hunks = append(cur.Hunks, Hunk{Start: start, Count: newLeft})
		}
	}
	return files, nil
}

// count reads a hunk length; an omitted length means 1.
func count(s string) int {
	if s == "" {
		return 1
	}
	n, _ := strconv.Atoi(s)
	return n
}

// headerPath returns the path of a "--- " or "+++ " line without its
// prefix, or "" for /dev/null. git ends the name with a tab when it holds a
// space, and C-quotes names with special characters; a stray CR from a
// CRLF checkout of a saved patch is dropped too.
func headerPath(s, prefix string) string {
	s = strings.TrimRight(s, "\t\r")
	if s == "/dev/null" {
		return ""
	}
	if strings.HasPrefix(s, `"`) {
		if u, err := strconv.Unquote(s); err == nil {
			s = u
		}
	}
	return strings.TrimPrefix(s, prefix)
}

// gitLinePath guesses the path from "diff --git a/X b/X", which is all a
// binary or empty file gets. The header lines that follow, when present,
// replace it.
func gitLinePath(line string) string {
	rest := strings.TrimRight(strings.TrimPrefix(line, "diff --git "), "\r")
	if i := strings.LastIndex(rest, " b/"); i >= 0 {
		return rest[i+3:]
	}
	return rest
}

// refPattern admits branch, tag and remote names, hashes, @ and the ~ ^ @{}
// suffixes, but never a leading '-' (an option to git) or a range.
var refPattern = regexp.MustCompile(`^[A-Za-z0-9_@][A-Za-z0-9_./@{}^~+-]*$`)

// ValidRef reports whether ref may be passed to git as a base.
func ValidRef(ref string) bool {
	return len(ref) <= 200 && refPattern.MatchString(ref) && !strings.Contains(ref, "..")
}

// Run diffs the working tree in dir against the merge-base of base and HEAD,
// so that a branch name means "what this branch changed", and lists
// untracked .go files as new. Paths are relative to dir. The flags pin the
// format against user config (prefixes, colour, external tools, merged
// hunks); TestRun sets those.
func Run(ctx context.Context, dir, base string) (Result, error) {
	if !ValidRef(base) {
		return Result{}, fmt.Errorf("diff: %q is not a git ref; pass e.g. HEAD or main", base)
	}
	// Each git process costs tens of milliseconds on Windows: list untracked
	// files while the merge-base and the diff run.
	type output struct {
		text string
		err  error
	}
	untracked := make(chan output, 1)
	go func() {
		text, err := git(ctx, dir, "ls-files", "-z", "--others", "--exclude-standard", "--", "*.go")
		untracked <- output{text, err}
	}()
	mb, err := git(ctx, dir, "merge-base", base, "HEAD")
	if err != nil {
		return Result{}, err
	}
	commit := strings.TrimSpace(mb)
	out, err := git(ctx, dir, "-c", "core.quotePath=false", "diff", "-U0", "--inter-hunk-context=0", "--no-color", "--no-ext-diff",
		"--no-textconv", "--no-renames", "--relative", "--src-prefix=a/", "--dst-prefix=b/", commit, "--")
	if err != nil {
		return Result{}, err
	}
	files, err := Parse(out)
	if err != nil {
		return Result{}, err
	}
	u := <-untracked
	if u.err != nil {
		return Result{}, u.err
	}
	for _, p := range strings.Split(u.text, "\x00") {
		if p != "" {
			files = append(files, File{Path: p, New: true})
		}
	}
	return Result{Base: base, Commit: commit[:min(len(commit), 9)], Files: files}, nil
}

func git(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return "", errors.New("diff: git is not installed or not on PATH")
		}
		msg := strings.TrimSpace(stderr.String())
		if i := strings.IndexByte(msg, '\n'); i >= 0 {
			msg = msg[:i]
		}
		if msg == "" {
			msg = err.Error()
		}
		sub := args[0]
		if sub == "-c" && len(args) > 2 {
			sub = args[2]
		}
		return "", fmt.Errorf("diff: git %s: %s", sub, msg)
	}
	return stdout.String(), nil
}
