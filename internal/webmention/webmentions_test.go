package webmention_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"

	"github.com/nevkontakte/microblog.go/internal/config"
	"github.com/nevkontakte/microblog.go/internal/urlcheck"
	"github.com/nevkontakte/microblog.go/internal/webmention"
)

// page is the answer of the test server for the page whose endpoint the test discovers.
type page struct {
	status int
	link   string // the Link header, or ""
	body   string
}

// newPageServer serves p at /page and returns the URL of the page. In the header and the
// body, ORIGIN stands for the origin of the server.
func newPageServer(t *testing.T, p page) (pageURL, origin string) {
	t.Helper()
	// urlcheck.CheckURL refuses the loopback address of the server, except in debug mode.
	config.Debug = true
	t.Cleanup(func() { config.Debug = false })

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/page" {
			http.NotFound(w, r)
			return
		}
		if p.link != "" {
			w.Header().Set("Link", strings.ReplaceAll(p.link, "ORIGIN", origin))
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(p.status)
		w.Write([]byte(strings.ReplaceAll(p.body, "ORIGIN", origin)))
	}))
	t.Cleanup(srv.Close)
	origin = srv.URL
	return srv.URL + "/page", origin
}

func TestDiscoverWebmentionEndpoint(t *testing.T) {
	tests := []struct {
		name string
		page page
		// want has ORIGIN in place of the origin of the server.
		want string
	}{
		{"absolute URL in the Link header", page{200, `<ORIGIN/wm>; rel="webmention"`, ""}, "ORIGIN/wm"},
		{"relative URL in the Link header", page{200, `</wm>; rel="webmention"`, ""}, "ORIGIN/wm"},
		{"rel with more values in the Link header", page{200, `</other>; rel="me", </wm>; rel="webmention nofollow"`, ""}, "ORIGIN/wm"},
		{"Link header before the HTML", page{200, `</header>; rel="webmention"`, `<link rel="webmention" href="/html">`}, "ORIGIN/header"},
		{"link element", page{200, "", `<html><head><link rel="webmention" href="/wm"></head></html>`}, "ORIGIN/wm"},
		{"a element", page{200, "", `<p><a rel="webmention" href="/wm">endpoint</a></p>`}, "ORIGIN/wm"},
		{"rel with more values in the HTML", page{200, "", `<link rel="nofollow webmention" href="/wm">`}, "ORIGIN/wm"},
		{"first element in document order", page{200, "", `<a rel="webmention" href="/first"></a><link rel="webmention" href="/second">`}, "ORIGIN/first"},
		{"element without href is skipped", page{200, "", `<link rel="webmention"><a rel="webmention" href="/wm"></a>`}, "ORIGIN/wm"},
		// The original gives the origin. MakeAbs resolves the reference (ADR 0048).
		{"empty href gives the page", page{200, "", `<link rel="webmention" href="">`}, "ORIGIN/page"},
		{"link in noscript", page{200, "", `<noscript><link rel="webmention" href="/wm"></noscript>`}, "ORIGIN/wm"},
		{"first of repeated attributes", page{200, "", `<link rel="webmention" href="/first" href="/second">`}, "ORIGIN/first"},
		{"no endpoint", page{200, "", `<link rel="me" href="/me">`}, ""},
		{"page not found", page{404, `</wm>; rel="webmention"`, ""}, ""},
		// MakeAbs keeps an absolute URL as it is, and CheckURL refuses its scheme.
		{"endpoint that CheckURL refuses", page{200, `<httpx://example.com/wm>; rel="webmention"`, ""}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pageURL, origin := newPageServer(t, tt.page)
			want := strings.ReplaceAll(tt.want, "ORIGIN", origin)

			got, err := webmention.DiscoverWebmentionEndpoint(context.Background(), pageURL)
			if err != nil {
				t.Fatalf("want: DiscoverWebmentionEndpoint(%q) returns no error; got: %v", pageURL, err)
			}
			if got != want {
				t.Errorf("want: DiscoverWebmentionEndpoint(%q) returns %q; got: %q", pageURL, want, got)
			}
		})
	}
}

