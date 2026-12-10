package shapes

// Depth counts down recursively: a real self-call, which trace must show as
// (recursive) rather than hide.
func Depth(n int) int {
	if n <= 0 {
		return 0
	}
	return 1 + Depth(n-1)
}
