// Translated from app/utils/microformats.py.

// Package microformats fetches a web page and parses its microformats2
// (https://microformats.org/wiki/microformats2-parsing).
package microformats

import (
	"context"
	"fmt"
	"net/http"
	neturl "net/url"
	"strings"
	"time"

	"golang.org/x/net/html"

	"github.com/nevkontakte/microblog.go/internal/httpclient"
	"github.com/nevkontakte/microblog.go/internal/mf2py"
)

// URLNotFoundOrGoneError is the error of FetchAndParse for a page that answers 404 or 410.
type URLNotFoundOrGoneError struct{}

// Error returns "": the original raises the exception with no message.
func (e *URLNotFoundOrGoneError) Error() string {
	return ""
}

// FetchAndParse sends a GET request to url, follows the redirects, and parses the
// microformats2 of the response.
//
// It returns the parsed data and the text of the page. The data has the form that
// mf2py.Parse gives, with the URL after the redirects as the base URL.
//
// It returns a *URLNotFoundOrGoneError (wrapped) when the status is 404 or 410, and a
// *httpclient.ClientError (wrapped) for each other status that is not 2xx. A failed
// request gives an error for which httpclient.IsHTTPError is true.
func FetchAndParse(ctx context.Context, url string) (map[string]any, string, error) {
	client := httpclient.NewClient(5*time.Second, 0, true, true)
	defer client.CloseIdleConnections()

	resp, err := client.Get(ctx, url, nil)
	if err != nil {
		return nil, "", fmt.Errorf("fetch %s for its microformats: %w", url, err)
	}
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone {
		return nil, "", fmt.Errorf(
			"fetch %s: got status %d: %w", url, resp.StatusCode, &URLNotFoundOrGoneError{})
	}

	if err := resp.RaiseForStatus(); err != nil {
		return nil, "", fmt.Errorf("check the status of %s for its microformats: %w", url, err)
	}

	text := resp.Text()
	// html5lib, the parser of mf2py, parses the content of <noscript> as elements.
	doc, err := html.ParseWithOptions(strings.NewReader(text), html.ParseOptionEnableScripting(false))
	if err != nil {
		return nil, "", fmt.Errorf("parse the HTML of %s: %w", url, err)
	}
	// The original gives mf2py no URL of the page. The port gives the URL after the
	// redirects, so that each URL of the result is absolute (ADR 0073).
	base, err := neturl.Parse(resp.URL)
	if err != nil {
		return nil, "", fmt.Errorf("parse the response URL %s for its microformats: %w", resp.URL, err)
	}
	data, err := mf2py.Parse(doc, base)
	if err != nil {
		return nil, "", fmt.Errorf("parse the microformats of %s: %w", url, err)
	}
	return data, text, nil
}

// PORT STATUS: confidence=medium todos=0
