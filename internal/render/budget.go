// Package render turns query results into compact, token-budgeted text for
// agents. Output size is the product metric: every MCP tool renders through a
// Writer with an explicit budget (see docs/MCP_TOOLS.md).
package render

import (
	"fmt"
	"strings"
)

// EstimateTokens approximates the token count of s as ceil(bytes/4). It is
// cheap and stable, which is what budgets and golden tests need; the M5
// benchmark uses a real tokenizer.
func EstimateTokens(s string) int { return (len(s) + 3) / 4 }

// Writer accumulates output lines up to a token budget. Once a line does not
// fit, the Writer stops accepting lines, counts the rest as omitted, and
// String appends a footer telling the agent how to get more.
//
// The body is capped below the budget by footerReserve, so that body plus
// footer stays within it.
type Writer struct {
	b        strings.Builder
	maxBytes int
	omitted  int
	nextHint string
}

// footerReserve is the room, in bytes, kept for the "... N more (hint)"
// footer: hints are short, fixed phrases.
const footerReserve = 72

// NewWriter returns a Writer whose output, footer included, holds at most
// maxTokens tokens (as estimated by EstimateTokens).
func NewWriter(maxTokens int) *Writer {
	return &Writer{maxBytes: max(maxTokens*4-footerReserve, 0)}
}

// Line appends one formatted line. It reports false once the budget is
// exhausted; the line is then counted as omitted instead of written.
func (w *Writer) Line(format string, args ...any) bool {
	if w.omitted > 0 {
		w.omitted++
		return false
	}
	line := fmt.Sprintf(format, args...)
	if w.b.Len()+len(line)+1 > w.maxBytes {
		w.omitted++
		return false
	}
	w.b.WriteString(line)
	w.b.WriteByte('\n')
	return true
}

// Omit records n further items that were not written, e.g. list entries
// beyond the caller's limit, so they are reported in the footer.
func (w *Writer) Omit(n int) { w.omitted += n }

// MoreHint sets the paging hint shown in the footer, e.g. "offset=20".
func (w *Writer) MoreHint(hint string) { w.nextHint = hint }

// Omitted returns the number of items that were not written.
func (w *Writer) Omitted() int { return w.omitted }

// String returns the text, followed by a footer if anything was omitted.
func (w *Writer) String() string {
	if w.omitted == 0 {
		return w.b.String()
	}
	hint := w.nextHint
	if hint == "" {
		hint = "narrow the query"
	}
	return fmt.Sprintf("%s... %d more (%s)\n", w.b.String(), w.omitted, hint)
}
