package render

import (
	"strings"
	"testing"
)

func TestEstimateTokens(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want int
	}{
		{"", 0},
		{"a", 1},
		{"abcd", 1},
		{"abcde", 2},
		{strings.Repeat("x", 400), 100},
	} {
		if got := EstimateTokens(tc.in); got != tc.want {
			t.Errorf("EstimateTokens(%d bytes) = %d, want %d", len(tc.in), got, tc.want)
		}
	}
}

func TestWriterFitsWithinBudget(t *testing.T) {
	w := NewWriter(28) // 112 bytes, 40 for the body after the footer reserve
	if !w.Line("method  %s", "shapes.Circle.Area") {
		t.Fatal("first line should fit")
	}
	if got, want := w.String(), "method  shapes.Circle.Area\n"; got != want {
		t.Fatalf("String() = %q, want %q", got, want)
	}
	if w.Omitted() != 0 {
		t.Fatalf("Omitted() = %d, want 0", w.Omitted())
	}
}

func TestWriterTruncatesAndReportsMore(t *testing.T) {
	w := NewWriter(28)            // 40 bytes of body
	w.Line("0123456789012345678") // 20 bytes with newline
	w.Line("0123456789012345678") // 40 bytes: exactly full
	if w.Line("overflow") {       // does not fit
		t.Fatal("line past the budget was accepted")
	}
	w.Line("short") // would fit by size, but nothing is accepted after the first omission
	w.MoreHint("offset=2")

	out := w.String()
	if !strings.HasSuffix(out, "... 2 more (offset=2)\n") {
		t.Fatalf("missing paging footer:\n%s", out)
	}
	if EstimateTokens(out) > 28 {
		t.Fatalf("output with footer exceeds the budget: %d tokens", EstimateTokens(out))
	}
}

// The footer must fit in the reserve even with the longest hint in use.
func TestFooterFitsReserve(t *testing.T) {
	for _, hint := range []string{"offset=99999", "use package or search", "raise limit or lower depth",
		"use search with package=internal/some/deep/pkg"} {
		footer := "... 999999 more (" + hint + ")\n"
		if len(footer) > footerReserve {
			t.Errorf("footer %q is %d bytes, reserve is %d", footer, len(footer), footerReserve)
		}
	}
}

func TestWriterOmitCountsItemsBeyondLimit(t *testing.T) {
	w := NewWriter(100)
	w.Line("a")
	w.Omit(37)
	if got, want := w.String(), "a\n... 37 more (narrow the query)\n"; got != want {
		t.Fatalf("String() = %q, want %q", got, want)
	}
}
