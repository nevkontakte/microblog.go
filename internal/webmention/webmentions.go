// Translated from app/utils/webmentions.py.

// Package webmention finds the Webmention endpoint of a page and reads the author of a
// Webmention from the microformats of its source.
package webmention

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"golang.org/x/net/html"

	"github.com/nevkontakte/microblog.go/internal/datetime"
	"github.com/nevkontakte/microblog.go/internal/httpclient"
	"github.com/nevkontakte/microblog.go/internal/urlcheck"
)

// fetch sends a GET request to url. It returns a ClientError when the status is not 2xx.
func fetch(ctx context.Context, url string) (*httpclient.Response, error) {
	// httpx.AsyncClient() has a timeout of 5 s, no retries and the proxy of the environment.
	client := httpclient.NewClient(5*time.Second, 0, true, true)
	defer client.CloseIdleConnections()

	resp, err := client.Get(ctx, url, nil)
	if err != nil {
		return nil, fmt.Errorf("get the page %s: %w", url, err)
	}
	if err := resp.RaiseForStatus(); err != nil {
		return nil, fmt.Errorf("status of the page %s: %w", url, err)
	}
	return resp, nil
}

// findEndpoint gives the endpoint of url, or false when it finds none. It gives an
// error when ctx is done, or when MakeAbs fails. The caller adds url to the error.
func findEndpoint(ctx context.Context, url string) (string, bool, error) {
	resp, err := fetch(ctx, url)
	if err != nil {
		if ctx.Err() != nil {
			return "", false, ctx.Err()
		}
		slog.ErrorContext(ctx, "Failed to discover webmention endpoint for "+url, "err", err)
		return "", false, nil
	}

	for _, link := range resp.Links() {
		if link.Key != "" && strings.Contains(link.Key, "webmention") {
			abs, err := urlcheck.MakeAbs(link.URL, url)
			if err != nil {
				return "", false, fmt.Errorf("make the endpoint of the Link header absolute: %w", err)
			}
			return abs, true, nil
		}
	}

	// html5lib parses the content of <noscript> as elements, so scripting is off. Parsing a
	// string cannot fail.
	//
	// TODO(port): after parity, list all the uses of HTML parsing in the app, and make a
	// helper package that expresses them more clearly.
	doc, _ := html.ParseWithOptions(strings.NewReader(resp.Text()), html.ParseOptionEnableScripting(false))
	// Descendants walks the tree in document order, as bs4's find_all does.
	for n := range doc.Descendants() {
		if n.Type != html.ElementNode || (n.Data != "link" && n.Data != "a") {
			continue
		}
		rel, _ := attr(n, "rel")
		href, hasHref := attr(n, "href")
		if !hasHref || !slices.Contains(strings.Fields(rel), "webmention") {
			continue
		}
		abs, err := urlcheck.MakeAbs(href, url)
		if err != nil {
			return "", false, fmt.Errorf("make the endpoint of the HTML absolute: %w", err)
		}
		return abs, true, nil
	}

	return "", false, nil
}

// attr is bs4's `Tag.attrs[key]`: the value of the attribute key of n, and whether n has
// it. bs4 keeps the first value of a repeated attribute.
func attr(n *html.Node, key string) (string, bool) {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val, true
		}
	}
	return "", false
}

// DiscoverWebmentionEndpoint discovers the Webmention endpoint of a given URL, if any. It
// gives "" when the URL has none. It returns a *urlcheck.InvalidURLError when url is
// refused. It gives "" also when the endpoint is refused.
//
// The port passes 22 of the 23 discovery tests of https://webmention.rocks. It fails test
// 23: after a redirect, it resolves a relative endpoint against the URL before the
// redirect, as the original does. The original also fails tests 15 and 22, which the port
// passes (ADR 0048).
//
// TODO(port): after parity, resolve the endpoint against the URL after the redirects, to
// pass test 23. First consider the security of that URL: CheckURL checks only the URL that
// the caller gives, not the targets of the redirects.
func DiscoverWebmentionEndpoint(ctx context.Context, url string) (string, error) {
	if err := urlcheck.CheckURL(ctx, url); err != nil {
		return "", fmt.Errorf("discover webmention endpoint: %w", err)
	}

	wurl, ok, err := findEndpoint(ctx, url)
	if err != nil {
		return "", fmt.Errorf("discover webmention endpoint of %s: %w", url, err)
	}
	if !ok {
		return "", nil
	}
	// TODO(port): after parity, consider checking the safety of each URL in
	// httpclient.Client by default. Or add an UntrustedURL type that wraps a URL, so that
	// code that expects a trusted URL cannot take it by accident.
	if err := urlcheck.CheckURL(ctx, wurl); err != nil {
		var invalid *urlcheck.InvalidURLError
		if errors.As(err, &invalid) {
			return "", nil
		}
		return "", fmt.Errorf("check webmention endpoint of %s: %w", url, err)
	}
	return wurl, nil
}

