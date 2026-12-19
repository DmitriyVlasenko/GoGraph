// Package boxes holds generic interfaces and generic types that implement
// interfaces.
package boxes

// Getter is a generic interface.
type Getter[T any] interface{ Get() T }

// Cell mentions its type parameter in two methods.
type Cell[T any] interface {
	Getter[T]
	Set(T)
}

// Keyed restricts its type argument.
type Keyed[K comparable] interface{ Key() K }

// IntGetter is not generic.
type IntGetter interface{ Get() int }

// Sizer is not generic. shapes.List satisfies it for every type argument.
type Sizer interface{ Len() int }

// IntBox implements Getter[int].
type IntBox struct{}

// Get returns the value.
func (IntBox) Get() int { return 1 }

// Box implements Getter[T] for every T, and IntGetter only as Box[int].
type Box[T any] struct{ v T }

// Get returns the value.
func (b Box[T]) Get() T { return b.v }

// Set replaces the value.
func (b *Box[T]) Set(v T) { b.v = v }

// Mixed has both methods of Cell, but no single T fits them.
type Mixed struct{}

// Get returns an int.
func (Mixed) Get() int { return 0 }

// Set takes a string.
func (Mixed) Set(string) {}

// FuncKey returns a func, which is not comparable, so it is not a Keyed.
type FuncKey struct{}

// Key returns a func.
func (FuncKey) Key() func() { return nil }

// Read calls Get through an instantiated interface. Nothing calls Read, so
// the call site stays unresolved.
func Read(g Getter[int]) int { return g.Get() }
