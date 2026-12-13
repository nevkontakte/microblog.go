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
		t.Fatalf(`want: get("0") returns "value 0", true; got: %q, %v`, got, ok)
	}

	// The cache is full. A new entry removes the least recently used one: "1", as the get
	// above made "0" the most recent.
	c.put("new", "value new")
	if _, ok := c.get("1"); ok {
		t.Error(`want: get("1") returns false, as put evicted "1"; got: true`)
	}
	kept := []string{"0", "2", "new"}
	for _, key := range kept {
		if _, ok := c.get(key); !ok {
			t.Errorf("want: get(%q) returns true; got: false", key)
		}
	}
	if got := c.order.Len(); got != highlightCacheSize {
		t.Errorf("want: the cache has %d entries; got: %d", highlightCacheSize, got)
	}
}
