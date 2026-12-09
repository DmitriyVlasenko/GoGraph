package shapes

// Visitor's method mentions a module type (Shape), so implements must compare
// types from the right type-checking universe. It is implemented in another
// package (cmd/demo) and by a test-only mock (visit_test.go).
type Visitor interface {
	Visit(s Shape) error
}

// Walk calls v for every shape and stops at the first error.
func Walk(shapes []Shape, v Visitor) error {
	for _, s := range shapes {
		if err := v.Visit(s); err != nil {
			return err
		}
	}
	return nil
}
