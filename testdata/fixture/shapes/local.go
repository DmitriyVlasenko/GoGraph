package shapes

// Largest uses a local interface type: local types and their methods are not
// nodes, so the call through z has no edge, while best.Area() does.
func Largest(shapes []Shape) Shape {
	type sized interface{ Area() float64 }
	var best Shape
	for _, s := range shapes {
		var z sized = s
		if best == nil || z.Area() > best.Area() {
			best = s
		}
	}
	return best
}
