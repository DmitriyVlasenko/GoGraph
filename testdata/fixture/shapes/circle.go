package shapes

import (
	"fmt"
	"math"
)

// Circle satisfies Shape, Named and fmt.Stringer with value receivers.
type Circle struct {
	R float64
}

// Area returns the area of the circle.
func (c Circle) Area() float64 { return math.Pi * c.R * c.R }

// Perimeter returns the circumference of the circle.
func (c Circle) Perimeter() float64 { return 2 * math.Pi * c.R }

// String implements fmt.Stringer.
func (c Circle) String() string { return fmt.Sprintf("circle(%g)", c.R) }