func TestDiscoverWebmentionEndpointRefusedURL(t *testing.T) {
	const pageURL = "ftp://example.com/page"
	_, err := webmention.DiscoverWebmentionEndpoint(context.Background(), pageURL)
	var invalid *urlcheck.InvalidURLError
	if !errors.As(err, &invalid) {
		t.Errorf("want: DiscoverWebmentionEndpoint(%q) returns an InvalidURLError; got: %v", pageURL, err)
	}
}

func TestDiscoverWebmentionEndpointCancelled(t *testing.T) {
	pageURL, _ := newPageServer(t, page{200, `</wm>; rel="webmention"`, ""})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := webmention.DiscoverWebmentionEndpoint(ctx, pageURL)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("want: DiscoverWebmentionEndpoint() with a cancelled context returns context.Canceled; got: %v", err)
	}
}

// source is the URL of the source of the Webmention.
const source = "https://source.example/post/1"

func TestFromMicroformats(t *testing.T) {
	hCard := map[string]any{
		"type": []any{"h-card"},
		"properties": map[string]any{
			"name":  []any{"Alice"},
			"photo": []any{"/alice.png"},
		},
	}
	hEntry := map[string]any{
		"type": []any{"h-entry"},
		"properties": map[string]any{
			"author": []any{map[string]any{
				"type": []any{"h-card"},
				"properties": map[string]any{
					"name":  []any{"Bob"},
					"photo": []any{"https://cdn.example/bob.png"},
				},
			}},
		},
	}
	hFeed := map[string]any{"type": []any{"h-feed"}, "properties": map[string]any{}}
	tests := []struct {
		name  string
		items []map[string]any
		want  *webmention.Webmention
	}{
		{"h-card", []map[string]any{hCard}, &webmention.Webmention{ActorIconURL: "https://source.example/alice.png", ActorName: "Alice", URL: source}},
		{"author of an h-entry", []map[string]any{hEntry}, &webmention.Webmention{ActorIconURL: "https://cdn.example/bob.png", ActorName: "Bob", URL: source}},
		{"first item that is an h-card or an h-entry", []map[string]any{hFeed, hEntry, hCard}, &webmention.Webmention{ActorIconURL: "https://cdn.example/bob.png", ActorName: "Bob", URL: source}},
		{"no item", nil, nil},
		{"no h-card and no h-entry", []map[string]any{hFeed}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			before := time.Now()
			got, err := webmention.FromMicroformats(tt.items, source)
			after := time.Now()
			if err != nil {
				t.Fatalf("want: FromMicroformats() returns no error; got: %v", err)
			}
			if diff := cmp.Diff(tt.want, got, cmpopts.IgnoreFields(webmention.Webmention{}, "ReceivedAt")); diff != "" {
				t.Errorf("FromMicroformats() returned diff (-want,+got):\n%s", diff)
			}
			if got == nil {
				return
			}
			if got.ReceivedAt.Before(before) || got.ReceivedAt.After(after) || got.ReceivedAt.Location() != time.UTC {
				t.Errorf("want: FromMicroformats() returns a ReceivedAt in UTC between %v and %v; got: %v", before, after, got.ReceivedAt)
			}
		})
	}
}

func TestFromMicroformatsErrors(t *testing.T) {
	tests := []struct {
		name string
		item map[string]any
	}{
		{"no type", map[string]any{"properties": map[string]any{}}},
		{"empty type", map[string]any{"type": []any{}}},
		{"h-card without properties", map[string]any{"type": []any{"h-card"}}},
		{"h-card without photo", map[string]any{"type": []any{"h-card"}, "properties": map[string]any{"name": []any{"Alice"}}}},
		{"h-card with a photo that is not a string", map[string]any{"type": []any{"h-card"}, "properties": map[string]any{
			"name": []any{"Alice"}, "photo": []any{map[string]any{"value": "/a.png", "alt": "Alice"}},
		}}},
		{"h-card without name", map[string]any{"type": []any{"h-card"}, "properties": map[string]any{"photo": []any{"/a.png"}}}},
		{"h-entry without author", map[string]any{"type": []any{"h-entry"}, "properties": map[string]any{}}},
		{"h-entry with an author that is not an object", map[string]any{"type": []any{"h-entry"}, "properties": map[string]any{"author": []any{"Bob"}}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got, err := webmention.FromMicroformats([]map[string]any{tt.item}, source); err == nil {
				t.Errorf("want: FromMicroformats() returns an error; got: %+v", got)
			}
		})
	}
}
