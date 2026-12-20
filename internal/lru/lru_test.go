package lru_test

import (
	"fmt"
	"testing"

	"github.com/nevkontakte/microblog.go/internal/lru"
)

func TestCache(t *testing.T) {
	const size = 4
	c := lru.New[string, string](size)
	for i := range size {
		c.Put(fmt.Sprint(i), fmt.Sprint("value ", i))
	}
	if got, ok := c.Get("0"); !ok || got != "value 0" {
		t.Fatalf(`want: Get("0") returns "value 0", true; got: %q, %v`, got, ok)
	}

	// The cache is full. A new entry removes the least recently used one: "1", as the Get
	// above made "0" the most recent.
	c.Put("new", "value new")
	if _, ok := c.Get("1"); ok {
		t.Error(`want: Get("1") returns false, as Put removed "1"; got: true`)
	}
	kept := []string{"0", "2", "3", "new"}
	for _, key := range kept {
		if _, ok := c.Get(key); !ok {
			t.Errorf("want: Get(%q) returns true; got: false", key)
		}
	}

	// A Put of a key that the cache has changes its value and removes nothing.
	c.Put("2", "value 2 again")
	if got, ok := c.Get("2"); !ok || got != "value 2 again" {
		t.Errorf(`want: Get("2") returns "value 2 again", true; got: %q, %v`, got, ok)
	}
	for _, key := range kept {
		if _, ok := c.Get(key); !ok {
			t.Errorf("want: Get(%q) returns true after the second Put of \"2\"; got: false", key)
		}
	}
}
