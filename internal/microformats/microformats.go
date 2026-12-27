// Translated from app/utils/microformats.py.

// Package microformats fetches a web page and parses its microformats2
// (https://microformats.org/wiki/microformats2-parsing).
package microformats

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"golang.org/x/net/html"
	mf2 "willnorris.com/go/microformats"

	"github.com/nevkontakte/microblog.go/internal/httpclient"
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
// It returns the parsed data and the text of the page. The data has the JSON form of a
// microformats2 parse, with the keys "items", "rels" and "rel-urls". Its values have the
// types that encoding/json makes for any: string, []any and map[string]any.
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
	if resp.StatusCode == 404 || resp.StatusCode == 410 {
		return nil, "", fmt.Errorf("fetch %s: %w", url, &URLNotFoundOrGoneError{})
	}

	if err := resp.RaiseForStatus(); err != nil {
		slog.ErrorContext(ctx, fmt.Sprintf("Failed to parse microformats for %s: got %d", url, resp.StatusCode))
		return nil, "", fmt.Errorf("check the status of %s for its microformats: %w", url, err)
	}

	text := resp.Text()
	// html5lib, the parser of mf2py, parses the content of <noscript> as elements.
	doc, err := html.ParseWithOptions(strings.NewReader(text), html.ParseOptionEnableScripting(false))
	if err != nil {
		return nil, "", fmt.Errorf("parse the HTML of %s: %w", url, err)
	}
	// The original gives mf2py no URL of the page.
	//
	// TODO(port): without a base URL, mf2py keeps a relative URL as it is, but the Go module
	// makes it start with "/" ("photo.jpg" becomes "/photo.jpg"). Which form must the port keep?
	// TODO(port): for an <img> with a non-empty alt, mf2py 1.1.3 gives the photo as a string,
	// but the Go module gives {"value", "alt"}, which FromMicroformats and the facepile do not
	// accept as a photo. Where must the port change this value to a string?
	// TODO(port): the implied name can differ: for an <img alt="bee">, then the text "n" and a
	// <br>, mf2py gives "bee n" and the Go module "been"; for an empty name, mf2py gives [""]
	// and the Go module no "name". Does the owner accept these differences?
	// TODO(port): the output also differs from that of mf2py 1.1.3 in these ways:
	//   1. The Go module keeps the raw white space, and ignores the newlines of <br> and <p>,
	//      in p-* and e-* values and in the implied name ("Jane\n   Doe", not "Jane Doe").
	//   2. A nested h-* value of a property has no "children" and no empty "value".
	//   3. An absolute URL is written again: "https://A.example/a/../b" becomes
	//      "https://A.example/b".
	//   4. For an <img alt="">, the implied name of mf2py skips it (name ["Al"]) and the Go
	//      module gives no name. A backcompat item loses its "id".
	//   5. A dt-* value is not normalized: "2020-01-02 3:04:05 pm" stays as it is, but mf2py
	//      gives "2020-01-02 15:04:05", which ParseIsoformat needs.
	//   6. The keys "debug" and "alternates", and an empty "text" of rel-urls, are missing.
	// Must the port reproduce the output of mf2py, and where?
	parsed, err := json.Marshal(mf2.ParseNode(doc, nil))
	if err != nil {
		return nil, "", fmt.Errorf("encode the microformats of %s: %w", url, err)
	}
	var data map[string]any
	if err := json.Unmarshal(parsed, &data); err != nil {
		return nil, "", fmt.Errorf("decode the microformats of %s: %w", url, err)
	}
	return data, text, nil
}

// PORT STATUS: confidence=medium todos=4
