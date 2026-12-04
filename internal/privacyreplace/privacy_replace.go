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

	var b strings.Builder
	for c := body.FirstChild; c != nil; c = c.NextSibling {
		writeNode(&b, c)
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
		return replaceNetloc(u, newNetloc)
	}

	return u
}

// replaceNetloc is urlparse(u)._replace(netloc=netloc).geturl() for a URL with a host.
// geturl() writes the path, the query and the fragment as they are, so this function does
// not use url.URL.String(), which escapes them. It drops an empty query and an empty
// fragment, as geturl() does.
func replaceNetloc(u, netloc string) string {
	prefix, rest, _ := strings.Cut(u, "//")
	tail := rest[strings.IndexAny(rest+"/", "/?#"):]
	tail, fragment, _ := strings.Cut(tail, "#")
	path, query, _ := strings.Cut(tail, "?")

	out := strings.ToLower(prefix) + "//" + netloc + path
	if query != "" {
		out += "?" + query
	}
	if fragment != "" {
		out += "#" + fragment
	}
	return out
}

// voidElements are the elements that bs4 writes as "<br/>" when they have no child.
var voidElements = map[string]bool{
	"area": true, "base": true, "br": true, "col": true, "embed": true, "hr": true, "img": true,
	"input": true, "keygen": true, "link": true, "menuitem": true, "meta": true, "param": true,
	"source": true, "track": true, "wbr": true, "basefont": true, "bgsound": true, "command": true,
	"frame": true, "image": true, "isindex": true, "nextid": true, "spacer": true,
}

// minimalEscaper is the "minimal" formatter of bs4: it escapes only & < and >.
var minimalEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

// writeNode writes a node as bs4's decode() does. html.Render differs from it: it escapes
// the quotes in a text and it always quotes an attribute value with `"`.
func writeNode(b *strings.Builder, n *html.Node) {
	switch n.Type {
	case html.TextNode:
		if p := n.Parent; p != nil && (p.Data == "script" || p.Data == "style") {
			b.WriteString(n.Data)
		} else {
			b.WriteString(minimalEscaper.Replace(n.Data))
		}
	case html.CommentNode:
		b.WriteString("<!--" + n.Data + "-->")
	case html.ElementNode:
		b.WriteString("<" + n.Data)
		for _, a := range n.Attr {
			key := a.Key
			if a.Namespace != "" {
				key = a.Namespace + ":" + key
			}
			b.WriteString(" " + key + "=" + quoteAttribute(minimalEscaper.Replace(a.Val)))
		}
		if n.FirstChild == nil && voidElements[n.Data] {
			b.WriteString("/>")
			return
		}
		b.WriteString(">")
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			writeNode(b, c)
		}
		b.WriteString("</" + n.Data + ">")
	}
}

// quoteAttribute is bs4's quoted_attribute_value: it quotes with `"`, or with "'" when the
// value has a `"` and no "'", or it escapes the `"` when the value has both.
func quoteAttribute(v string) string {
	quote := `"`
	if strings.Contains(v, `"`) {
		if strings.Contains(v, "'") {
			v = strings.ReplaceAll(v, `"`, "&quot;")
		} else {
			quote = "'"
		}
	}
	return quote + v + quote
}

// PORT STATUS: confidence=medium todos=0
