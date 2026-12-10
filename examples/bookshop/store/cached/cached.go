// Package cached puts an LRU cache in front of another store.Repository.
package cached

import (
	"context"

	"example.com/bookshop/catalog"
	"example.com/bookshop/internal/lru"
	"example.com/bookshop/store"
)

// Cached serves reads from a cache and writes through to the next store.
type Cached struct {
	next  store.Repository
	cache *lru.Cache[string, catalog.Book]
}

// Wrap returns a Cached in front of next.
func Wrap(next store.Repository, size int) *Cached {
	return &Cached{next: next, cache: lru.New[string, catalog.Book](size)}
}

// Get returns the book from the cache, or from the next store.
func (c *Cached) Get(ctx context.Context, id string) (catalog.Book, error) {
	if b, ok := c.cache.Get(id); ok {
		return b, nil
	}
	b, err := c.next.Get(ctx, id)
	if err != nil {
		return catalog.Book{}, err
	}
	c.cache.Put(id, b)
	return b, nil
}

// Save writes through and refreshes the cache.
func (c *Cached) Save(ctx context.Context, b catalog.Book) error {
	if err := c.next.Save(ctx, b); err != nil {
		c.cache.Delete(b.ID)
		return err
	}
	c.cache.Put(b.ID, b)
	return nil
}

// List is not cached.
func (c *Cached) List(ctx context.Context) ([]catalog.Book, error) {
	return c.next.List(ctx)
}
