// Package lru is a small generic least-recently-used cache.
package lru

import "container/list"

// Cache holds at most Size entries and evicts the least recently used one.
type Cache[K comparable, V any] struct {
	Size  int
	order *list.List
	items map[K]*list.Element
}

type entry[K comparable, V any] struct {
	key K
	val V
}

// New returns an empty cache holding at most size entries.
func New[K comparable, V any](size int) *Cache[K, V] {
	return &Cache[K, V]{Size: size, order: list.New(), items: make(map[K]*list.Element)}
}

// Get returns the cached value for k and marks it recently used.
func (c *Cache[K, V]) Get(k K) (V, bool) {
	if el, ok := c.items[k]; ok {
		c.order.MoveToFront(el)
		return el.Value.(entry[K, V]).val, true
	}
	var zero V
	return zero, false
}

// Put stores v under k, evicting the oldest entry when full.
func (c *Cache[K, V]) Put(k K, v V) {
	if el, ok := c.items[k]; ok {
		el.Value = entry[K, V]{k, v}
		c.order.MoveToFront(el)
		return
	}
	c.items[k] = c.order.PushFront(entry[K, V]{k, v})
	if c.order.Len() > c.Size {
		oldest := c.order.Back()
		c.order.Remove(oldest)
		delete(c.items, oldest.Value.(entry[K, V]).key)
	}
}

// Delete removes k from the cache.
func (c *Cache[K, V]) Delete(k K) {
	if el, ok := c.items[k]; ok {
		c.order.Remove(el)
		delete(c.items, k)
	}
}