// Webmention is the author of a Webmention, as the microformats of its source give it.
type Webmention struct {
	// ActorIconURL is the absolute URL of the photo of the author.
	ActorIconURL string
	ActorName    string
	URL          string
	// ReceivedAt is the time of receipt, in UTC. The original keeps it as a string from
	// datetime.isoformat. Nothing reads it.
	ReceivedAt time.Time
}

// FromMicroformats is Webmention.from_microformats. It gives the author of a Webmention
// from the microformats2 items of its source page, where url is the URL of that page.
//
// items is the parsed form of microformats2
// (https://microformats.org/wiki/microformats2-parsing). Each item has "type", a []any of
// strings such as "h-card", and "properties", a map[string]any from a property name to a
// []any of its values. A value is a string, or a nested item as a map[string]any.
//
// FromMicroformats reads the first item whose first type is "h-card" or "h-entry". An
// h-card is the author. An h-entry has the author as the first value of its "author"
// property. The name and the photo of the author are the first values of its "name" and
// "photo" properties. The photo is made absolute against url.
//
// It gives nil when no item is an h-card or an h-entry. It gives an error when that item
// does not have the form above, or has no name or no photo. The original raises KeyError,
// IndexError or AttributeError there.
func FromMicroformats(items []map[string]any, url string) (*Webmention, error) {
	for _, item := range items {
		// The type of an item is a list.
		itemType, ok := item["type"].([]any)
		if !ok || len(itemType) == 0 {
			return nil, errors.New("webmention.FromMicroformats: item has no type")
		}
		if itemType[0] == "h-card" {
			props, ok := item["properties"].(map[string]any)
			if !ok {
				return nil, errors.New("webmention.FromMicroformats: h-card has no properties")
			}
			photos, ok := props["photo"].([]any)
			if !ok || len(photos) == 0 {
				return nil, errors.New("webmention.FromMicroformats: h-card has no photo")
			}
			photo, ok := photos[0].(string)
			if !ok {
				return nil, errors.New("webmention.FromMicroformats: photo of h-card is not a string")
			}
			names, ok := props["name"].([]any)
			if !ok || len(names) == 0 {
				return nil, errors.New("webmention.FromMicroformats: h-card has no name")
			}
			name, ok := names[0].(string)
			if !ok {
				return nil, errors.New("webmention.FromMicroformats: name of h-card is not a string")
			}
			icon, err := urlcheck.MakeAbs(photo, url)
			if err != nil {
				return nil, fmt.Errorf("webmention.FromMicroformats: photo of h-card: %w", err)
			}
			return &Webmention{
				ActorIconURL: icon,
				ActorName:    name,
				URL:          url,
				ReceivedAt:   datetime.Now(),
			}, nil
		}
		if itemType[0] == "h-entry" {
			props, ok := item["properties"].(map[string]any)
			if !ok {
				return nil, errors.New("webmention.FromMicroformats: h-entry has no properties")
			}
			authors, ok := props["author"].([]any)
			if !ok || len(authors) == 0 {
				return nil, errors.New("webmention.FromMicroformats: h-entry has no author")
			}
			author, ok := authors[0].(map[string]any)
			if !ok {
				return nil, errors.New("webmention.FromMicroformats: author of h-entry is not an object")
			}
			authorProps, ok := author["properties"].(map[string]any)
			if !ok {
				return nil, errors.New("webmention.FromMicroformats: author has no properties")
			}
			photos, ok := authorProps["photo"].([]any)
			if !ok || len(photos) == 0 {
				return nil, errors.New("webmention.FromMicroformats: author has no photo")
			}
			photo, ok := photos[0].(string)
			if !ok {
				return nil, errors.New("webmention.FromMicroformats: photo of author is not a string")
			}
			names, ok := authorProps["name"].([]any)
			if !ok || len(names) == 0 {
				return nil, errors.New("webmention.FromMicroformats: author has no name")
			}
			name, ok := names[0].(string)
			if !ok {
				return nil, errors.New("webmention.FromMicroformats: name of author is not a string")
			}
			icon, err := urlcheck.MakeAbs(photo, url)
			if err != nil {
				return nil, fmt.Errorf("webmention.FromMicroformats: photo of author: %w", err)
			}
			return &Webmention{
				ActorIconURL: icon,
				ActorName:    name,
				URL:          url,
				ReceivedAt:   datetime.Now(),
			}, nil
		}
	}

	return nil, nil
}

// PORT STATUS: confidence=medium todos=3
