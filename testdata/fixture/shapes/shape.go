// Package shapes is a fixture: every construct here is asserted by gograph's
// golden tests. Change it together with testdata/fixture/EXPECTED.md.
package shapes

import "fmt"

// Shape is satisfied implicitly by Circle (value receivers) and *Square
// (pointer receivers).
type Shape interface {
	Area() float64
	Perimeter() float64
}

// Named embeds Shape and fmt.Stringer; only Circle satisfies it.
type Named interface {
	Shape
	fmt.Stringer
}

// Total sums areas through the interface: a dynamic call site.
func Total(shapes []Shape) float64 {
	var sum float64
	for _, s := range shapes {
		sum += s.Area()
	}
	return sum
}
