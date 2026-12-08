package shapes

// Square satisfies Shape only through *Square (pointer receivers).
type Square struct {
	Side float64
}

// Area returns the area of the square.
func (s *Square) Area() float64 { return s.Side * s.Side }

// Perimeter returns the perimeter of the square.
func (s *Square) Perimeter() float64 { return 4 * s.Side }

// Scale multiplies the side by k.
func (s *Square) Scale(k float64) { s.Side *= k }
