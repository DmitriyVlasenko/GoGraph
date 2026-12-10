// Package store defines how books are persisted.
package store

import (
	"context"

	"example.com/bookshop/catalog"
)

// Repository loads and saves books.
type Repository interface {
	Get(ctx context.Context, id string) (catalog.Book, error)
	Save(ctx context.Context, b catalog.Book) error
	List(ctx context.Context) ([]catalog.Book, error)
}
