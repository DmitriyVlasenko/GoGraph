// Command demo exercises package shapes so the fixture has cross-package edges.
package main

import (
	"fmt"

	"example.com/fixture/shapes"
)

func main() {
	r := &shapes.Registry{}
	r.Add(shapes.Circle{R: 1})
	sq := &shapes.Square{Side: 2}
	sq.Scale(2)
	r.Add(sq)
	fmt.Println(shapes.Total([]shapes.Shape{shapes.Circle{R: 2}, sq}))
	labels := shapes.Map([]shapes.Shape{shapes.Circle{R: 3}}, func(s shapes.Shape) string {
		return fmt.Sprint(s.Area())
	})
	fmt.Println(labels, r.Areas())
}
