package main

import "example.com/fixture/shapes"

// printer implements shapes.Visitor from another package.
type printer struct {
	n int
}

func (p *printer) Visit(s shapes.Shape) error {
	p.n++
	return nil
}
