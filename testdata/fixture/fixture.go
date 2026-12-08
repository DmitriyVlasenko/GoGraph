// Package fixture is the module root package. It pins the QName rules for a
// root package, init funcs, blank declarations, consts, vars, aliases and
// named func types. See EXPECTED.md, "QName edge cases".
package fixture

import "example.com/fixture/shapes"

// Version is a package-level constant.
const Version = "0.1.0"

// Default is a package-level variable whose initializer references shapes.
var Default shapes.Shape = shapes.Circle{R: 1}

// Shape is an alias, not a new type.
type Shape = shapes.Shape

// Measure is a named func type with methods; it satisfies shapes.Shape.
type Measure func() float64

// Area calls the receiver itself: a call through a func value.
func (m Measure) Area() float64 { return m() }

// Perimeter is always zero for a Measure.
func (m Measure) Perimeter() float64 { return 0 }

// A blank declaration (compile-time assertion) is not a node.
var _ shapes.Shape = Measure(nil)

var registered []Shape

func init() { registered = append(registered, Default) }

func init() { registered = append(registered, Measure(func() float64 { return 1 })) }
