package main

// pick returns the element that less ranks first.
func pick(xs []float64, less func(a, b float64) bool) float64 {
	best := xs[0]
	for _, x := range xs[1:] {
		if less(x, best) {
			best = x
		}
	}
	return best
}

// smaller is never called directly: it is passed to pick as a value, so its
// callers trace shows smallest as a [ref].
func smaller(a, b float64) bool { return a < b }

func smallest(xs []float64) float64 { return pick(xs, smaller) }
