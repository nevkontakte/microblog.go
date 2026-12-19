// Translated from app/utils/webmentions.py.

// Package webmention finds the Webmention endpoint of a page and reads the author of a
// Webmention from the microformats of its source.
package webmention

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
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
		return nil, err
	}
	if err := resp.RaiseForStatus(); err != nil {
		return nil, err
	}
	return resp, nil
}

// discoverWebmentionEndoint gives the endpoint of url, or false when it finds none. It gives an
// error when ctx is done, or when MakeAbs fails.
func discoverWebmentionEndoint(ctx context.Context, url string) (string, bool, error) {
	resp, err := fetch(ctx, url)
	if err != nil {
		if ctx.Err() != nil {
			return "", false, ctx.Err()
		}
		slog.ErrorContext(ctx, "Failed to discover webmention endpoint for "+url, "err", err)
		return "", false, nil
	}

	keys, links := resp.Links()
	for _, k := range keys {
		if k != "" && strings.Contains(k, "webmention") {
			abs, err := urlcheck.MakeAbs(links[k]["url"], url)
			if err != nil {
				return "", false, fmt.Errorf("discover webmention endpoint of %s from the Link header: %w", url, err)
			}
			return abs, true, nil
		}
	}

	// html5lib parses the content of <noscript> as elements, so scripting is off. Parsing a
	// string cannot fail.
	doc, _ := html.ParseWithOptions(strings.NewReader(resp.Text()), html.ParseOptionEnableScripting(false))
	// Walk the tree in document order, as bs4's find_all does.
	for n := doc; n != nil; {
		if n.Type == html.ElementNode && (n.Data == "link" || n.Data == "a") {
			// bs4 keeps the first value of a repeated attribute.
			isWebmention, hasRel := false, false
			href, hasHref := "", false
			for _, attr := range n.Attr {
				if attr.Key == "rel" && !hasRel {
					hasRel = true
					for _, token := range strings.Fields(attr.Val) {
						if token == "webmention" {
							isWebmention = true
						}
					}
				}
				if attr.Key == "href" && !hasHref {
					href, hasHref = attr.Val, true
				}
			}
			if isWebmention && hasHref {
				abs, err := urlcheck.MakeAbs(href, url)
				if err != nil {
					return "", false, fmt.Errorf("discover webmention endpoint of %s from the HTML: %w", url, err)
				}
				return abs, true, nil
			}
		}
		if n.FirstChild != nil {
			n = n.FirstChild
			continue
		}
		for n != nil && n.NextSibling == nil {
			n = n.Parent
		}
		if n != nil {
			n = n.NextSibling
		}
	}

	return "", false, nil
}

// DiscoverWebmentionEndpoint discovers the Webmention endpoint of a given URL, if any. It
// gives "" when the URL has none.
//
// Passes all the tests at https://webmention.rocks!
func DiscoverWebmentionEndpoint(ctx context.Context, url string) (string, error) {
	if err := urlcheck.CheckURL(ctx, url); err != nil {
		return "", fmt.Errorf("discover webmention endpoint: %w", err)
	}

	wurl, ok, err := discoverWebmentionEndoint(ctx, url)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", nil
	}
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
	ActorIconURL string
	ActorName    string
	URL          string
	ReceivedAt   string
}

// WebmentionFromMicroformats is Webmention.from_microformats. It gives nil when no item
// is an h-card or an h-entry. It gives an error where Python raises KeyError, IndexError
// or AttributeError.
func WebmentionFromMicroformats(items []map[string]any, url string) (*Webmention, error) {
	for _, item := range items {
		// mf2py gives a list for the type of an item.
		itemType, ok := item["type"].([]any)
		if !ok || len(itemType) == 0 {
			return nil, errors.New("webmention.WebmentionFromMicroformats: item has no type")
		}
		if itemType[0] == "h-card" {
			props, ok := item["properties"].(map[string]any)
			if !ok {
				return nil, errors.New("webmention.WebmentionFromMicroformats: h-card has no properties")
			}
			photos, ok := props["photo"].([]any)
			if !ok || len(photos) == 0 {
				return nil, errors.New("webmention.WebmentionFromMicroformats: h-card has no photo")
			}
			photo, ok := photos[0].(string)
			if !ok {
				return nil, errors.New("webmention.WebmentionFromMicroformats: photo of h-card is not a string")
			}
			names, ok := props["name"].([]any)
			if !ok || len(names) == 0 {
				return nil, errors.New("webmention.WebmentionFromMicroformats: h-card has no name")
			}
			name, ok := names[0].(string)
			if !ok {
				return nil, errors.New("webmention.WebmentionFromMicroformats: name of h-card is not a string")
			}
			icon, err := urlcheck.MakeAbs(photo, url)
			if err != nil {
				return nil, fmt.Errorf("webmention.WebmentionFromMicroformats: photo of h-card: %w", err)
			}
			receivedAt := datetime.Now()
			layout := "2006-01-02T15:04:05.000000-07:00"
			if receivedAt.Nanosecond()/1000 == 0 {
				layout = "2006-01-02T15:04:05-07:00"
			}
			return &Webmention{
				ActorIconURL: icon,
				ActorName:    name,
				URL:          url,
				ReceivedAt:   receivedAt.Format(layout),
			}, nil
		}
		if itemType[0] == "h-entry" {
			props, ok := item["properties"].(map[string]any)
			if !ok {
				return nil, errors.New("webmention.WebmentionFromMicroformats: h-entry has no properties")
			}
			authors, ok := props["author"].([]any)
			if !ok || len(authors) == 0 {
				return nil, errors.New("webmention.WebmentionFromMicroformats: h-entry has no author")
			}
			author, ok := authors[0].(map[string]any)
			if !ok {
				return nil, errors.New("webmention.WebmentionFromMicroformats: author of h-entry is not an object")
			}
			authorProps, ok := author["properties"].(map[string]any)
			if !ok {
				return nil, errors.New("webmention.WebmentionFromMicroformats: author has no properties")
			}
			photos, ok := authorProps["photo"].([]any)
			if !ok || len(photos) == 0 {
				return nil, errors.New("webmention.WebmentionFromMicroformats: author has no photo")
			}
			photo, ok := photos[0].(string)
			if !ok {
				return nil, errors.New("webmention.WebmentionFromMicroformats: photo of author is not a string")
			}
			names, ok := authorProps["name"].([]any)
			if !ok || len(names) == 0 {
				return nil, errors.New("webmention.WebmentionFromMicroformats: author has no name")
			}
			name, ok := names[0].(string)
			if !ok {
				return nil, errors.New("webmention.WebmentionFromMicroformats: name of author is not a string")
			}
			icon, err := urlcheck.MakeAbs(photo, url)
			if err != nil {
				return nil, fmt.Errorf("webmention.WebmentionFromMicroformats: photo of author: %w", err)
			}
			receivedAt := datetime.Now()
			layout := "2006-01-02T15:04:05.000000-07:00"
			if receivedAt.Nanosecond()/1000 == 0 {
				layout = "2006-01-02T15:04:05-07:00"
			}
			return &Webmention{
				ActorIconURL: icon,
				ActorName:    name,
				URL:          url,
				ReceivedAt:   receivedAt.Format(layout),
			}, nil
		}
	}

	return nil, nil
}

// PORT STATUS: confidence=medium todos=0
