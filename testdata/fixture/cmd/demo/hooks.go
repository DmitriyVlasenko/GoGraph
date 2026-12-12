package main

import "example.com/fixture/shapes"

// Dynamic calls outside ordinary function bodies: in package-level var
// initializers and in an init func. Each maps to its declaration by source
// position (EXPECTED.md, "Dynamic calls").

// unitArea calls Area through the interface while the package initializes.
var unitArea = shapes.Shape(shapes.Circle{R: 1}).Area()

// circleAreas instantiates SumAreas with Circle only.
var circleAreas = shapes.SumAreas([]shapes.Circle{{R: 2}})

func init() {
	var s shapes.Shape = &shapes.Square{Side: 1}
	_ = s.Area()
}

// visitors stores a *printer as a Visitor, so CHA, which goes by types alone,
// lets Walk call printer.Visit. VTA follows values: no printer ever reaches
// Walk.
var visitors = []shapes.Visitor{&printer{}}
