package query

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

// sourceCache reads module files lazily for source snippets and the line
// text shown by refs. It is the only place downstream of internal/index that
// touches the file system. The MCP server reindexes before answering when
// files changed, and every reindex builds a new Engine, so cached lines match
// the graph's line numbers.
type sourceCache struct {
	root  string
	mu    sync.Mutex
	files map[string][]string
}

func newSourceCache(root string) *sourceCache {
	return &sourceCache{root: root, files: map[string][]string{}}
}

func (c *sourceCache) lines(rel string) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if ls, ok := c.files[rel]; ok {
		return ls
	}
	var ls []string
	if c.root != "" && rel != "" {
		if data, err := os.ReadFile(filepath.Join(c.root, filepath.FromSlash(rel))); err == nil {
			ls = strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
		}
	}
	c.files[rel] = ls
	return ls
}

// Lines returns lines from..to (1-based, inclusive) of a module file, or nil
// if the file cannot be read.
func (e *Engine) Lines(rel string, from, to int) []string {
	ls := e.src.lines(rel)
	if from < 1 || from > len(ls) {
		return nil
	}
	return slices.Clone(ls[from-1 : min(to, len(ls))])
}

// Line returns one trimmed source line, cut to max bytes.
func (e *Engine) Line(rel string, n, max int) string {
	ls := e.Lines(rel, n, n)
	if len(ls) == 0 {
		return ""
	}
	s := strings.TrimSpace(ls[0])
	if len(s) > max {
		s = s[:max] + "..."
	}
	return s
}
