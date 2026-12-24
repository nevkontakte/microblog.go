package lfu_test

import (
	"testing"

	"github.com/nevkontakte/microblog.go/internal/lfu"
)

func TestCache(t *testing.T) {
	c := lfu.New[string, string](3)
	c.Put("a", "value a")
	c.Put("b", "value b")
	c.Put("c", "value c")
	// "a" and "c" are used twice, "b" once.
	for _, key := range []string{"a", "c"} {
		if _, ok := c.Get(key); !ok {
			t.Fatalf("want: Get(%q) returns true; got: false", key)
		}
	}

	// The cache is full. A new entry removes the least frequently used one: "b".
	c.Put("d", "value d")
	if _, ok := c.Get("b"); ok {
		t.Error(`want: Get("b") returns false, as Put removed "b"; got: true`)
	}

	// "a", "c" and "d" now have 3, 3 and 1 uses after the Gets below, so "d" goes next,
	// though it is the newest.
	for _, key := range []string{"a", "c"} {
		if _, ok := c.Get(key); !ok {
			t.Fatalf("want: Get(%q) returns true; got: false", key)
		}
	}
	c.Put("e", "value e")
	if _, ok := c.Get("d"); ok {
		t.Error(`want: Get("d") returns false, as Put removed "d"; got: true`)
	}

	// A Put of a key that the cache has changes its value and removes nothing.
	c.Put("e", "value e again")
	if got, ok := c.Get("e"); !ok || got != "value e again" {
		t.Errorf(`want: Get("e") returns "value e again", true; got: %q, %v`, got, ok)
	}
	for _, key := range []string{"a", "c"} {
		if _, ok := c.Get(key); !ok {
			t.Errorf("want: Get(%q) returns true after the second Put of \"e\"; got: false", key)
		}
	}
}

// Of entries with equal uses, Put removes the oldest one.
func TestCacheRemovesTheOldestOfEqualEntries(t *testing.T) {
	c := lfu.New[string, int](2)
	c.Put("old", 1)
	c.Put("new", 2)
	c.Put("newest", 3)
	if _, ok := c.Get("old"); ok {
		t.Error(`want: Get("old") returns false, as Put removed "old"; got: true`)
	}
	if _, ok := c.Get("new"); !ok {
		t.Error(`want: Get("new") returns true; got: false`)
	}
}
