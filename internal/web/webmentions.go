// Translated from app/webmentions.py.

package web

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"golang.org/x/net/html"

	"github.com/nevkontakte/microblog.go/internal/urlcheck"
)

// IsSourceContainingTarget reports whether the HTML text sourceHTML has a link whose href
// is equal to targetURL. It examines only the links that urlcheck.CheckURL accepts. It
// returns an error when sourceHTML does not parse, or when the check of a link fails for
// a reason other than an invalid URL, such as a failed DNS lookup.
func IsSourceContainingTarget(ctx context.Context, sourceHTML, targetURL string) (bool, error) {
	// html5lib parses the content of <noscript> as elements.
	soup, err := html.ParseWithOptions(
		strings.NewReader(sourceHTML), html.ParseOptionEnableScripting(false))
	if err != nil {
		return false, fmt.Errorf("parse the source page to find %s: %w", targetURL, err)
	}
	for link := range soup.Descendants() {
		if link.Type != html.ElementNode || link.Data != "a" {
			continue
		}
		// A link without href is not valid.
		i := slices.IndexFunc(link.Attr, func(attr html.Attribute) bool {
			return attr.Namespace == "" && attr.Key == "href"
		})
		if i < 0 {
			continue
		}
		h := link.Attr[i].Val
		err := urlcheck.CheckURL(ctx, h)
		var invalidURL *urlcheck.InvalidURLError
		if errors.As(err, &invalidURL) {
			continue
		}
		// BUG(port): a link to a host that does not resolve, before the link to the target,
		// gives a 500.
		if err != nil {
			return false, fmt.Errorf("check the link %q of the source page: %w", h, err)
		}

		if h == targetURL {
			return true, nil
		}
	}

	return false, nil
}

// PORT STATUS: confidence=high todos=0
