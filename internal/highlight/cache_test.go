package highlight

import (
	"container/list"
	"fmt"
	"testing"
)

func TestHighlightCache(t *testing.T) {
	c := &lruCache{entries: map[string]*list.Element{}, order: list.New()}
	for i := range highlightCacheSize {
		c.put(fmt.Sprint(i), fmt.Sprint("value ", i))
	}
	if got, ok := c.get("0"); !ok || got != "value 0" {
		t.Fatalf(`get("0") = %q, %v; want "value 0", true`, got, ok)
	}

	// The cache is full. A new entry removes the least recently used one: "1", as the get
	// above made "0" the most recent.
	c.put("new", "value new")
	if _, ok := c.get("1"); ok {
		t.Error(`"1" is still in the cache`)
	}
	for _, key := range []string{"0", "2", "new"} {
		if _, ok := c.get(key); !ok {
			t.Errorf("%q is not in the cache", key)
		}
	}
	if got := c.order.Len(); got != highlightCacheSize {
		t.Errorf("the cache has %d entries, want %d", got, highlightCacheSize)
	}
}
