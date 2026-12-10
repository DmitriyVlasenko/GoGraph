package shapes

import (
	"errors"
	"io"
)

// Handle implements io.ReadCloser. The module never names io.Closer, yet
// Drain calls Close through it, so io.Closer must be an implements target.
type Handle struct {
	closed bool
}

// Read always reports end of input.
func (h *Handle) Read(p []byte) (int, error) { return 0, io.EOF }

// Close fails when called twice.
func (h *Handle) Close() error {
	if h.closed {
		return errors.New("already closed")
	}
	h.closed = true
	return nil
}

// Drain closes rc through io.ReadCloser, whose Close comes from io.Closer.
func Drain(rc io.ReadCloser) error { return rc.Close() }
