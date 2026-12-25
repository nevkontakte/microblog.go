// Package lfu is the cache that cachetools.LFUCache makes in the original.
package lfu

import "sync"

// Cache keeps the values of the most frequently used keys, up to its size. A Put of a new
// key into a full cache removes the least frequently used entry, and of equal entries the
// oldest one. It is safe for concurrent use.
type Cache[K comparable, V any] struct {
	mu      sync.Mutex
	size    int
	entries map[K]*entry[V]
	added   int // The number of entries ever added.
}

type entry[V any] struct {
	value V
	uses  int // The number of Get and Put calls of the key.
	added int // The position of the entry in the order of addition.
}

// New makes a cache of size entries, as LFUCache(maxsize=size) does. size must be more
// than 0.
func New[K comparable, V any](size int) *Cache[K, V] {
	return &Cache[K, V]{size: size, entries: map[K]*entry[V]{}}
}

// Get gives the value of key, and false when the cache does not have it. It counts a use
// of key.
func (c *Cache[K, V]) Get(key K) (V, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[key]
	if !ok {
		var zero V
		return zero, false
	}
	e.uses++
	return e.value, true
}

// Put sets the value of key, and counts a use of key. When key is new and the cache is
// full, it first removes the least frequently used entry.
func (c *Cache[K, V]) Put(key K, value V) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.entries[key]; ok {
		e.value = value
		e.uses++
		return
	}
	if len(c.entries) >= c.size {
		c.evict()
	}
	c.added++
	c.entries[key] = &entry[V]{value: value, uses: 1, added: c.added}
}

// evict removes the least frequently used entry. The caller holds c.mu.
func (c *Cache[K, V]) evict() {
	var victimKey K
	var victim *entry[V]
	for key, e := range c.entries {
		if victim == nil || e.uses < victim.uses ||
			e.uses == victim.uses && e.added < victim.added {
			victimKey, victim = key, e
		}
	}
	delete(c.entries, victimKey)
}
