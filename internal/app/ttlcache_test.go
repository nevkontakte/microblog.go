// Port of cachetools.TTLCache (rulebook §1).

package app_test

import (
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/nevkontakte/microblog.go/internal/app"
)

func TestTTLCache(t *testing.T) {
	// step is one call of the cache, after a wait on the clock of the test.
	type step struct {
		wait time.Duration
		// put is the key to set, with value as its value. When it is empty, the step gets
		// the key get.
		put   string
		value int
		get   string
		// wantValue and wantOK are the results of Get.
		wantValue int
		wantOK    bool
	}

	const ttl = 5 * time.Minute
	tests := []struct {
		name  string
		steps []step
	}{
		{name: "hit", steps: []step{
			{put: "a", value: 1},
			{wait: ttl - time.Nanosecond, get: "a", wantValue: 1, wantOK: true},
		}},
		{name: "miss", steps: []step{
			{put: "a", value: 1},
			{get: "b"},
		}},
		{name: "expiry, which a hit does not delay", steps: []step{
			{put: "a", value: 1},
			{wait: ttl - time.Second, get: "a", wantValue: 1, wantOK: true},
			{wait: time.Second, get: "a"},
		}},
		{name: "eviction of the least recently used entry when full", steps: []step{
			{put: "a", value: 1},
			{put: "b", value: 2},
			{get: "a", wantValue: 1, wantOK: true},
			{put: "c", value: 3},
			{get: "b"},
			{get: "a", wantValue: 1, wantOK: true},
			{get: "c", wantValue: 3, wantOK: true},
		}},
		{name: "no eviction when a full cache gets a known key", steps: []step{
			{put: "a", value: 1},
			{put: "b", value: 2},
			{put: "b", value: 3},
			{get: "a", wantValue: 1, wantOK: true},
			{get: "b", wantValue: 3, wantOK: true},
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			now := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
			cache := app.NewTTLCache[string, int](2, ttl, func() time.Time { return now })
			for i, s := range tt.steps {
				now = now.Add(s.wait)
				if s.put != "" {
					cache.Put(s.put, s.value)
					continue
				}
				value, ok := cache.Get(s.get)
				if diff := cmp.Diff(s.wantValue, value); diff != "" {
					t.Errorf("step %d: app.TTLCache.Get(%q) returned diff (-want,+got):\n%s", i, s.get, diff)
				}
				if ok != s.wantOK {
					t.Errorf("step %d: want: app.TTLCache.Get(%q) returns ok=%t; got: %t", i, s.get, s.wantOK, ok)
				}
			}
		})
	}
}

// PORT STATUS: confidence=high todos=0
