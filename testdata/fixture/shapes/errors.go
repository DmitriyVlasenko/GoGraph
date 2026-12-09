package shapes

// ErrNegative reports a negative dimension. *ErrNegative implements the
// universe interface error.
type ErrNegative struct {
	Dim string
}

func (e *ErrNegative) Error() string { return "negative " + e.Dim }
