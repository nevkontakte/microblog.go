// Translated from app/webmentions.py.

package web

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"slices"
	"strings"

	"golang.org/x/net/html"

	"github.com/nevkontakte/microblog.go/internal/urlcheck"
)

// IsSourceContainingTarget reports whether the HTML text sourceHTML has a link whose href
// is equal to targetURL. It examines only the links that urlcheck.CheckURL accepts, and
// skips a link to a host that does not resolve. It returns an error when sourceHTML does
// not parse, or when the check of a link fails for another reason, such as a port out of
// range or the end of ctx.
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
		// The original raises here, so one dead link gave a 500 for the whole Webmention.
		// The port skips the link (ADR 0075).
		var dnsErr *net.DNSError
		if errors.As(err, &dnsErr) && ctx.Err() == nil {
			slog.WarnContext(ctx, "Skip the link "+h+" of the source page", "err", err)
			continue
		}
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
