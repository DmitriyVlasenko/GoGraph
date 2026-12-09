package shapes

import "testing"

// mockVisitor is a test-only implementation of Visitor.
type mockVisitor struct {
	seen int
}

func (m *mockVisitor) Visit(Shape) error {
	m.seen++
	return nil
}

func TestWalk(t *testing.T) {
	m := &mockVisitor{}
	if err := Walk([]Shape{Circle{R: 1}}, m); err != nil || m.seen != 1 {
		t.Fatalf("Walk: err=%v seen=%d", err, m.seen)
	}
}
