// Translated from app/utils/privacy_replace.py.

// Package privacyreplace replaces the host of the links in a post by the host of a
// privacy-friendly front end, as the configuration says (privacy_replace in profile.toml).
package privacyreplace

import (
	"log/slog"
	"net/url"
	"strings"

	"golang.org/x/net/html"

	"github.com/nevkontakte/microblog.go/internal/config"
	"github.com/nevkontakte/microblog.go/internal/text"
)

// ReplaceContent replaces the host of each link of the HTML content, and it gives the HTML
// of the body. It gives the content as it is when no replacement is configured or when
// the content has no link.
func ReplaceContent(content string) string {
	if len(config.PrivacyReplace) == 0 {
		return content
	}

	// html5lib parses the content of <noscript> as elements, so scripting is off.
	doc, err := html.ParseWithOptions(strings.NewReader(content), html.ParseOptionEnableScripting(false))
	if err != nil {
		// The Python original has no such error: html5lib accepts any input.
		panic(err)
	}

	var links []*html.Attribute
	var body *html.Node
	for n := range doc.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		if n.Data == "body" && body == nil {
			body = n
		}
		if n.Data == "a" {
			for i := range n.Attr {
				if n.Attr[i].Namespace == "" && n.Attr[i].Key == "href" {
					links = append(links, &n.Attr[i])
				}
			}
		}
	}
	if len(links) == 0 {
		return content
	}

	for _, link := range links {
		link.Val = ReplaceURL(link.Val)
	}

	// The parser puts the content in a full document, with html, head and body. The content
	// is the children of body, as decode_contents() gives them.
	//
	// TODO(post-parity): a full parse drops the elements that go in head, for example a
	// <meta>, <link> or <title> at the start of the content. Find what other fediverse
	// software and the ActivityStreams specification do with such content
	// (migration/post-parity/parse-content-as-fragment.md).
	//
	// bs4 writes the HTML in another form. The caller passes it to bleach.clean, which
	// parses it again, so only the document is important, not its bytes.
	var b strings.Builder
	for c := body.FirstChild; c != nil; c = c.NextSibling {
		if err := html.Render(&b, c); err != nil {
			// The original has no such error, and the parser makes no tree that html.Render
			// refuses.
			panic(err)
		}
	}
	return b.String()
}

// ReplaceURL replaces the host of the URL when the configuration has a replacement for it.
func ReplaceURL(u string) string {
	if len(config.PrivacyReplace) == 0 {
		return u
	}

	// url.Parse also fails on a bad escape (/a%zz), where urlparse succeeds. Such a link then
	// keeps its host (ADR 0030).
	parsedHref, err := url.Parse(u)
	if err != nil || parsedHref.Hostname() == "" {
		slog.Warn("Failed to parse url=" + u)
		return u
	}

	hostname := strings.TrimPrefix(text.PyLower(parsedHref.Hostname()), "www.")
	if newNetloc := config.PrivacyReplace[hostname]; newNetloc != "" {
		// urlparse's netloc also holds the user, so the replacement removes it. String()
		// escapes the link in another way than geturl() does (ADR 0039).
		parsedHref.User = nil
		parsedHref.Host = newNetloc
		return parsedHref.String()
	}

	return u
}

// PORT STATUS: confidence=medium todos=0
