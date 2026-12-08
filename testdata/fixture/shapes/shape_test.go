package shapes

import "testing"

func TestTotal(t *testing.T) {
	got := Total([]Shape{&Square{Side: 2}})
	if got != 4 {
		t.Fatalf("Total = %v, want 4", got)
	}
}
