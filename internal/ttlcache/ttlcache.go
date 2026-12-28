// Port of cachetools.TTLCache of cachetools 5.3.1 (rulebook §1). The file NOTICE gives the
// license notice of cachetools.

// Package ttlcache holds a cache whose entries expire, as cachetools.TTLCache.
package ttlcache

import (
	"slices"
	"sync"
	"time"
)

// Cache is a cache of at most a fixed number of values, each of which expires a fixed
// time after its last Put. When a new key finds the cache full, the least recently used
// entry leaves it: Get and Put both count as a use. It is safe for concurrent use.
//
// Make a Cache with New.
type Cache[K comparable, V any] struct {
	size int
	ttl  time.Duration
	now  func() time.Time

	mu sync.Mutex
	// entries is in the order of use, the least recently used entry first. A linear search
	// is enough for the small sizes that the port needs.
	entries []entry[K, V]
}

// entry is one value in a Cache.
type entry[K comparable, V any] struct {
	key   K
	value V
	// expires is the first time at which the entry is no longer in the cache.
	expires time.Time
}

// New returns an empty cache of at most size entries, which is at least 1. An entry
// expires ttl after its last Put. now gives the current time, usually time.Now.
func New[K comparable, V any](
	size int, ttl time.Duration, now func() time.Time,
) *Cache[K, V] {
	return &Cache[K, V]{size: size, ttl: ttl, now: now}
}

// Get returns the value of key and true, or the zero value and false when the cache has no
// value for key or the value expired. A hit does not change the time of expiry.
func (c *Cache[K, V]) Get(key K) (V, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.expire(c.now())
	i := c.index(key)
	if i < 0 {
		var zero V
		return zero, false
	}
	entry := c.entries[i]
	c.entries = append(slices.Delete(c.entries, i, i+1), entry)
	return entry.value, true
}

// Put sets the value of key, which expires after the TTL of the cache. When key is new and
// the cache is full after the removal of the expired entries, the least recently used entry
// leaves the cache.
func (c *Cache[K, V]) Put(key K, value V) {
	c.mu.Lock()
	defer c.mu.Unlock()

	now := c.now()
	c.expire(now)
	if i := c.index(key); i >= 0 {
		c.entries = slices.Delete(c.entries, i, i+1)
	} else if len(c.entries) >= c.size {
		c.entries = slices.Delete(c.entries, 0, 1)
	}
	c.entries = append(c.entries, entry[K, V]{key: key, value: value, expires: now.Add(c.ttl)})
}

// expire removes the entries that expired at now. The caller holds mu.
func (c *Cache[K, V]) expire(now time.Time) {
	c.entries = slices.DeleteFunc(c.entries, func(e entry[K, V]) bool {
		return !now.Before(e.expires)
	})
}

// index returns the position of key in entries, or -1. The caller holds mu.
func (c *Cache[K, V]) index(key K) int {
	return slices.IndexFunc(c.entries, func(e entry[K, V]) bool { return e.key == key })
}

// PORT STATUS: confidence=high todos=0
