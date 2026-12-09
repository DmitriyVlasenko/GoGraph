package shapes

// List is a generic type. Every instantiation maps to the origin
// declarations: shapes.(*List).Push, shapes.List.Len, shapes.List.items.
type List[T any] struct {
	items []T
}

// Push appends v.
func (l *List[T]) Push(v T) { l.items = append(l.items, v) }

// Len reports the number of items.
func (l List[T]) Len() int { return len(l.items) }
