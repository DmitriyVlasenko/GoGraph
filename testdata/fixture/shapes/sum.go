package shapes

// SumAreas calls Area through a type parameter. Each instantiation calls its
// type argument's method directly, so the call is resolved per
// instantiation, like a call through an interface.
func SumAreas[S Shape](xs []S) float64 {
	var sum float64
	for _, x := range xs {
		sum += x.Area()
	}
	return sum
}
