package shapes_test

import (
	"fmt"

	"example.com/fixture/shapes"
)

// stamp lives in the external test package and implements shapes.Shape
// across the package boundary.
type stamp struct{}

func (stamp) Area() float64      { return 1 }
func (stamp) Perimeter() float64 { return 4 }

func ExampleTotal() {
	fmt.Println(shapes.Total([]shapes.Shape{shapes.Circle{R: 1}, stamp{}}))
	// Output: 4.141592653589793
}
