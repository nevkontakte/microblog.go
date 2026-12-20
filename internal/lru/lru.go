// Package lru is the cache that functools.lru_cache makes in the original.
package lru

import (
	"container/list"
	"sync"
)

// Cache keeps the values of the most recently used keys, up to its size. A Put that goes over
// the size removes the least recently used entry. It is safe for concurrent use.
type Cache[K comparable, V any] struct {
	mu      sync.Mutex
	size    int
	entries map[K]*list.Element
	order   *list.List // The front is the most recent entry.
}

type entry[K comparable, V any] struct {
	key   K
	value V
}

// New makes a cache of size entries, as @lru_cache(maxsize=size) does. A size of 0 or less
// gives a cache that keeps nothing, as maxsize=0 does.
func New[K comparable, V any](size int) *Cache[K, V] {
	return &Cache[K, V]{size: size, entries: map[K]*list.Element{}, order: list.New()}
}

// Get gives the value of key, and false when the cache does not have it. It makes key the most
// recently used entry.
func (c *Cache[K, V]) Get(key K) (V, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[key]
	if !ok {
		var zero V
		return zero, false
	}
	c.order.MoveToFront(e)
	return e.Value.(*entry[K, V]).value, true
}

// Put sets the value of key, and makes key the most recently used entry.
func (c *Cache[K, V]) Put(key K, value V) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.entries[key]; ok {
		e.Value.(*entry[K, V]).value = value
		c.order.MoveToFront(e)
		return
	}
	c.entries[key] = c.order.PushFront(&entry[K, V]{key, value})
	if c.order.Len() > c.size {
		oldest := c.order.Back()
		c.order.Remove(oldest)
		delete(c.entries, oldest.Value.(*entry[K, V]).key)
	}
}
