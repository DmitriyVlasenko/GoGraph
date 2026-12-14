package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/DmitriyVlasenko/GoGraph/internal/index"
	"github.com/DmitriyVlasenko/GoGraph/internal/version"
)

// agentSnippet is optional text for CLAUDE.md or AGENTS.md. Such files are
// paid for on every agent turn, and the server already sends its own
// instructions, so it says one thing: reach for the graph before grep.
const agentSnippet = `## Go code
For Go symbols, use the %[1]s MCP tools before grep or reading files: search, symbol,
trace (callers/callees), implements, refs, impact (diff=HEAD for your own edits), package,
overview. Answers come from the Go type checker and include _test code.
`

// cmdInstall adds the MCP server to the project .mcp.json in the current
// directory, the folder Claude Code is opened in, and prints what other
// clients and agent instruction files need.
func cmdInstall(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("install", flag.ContinueOnError)
	flags.SetOutput(stderr)
	force := flags.Bool("force", false, "replace a "+version.Name+" entry that runs something else")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	dir, ok := oneDir(flags, "install", stderr)
	if !ok {
		return 2
	}
	fail := func(err error) int {
		fmt.Fprintf(stderr, "%s install: %v\n", version.Name, err)
		return 1
	}
	project, err := os.Getwd()
	if err != nil {
		return fail(err)
	}
	exe, err := os.Executable()
	if err != nil {
		return fail(err)
	}
	r, err := installMCP(project, dir, exe, exec.LookPath, *force)
	if err != nil {
		return fail(err)
	}
	line := strings.Join(append([]string{r.Command}, r.Args...), " ")
	switch r.Status {
	case "unchanged":
		fmt.Fprintf(stdout, ".mcp.json already runs %s\n", line)
	case "updated":
		fmt.Fprintf(stdout, "updated .mcp.json: %s (was: %s)\n", line, r.Old)
	default:
		fmt.Fprintf(stdout, "%s .mcp.json: %s\n", r.Status, line)
	}
	if !r.Shared {
		fmt.Fprintf(stdout, "note: this binary is not the %s found on PATH, so .mcp.json names it by full path, which works on this machine only\n", version.Name)
	}
	fmt.Fprintf(stdout, "\nNext: restart Claude Code in this folder and approve the %q project server.\n", version.Name)
	fmt.Fprintf(stdout, "\nOther MCP clients (stdio): command %q, args [\"mcp\", %q]\n", r.AbsCommand, r.Module)
	fmt.Fprintf(stdout, "\nOptional, for CLAUDE.md or AGENTS.md (the server also sends its own instructions):\n\n")
	fmt.Fprintf(stdout, agentSnippet, version.Name)
	return 0
}

// installed is what installMCP did.
type installed struct {
	Status     string   // created (the file), added (the entry), updated or unchanged
	Command    string   // the command .mcp.json runs: the bare name when it is this binary on PATH
	Args       []string // mcp and the directory, relative to the project
	Shared     bool     // Command works on any machine with the binary on PATH
	Old        string   // the replaced command line, for "updated"
	AbsCommand string   // this binary's full path, for clients that do not start in the project
	Module     string   // the module directory's full path
}

// installMCP writes the gograph server into project/.mcp.json, running
// "mcp dir" from the project. Other servers and keys are kept. An entry that
// runs something else is replaced only with force; malformed JSON is never
// touched. lookPath is exec.LookPath outside tests.
func installMCP(project, dir, exe string, lookPath func(string) (string, error), force bool) (installed, error) {
	var r installed
	if isGoRunBuild(exe) {
		return r, fmt.Errorf("this is a temporary go run build; build or install %s first and run install with that binary", version.Name)
	}
	target := dir
	if !filepath.IsAbs(target) {
		target = filepath.Join(project, target)
	}
	if _, err := index.FindModuleRoot(target); err != nil {
		return r, fmt.Errorf("no go.mod in %s or above: pass a directory of a Go module", dir)
	}
	arg := "."
	if rel, err := filepath.Rel(project, target); err != nil {
		arg = filepath.ToSlash(target)
	} else if rel != "." {
		arg = filepath.ToSlash(rel)
	}
	r.Args = []string{"mcp", arg}
	r.AbsCommand, r.Module = exe, target
	r.Command = exe
	if p, err := lookPath(version.Name); err == nil && sameFile(p, exe) {
		r.Command, r.Shared = version.Name, true
	}

	path := filepath.Join(project, ".mcp.json")
	top := map[string]json.RawMessage{}
	servers := map[string]json.RawMessage{}
	r.Status = "created"
	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return r, err
	default:
		r.Status = "added"
		if err := json.Unmarshal(data, &top); err != nil {
			return r, fmt.Errorf(".mcp.json is not a JSON object (%v); fix it or move it away", err)
		}
		if raw, ok := top["mcpServers"]; ok {
			if err := json.Unmarshal(raw, &servers); err != nil {
				return r, fmt.Errorf(".mcp.json: mcpServers is not an object (%v)", err)
			}
		}
	}
	entry, err := json.Marshal(struct {
		Command string   `json:"command"`
		Args    []string `json:"args"`
	}{r.Command, r.Args})
	if err != nil {
		return r, err
	}
	if old, ok := servers[version.Name]; ok {
		if sameJSON(old, entry) {
			r.Status = "unchanged"
			return r, nil
		}
		r.Old = commandLine(old)
		if !force {
			return r, fmt.Errorf(".mcp.json already has a %s entry that runs %s; pass --force to make it %s",
				version.Name, r.Old, strings.Join(append([]string{r.Command}, r.Args...), " "))
		}
		r.Status = "updated"
	}
	servers[version.Name] = entry
	if top["mcpServers"], err = json.Marshal(servers); err != nil {
		return r, err
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(top); err != nil {
		return r, err
	}
	return r, writeAtomic(path, buf.Bytes())
}

// isGoRunBuild reports whether exe lives in a go-build temporary directory,
// which go run deletes when it exits.
func isGoRunBuild(exe string) bool {
	for _, part := range strings.Split(filepath.ToSlash(exe), "/") {
		if strings.HasPrefix(part, "go-build") {
			return true
		}
	}
	return false
}

func sameFile(a, b string) bool {
	sa, err := os.Stat(a)
	if err != nil {
		return false
	}
	sb, err := os.Stat(b)
	return err == nil && os.SameFile(sa, sb)
}

func sameJSON(a, b []byte) bool {
	var va, vb any
	return json.Unmarshal(a, &va) == nil && json.Unmarshal(b, &vb) == nil && reflect.DeepEqual(va, vb)
}

// commandLine renders an existing server entry as "command args...".
func commandLine(raw json.RawMessage) string {
	var e struct {
		Command string   `json:"command"`
		Args    []string `json:"args"`
	}
	if json.Unmarshal(raw, &e) != nil || e.Command == "" {
		return string(raw)
	}
	return strings.Join(append([]string{e.Command}, e.Args...), " ")
}

// writeAtomic replaces path with data, so that a failure leaves the old file.
func writeAtomic(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".mcp.json.*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, werr := f.Write(data)
	cerr := f.Close()
	if err := errors.Join(werr, cerr, os.Chmod(tmp, 0o644)); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
