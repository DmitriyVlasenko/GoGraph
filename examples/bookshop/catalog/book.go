// Package catalog defines the books the shop sells.
package catalog

import (
	"errors"
	"fmt"
)

// Money is an amount in cents.
type Money int64

// String formats m as dollars, e.g. "$12.50".
func (m Money) String() string { return fmt.Sprintf("$%d.%02d", m/100, m%100) }

// Book is one title in the catalog.
type Book struct {
	ID         string
	Title      string
	Author     string
	PriceCents int64
	Stock      int
}

// Price returns the book's price.
func (b Book) Price() Money { return Money(b.PriceCents) }

// ErrNotFound is returned when no book has the requested ID.
var ErrNotFound = errors.New("book not found")

// OutOfStockError reports that fewer copies are left than were requested.
type OutOfStockError struct {
	BookID    string
	Requested int
	Left      int
}

func (e *OutOfStockError) Error() string {
	return fmt.Sprintf("book %s: requested %d, only %d left", e.BookID, e.Requested, e.Left)
}
