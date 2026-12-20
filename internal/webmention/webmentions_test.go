package webmention_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"

	"github.com/nevkontakte/microblog.go/internal/testserver"
	"github.com/nevkontakte/microblog.go/internal/urlcheck"
	"github.com/nevkontakte/microblog.go/internal/webmention"
)

// servePage serves resp at /page and returns the URL of the page.
func servePage(t *testing.T, resp testserver.Response) (srv *testserver.Server, pageURL string) {
	t.Helper()
	srv = testserver.New(t, map[string]testserver.Response{"/page": resp})
	return srv, srv.URL("/page")
}

func TestDiscoverWebmentionEndpoint(t *testing.T) {
	tests := []struct {
		name string
		page testserver.Response
		// want has HOST in place of the host of the server.
		want string
	}{
		{"absolute URL in the Link header", testserver.Response{Header: http.Header{"Link": {`<http://HOST/wm>; rel="webmention"`}}}, "http://HOST/wm"},
		{"relative URL in the Link header", testserver.Response{Header: http.Header{"Link": {`</wm>; rel="webmention"`}}}, "http://HOST/wm"},
		{"rel with more values in the Link header", testserver.Response{Header: http.Header{"Link": {`</other>; rel="me", </wm>; rel="webmention nofollow"`}}}, "http://HOST/wm"},
		{"Link header before the HTML", testserver.Response{Header: http.Header{"Link": {`</header>; rel="webmention"`}}, Body: `<link rel="webmention" href="/html">`}, "http://HOST/header"},
		{"link element", testserver.Response{Body: `<html><head><link rel="webmention" href="/wm"></head></html>`}, "http://HOST/wm"},
		{"a element", testserver.Response{Body: `<p><a rel="webmention" href="/wm">endpoint</a></p>`}, "http://HOST/wm"},
		{"rel with more values in the HTML", testserver.Response{Body: `<link rel="nofollow webmention" href="/wm">`}, "http://HOST/wm"},
		{"first element in document order", testserver.Response{Body: `<a rel="webmention" href="/first"></a><link rel="webmention" href="/second">`}, "http://HOST/first"},
		{"element without href is skipped", testserver.Response{Body: `<link rel="webmention"><a rel="webmention" href="/wm"></a>`}, "http://HOST/wm"},
		// The original gives the origin. MakeAbs resolves the reference (ADR 0048).
		{"empty href gives the page", testserver.Response{Body: `<link rel="webmention" href="">`}, "http://HOST/page"},
		{"link in noscript", testserver.Response{Body: `<noscript><link rel="webmention" href="/wm"></noscript>`}, "http://HOST/wm"},
		{"first of repeated attributes", testserver.Response{Body: `<link rel="webmention" href="/first" href="/second">`}, "http://HOST/first"},
		{"no endpoint", testserver.Response{Body: `<link rel="me" href="/me">`}, ""},
		{"page not found", testserver.Response{Status: 404, Header: http.Header{"Link": {`</wm>; rel="webmention"`}}}, ""},
		// MakeAbs keeps an absolute URL as it is, and CheckURL refuses its scheme.
		{"endpoint that CheckURL refuses", testserver.Response{Header: http.Header{"Link": {`<httpx://example.com/wm>; rel="webmention"`}}}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, pageURL := servePage(t, tt.page)
			want := strings.ReplaceAll(tt.want, testserver.Placeholder, srv.Host)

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

// TestDiscoverWebmentionEndpointRocks runs the 23 discovery tests of [webmention.rocks],
// as the site served them on 2026-12-20. Each test serves the headers and the elements
// that the discovery reads, at the same paths.
//
// Each want is the endpoint that the site expects, except where a comment says
// otherwise. The comments give the result of the original, from a probe of
// app/utils/webmentions.py on the same pages.
//
// The cases are adapted from webmention.rocks, copyright 2016-2020 Aaron Parecki, under
// the [Apache License 2.0]. The source is at [aaronpk/webmention.rocks].
//
// [webmention.rocks]: https://webmention.rocks
// [Apache License 2.0]: https://www.apache.org/licenses/LICENSE-2.0
// [aaronpk/webmention.rocks]: https://github.com/aaronpk/webmention.rocks
func TestDiscoverWebmentionEndpointRocks(t *testing.T) {
	// html is a page whose body holds the elements of a test.
	html := func(body string) testserver.Response {
		return testserver.Response{
			Header: http.Header{"Content-Type": {"text/html; charset=utf-8"}},
			Body:   "<!DOCTYPE html><html><head></head><body>" + body + "</body></html>",
		}
	}
	// head is a page with the elements of a test in its head.
	head := func(elements string) testserver.Response {
		return testserver.Response{
			Header: http.Header{"Content-Type": {"text/html; charset=utf-8"}},
			Body:   "<!DOCTYPE html><html><head>" + elements + "</head><body></body></html>",
		}
	}
	// link is a page with Link headers under the header name name.
	link := func(name string, values ...string) testserver.Response {
		resp := html("")
		resp.Header[name] = values
		return resp
	}
	tests := []struct {
		name   string
		routes map[string]testserver.Response
		// path is the path of the page whose endpoint the test discovers.
		path string
		// want has HOST in place of the host of the server.
		want string
	}{
		{
			"1: Link header, relative URL",
			map[string]testserver.Response{"/test/1": link("Link", "</test/1/webmention>; rel=webmention")},
			"/test/1", "http://HOST/test/1/webmention",
		},
		{
			"2: Link header, absolute URL",
			map[string]testserver.Response{"/test/2": link("Link", "<http://HOST/test/2/webmention>; rel=webmention")},
			"/test/2", "http://HOST/test/2/webmention",
		},
		{
			"3: link element, relative URL",
			map[string]testserver.Response{"/test/3": head(`<link rel="webmention" href="/test/3/webmention">`)},
			"/test/3", "http://HOST/test/3/webmention",
		},
		{
			"4: link element, absolute URL",
			map[string]testserver.Response{"/test/4": head(`<link href="http://HOST/test/4/webmention" rel="webmention">`)},
			"/test/4", "http://HOST/test/4/webmention",
		},
		{
			"5: a element, relative URL",
			map[string]testserver.Response{"/test/5": html(`<a rel="webmention" href="/test/5/webmention">Webmention endpoint</a>`)},
			"/test/5", "http://HOST/test/5/webmention",
		},
		{
			"6: a element, absolute URL",
			map[string]testserver.Response{"/test/6": html(`<a href="http://HOST/test/6/webmention" rel="webmention">Webmention endpoint</a>`)},
			"/test/6", "http://HOST/test/6/webmention",
		},
		{
			"7: Link header name in an unusual case",
			map[string]testserver.Response{"/test/7": link("LinK", "<http://HOST/test/7/webmention>; rel=webmention")},
			"/test/7", "http://HOST/test/7/webmention",
		},
		{
			"8: Link header, quoted rel",
			map[string]testserver.Response{"/test/8": link("Link", `<http://HOST/test/8/webmention>; rel="webmention"`)},
			"/test/8", "http://HOST/test/8/webmention",
		},
		{
			"9: link element with more rel values",
			map[string]testserver.Response{"/test/9": head(`<link rel="webmention somethingelse" href="http://HOST/test/9/webmention">`)},
			"/test/9", "http://HOST/test/9/webmention",
		},
		{
			"10: Link header with more rel values",
			map[string]testserver.Response{"/test/10": link("Link", `<http://HOST/test/10/webmention>; rel="webmention somethingelse"`)},
			"/test/10", "http://HOST/test/10/webmention",
		},
		{
			"11: Link header before the link and a elements",
			map[string]testserver.Response{"/test/11": func() testserver.Response {
				resp := head(`<link rel="webmention" href="/test/11/webmention/error">`)
				resp.Body += `<a href="/test/11/webmention/error" rel="webmention">a tag</a>`
				resp.Header["Link"] = []string{`</test/11/webmention>; rel="webmention"`}
				return resp
			}()},
			"/test/11", "http://HOST/test/11/webmention",
		},
		{
			"12: rel not-webmention is not a match",
			map[string]testserver.Response{"/test/12": html(`<link rel="not-webmention" href="/test/12/webmention/error"><a href="/test/12/webmention" rel="webmention">correct endpoint</a>`)},
			"/test/12", "http://HOST/test/12/webmention",
		},
		{
			"13: element in an HTML comment",
			map[string]testserver.Response{"/test/13": html(`<!-- <a href="/test/13/webmention/error" rel="webmention"></a> --><a href="/test/13/webmention" rel="webmention">correct endpoint</a>`)},
			"/test/13", "http://HOST/test/13/webmention",
		},
		{
			"14: element in escaped HTML",
			map[string]testserver.Response{"/test/14": html(`<code>&lt;a href="/test/14/webmention/error" rel="webmention"&gt;&lt;/a&gt;</code><a href="/test/14/webmention" rel="webmention">correct endpoint</a>`)},
			"/test/14", "http://HOST/test/14/webmention",
		},
		{
			// The original gives "http://HOST": its make_abs replaces the path. MakeAbs
			// resolves the reference (ADR 0048).
			"15: empty href gives the page",
			map[string]testserver.Response{"/test/15": head(`<link rel="webmention" href="">`)},
			"/test/15", "http://HOST/test/15",
		},
		{
			"16: a element before a link element",
			map[string]testserver.Response{"/test/16": html(`<a href="/test/16/webmention" rel="webmention">a tag</a><link rel="webmention" href="/test/16/webmention/error">`)},
			"/test/16", "http://HOST/test/16/webmention",
		},
		{
			"17: link element before an a element",
			map[string]testserver.Response{"/test/17": html(`<link rel="webmention" href="/test/17/webmention"><a href="/test/17/webmention/error" rel="webmention">a tag</a>`)},
			"/test/17", "http://HOST/test/17/webmention",
		},
		{
			"18: two Link headers",
			map[string]testserver.Response{"/test/18": link("Link", `<http://HOST/test/18/webmention/error>; rel="other"`, `<http://HOST/test/18/webmention>; rel="webmention"`)},
			"/test/18", "http://HOST/test/18/webmention",
		},
		{
			"19: one Link header with two links",
			map[string]testserver.Response{"/test/19": link("Link", `<http://HOST/test/19/webmention/error>; rel="other", <http://HOST/test/19/webmention>; rel="webmention"`)},
			"/test/19", "http://HOST/test/19/webmention",
		},
		{
			"20: link element without href",
			map[string]testserver.Response{"/test/20": html(`<link rel="webmention"><a href="/test/20/webmention" rel="webmention">this endpoint</a>`)},
			"/test/20", "http://HOST/test/20/webmention",
		},
		{
			"21: endpoint with a query",
			map[string]testserver.Response{"/test/21": head(`<link rel="webmention" href="/test/21/webmention?query=yes">`)},
			"/test/21", "http://HOST/test/21/webmention?query=yes",
		},
		{
			// The original gives "http://HOST/22/webmention": its make_abs replaces the
			// path. MakeAbs resolves the reference (ADR 0048).
			"22: URL relative to the page",
			map[string]testserver.Response{"/test/22": head(`<link rel="webmention" href="22/webmention">`)},
			"/test/22", "http://HOST/test/22/webmention",
		},
		{
			// The site expects "http://HOST/test/23/page/webmention-endpoint/ABC": the URL
			// relative to the page after the redirect. The port resolves it against the
			// URL before the redirect, as the original does. The original gives
			// "http://HOST/webmention-endpoint/ABC": its make_abs replaces the path.
			"23: redirect, then a relative URL",
			map[string]testserver.Response{
				"/test/23/page":     {Status: http.StatusFound, Header: http.Header{"Location": {"page/ABC"}}},
				"/test/23/page/ABC": link("Link", "<webmention-endpoint/ABC>; rel=webmention"),
			},
			"/test/23/page", "http://HOST/test/23/webmention-endpoint/ABC",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := testserver.New(t, tt.routes)
			pageURL := srv.URL(tt.path)
			want := strings.ReplaceAll(tt.want, testserver.Placeholder, srv.Host)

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
	_, pageURL := servePage(t, testserver.Response{Header: http.Header{"Link": {`</wm>; rel="webmention"`}}})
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
