// Package memory is an in-memory store.Repository.
package memory

import (
	"context"
	"sort"
	"sync"

	"example.com/bookshop/catalog"
)

// Memory keeps books in a map guarded by a mutex.
type Memory struct {
	mu    sync.RWMutex
	books map[string]catalog.Book
}

// New returns a store seeded with books.
func New(books ...catalog.Book) *Memory {
	m := &Memory{books: make(map[string]catalog.Book)}
	for _, b := range books {
		m.books[b.ID] = b
	}
	return m
}

// Get returns the book with the given ID.
func (m *Memory) Get(ctx context.Context, id string) (catalog.Book, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	b, ok := m.books[id]
	if !ok {
		return catalog.Book{}, catalog.ErrNotFound
	}
	return b, nil
}

// Save stores b, replacing any book with the same ID.
func (m *Memory) Save(ctx context.Context, b catalog.Book) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.books[b.ID] = b
	return nil
}

// List returns all books sorted by title.
func (m *Memory) List(ctx context.Context) ([]catalog.Book, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]catalog.Book, 0, len(m.books))
	for _, b := range m.books {
		out = append(out, b)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Title < out[j].Title })
	return out, nil
}
