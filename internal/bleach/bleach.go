// Port of the parts of bleach.clean of bleach 5.0.1 that app/templates.py reaches and that
// a bluemonday policy cannot do (rulebook §1). No file of the original. The file NOTICE
// gives the license notices of bleach and of the code that bleach includes.

// Package bleach prepares HTML for a bluemonday policy, so that the policy gives the same
// document as bleach.clean of bleach 5.0.1.
package bleach

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
	"golang.org/x/text/unicode/norm"

	"github.com/nevkontakte/microblog.go/internal/text"
)

// DefaultTags is ALLOWED_TAGS of bleach 5.0.1, the list of tags that clean allows when the
// caller gives none.
var DefaultTags = []string{
	"a", "abbr", "acronym", "b", "blockquote", "code", "em", "i", "li", "ol", "strong", "ul",
}

// uriAttributes are the attributes whose value bleach checks as a URI (attr_val_is_uri of
// html5lib). Those with a namespace are only in svg and math, which are not allowed.
var uriAttributes = map[string]bool{
	"action": true, "background": true, "cite": true, "datasrc": true, "dynsrc": true,
	"href": true, "longdesc": true, "lowsrc": true, "ping": true, "poster": true, "src": true,
}

var (
	// uriIgnored matches the characters that bleach removes from a URI before it reads
	// the scheme.
	uriIgnored = regexp.MustCompile(
		"[`\\x{0}-\\x{20}\\x{7f}-\\x{a0}\\x{fffd}" + text.PySpace + "]+")
	uriScheme = regexp.MustCompile(`^([a-z0-9+.-]+):`)
)

// isAllowedURI is sanitize_uri_value of bleach with its default protocols: it reports
// whether value has no scheme, or the scheme http, https or mailto. bluemonday has its own
// check of URLs, but that check rewrites the URL and refuses other values.
func isAllowedURI(value string) bool {
	normalized := strings.ToLower(uriIgnored.ReplaceAllString(value, ""))
	scheme, rest := "", normalized
	if match := uriScheme.FindStringSubmatch(normalized); match != nil {
		// The urlsplit of bleach reads "host:80" as a path, not as the scheme "host".
		after := normalized[len(match[0]):]
		isNotDigit := func(r rune) bool { return r < '0' || r > '9' }
		if match[1] == "http" || after == "" || strings.ContainsFunc(after, isNotDigit) {
			scheme, rest = match[1], after
		}
	}

	// The urlsplit of bleach fails for a host with only one of the two brackets, and bleach
	// refuses such a value. It does not check the address between the brackets.
	if netloc, ok := strings.CutPrefix(rest, "//"); ok {
		if end := strings.IndexAny(netloc, "/?#"); end >= 0 {
			netloc = netloc[:end]
		}
		if strings.Contains(netloc, "[") != strings.Contains(netloc, "]") {
			return false
		}
		if !isValidNetloc(netloc) {
			return false
		}
	}

	return scheme == "" || slices.Contains([]string{"http", "https", "mailto"}, scheme)
}

// isValidNetloc is _checknetloc of the urlsplit of bleach. It reports false for a host that
// is not ASCII and whose NFKC form has one of "/?#@:", which the host did not have. An
// example is "\u2100", which is "a/c" in NFKC.
func isValidNetloc(netloc string) bool {
	isNotASCII := func(r rune) bool { return r > unicode.MaxASCII }
	if !strings.ContainsFunc(netloc, isNotASCII) {
		return true
	}
	n := strings.NewReplacer("@", "", ":", "", "#", "", "?", "").Replace(netloc)
	nfkc := norm.NFKC.String(n)
	return nfkc == n || !strings.ContainsAny(nfkc, "/?#@:")
}

// replaceInvisible gives "?" for a control character that bleach replaces in text.
func replaceInvisible(r rune) rune {
	if r < 32 && r != '\t' && r != '\n' && r != '\r' {
		return '?'
	}
	return r
}

// blockElements are HTML_TAGS_BLOCK_LEVEL of bleach.
var blockElements = map[string]bool{
	"address": true, "article": true, "aside": true, "blockquote": true, "details": true,
	"dialog": true, "dd": true, "div": true, "dl": true, "dt": true, "fieldset": true,
	"figcaption": true, "figure": true, "footer": true, "form": true, "h1": true, "h2": true,
	"h3": true, "h4": true, "h5": true, "h6": true, "header": true, "hgroup": true, "hr": true,
	"li": true, "main": true, "nav": true, "ol": true, "p": true, "pre": true,
	"section": true, "table": true, "ul": true,
}

// terminatedReference matches a character reference that ends with ";".
var terminatedReference = regexp.MustCompile(`&(?:#[0-9]+|#[xX][0-9a-fA-F]+|[a-zA-Z][a-zA-Z0-9]*);`)

// decodeReference gives the characters of reference, a match of terminatedReference. It
// returns reference as it is when HTML has no character with that name.
func decodeReference(reference string) string {
	decoded := html.UnescapeString(reference)
	// For an unknown name, as "&copyx;", UnescapeString can decode a part without the ";",
	// and then it gives the same with and without the ";".
	if decoded == html.UnescapeString(strings.TrimSuffix(reference, ";"))+";" {
		return reference
	}
	return decoded
}

// stripTags is what bleach's tokenizer does with strip=True: it removes each tag that is
// not in tags, before the HTML5 parser builds the document. So the content of a script or
// of an iframe is read as ordinary markup and text. In place of the start of a block
// element it writes a newline, when a tag or a comment comes before it.
func stripTags(content string, tags []string) string {
	var b strings.Builder
	afterTag := false
	z := html.NewTokenizer(strings.NewReader(content))
	for {
		switch z.Next() {
		case html.ErrorToken:
			// The only error is the end of the content. bleach keeps a tag name that the
			// end cuts off, as text.
			rest := string(z.Raw())
			if len(rest) > 1 && rest[0] == '<' && !strings.ContainsAny(rest[1:], "</> \t\r\n\f") {
				b.WriteString(html.EscapeString(rest))
			}
			return b.String()
		case html.TextToken:
			// z.Text also decodes a reference without ";", which bleach keeps as text. So
			// decode the raw text here, with the newlines of HTML.
			raw := strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(string(z.Raw()))
			decoded := terminatedReference.ReplaceAllStringFunc(raw, decodeReference)
			// Escape the text again, so that it cannot join with other text to a tag.
			b.WriteString(html.EscapeString(decoded))
		case html.StartTagToken, html.SelfClosingTagToken:
			raw := string(z.Raw())
			name, _ := z.TagName()
			z.NextIsNotRawText()
			switch {
			case slices.Contains(tags, string(name)):
				b.WriteString(raw)
			case afterTag && blockElements[string(name)]:
				b.WriteString("\n")
			}
			afterTag = true
		case html.EndTagToken:
			raw := string(z.Raw())
			if name, _ := z.TagName(); slices.Contains(tags, string(name)) {
				b.WriteString(raw)
			}
			afterTag = true
		default:
			// bleach removes comments and doctypes. Its tokenizer does not count them as
			// tags.
		}
	}
}

// Prepare does the parts of bleach.clean that a bluemonday policy cannot do. It removes the
// tags of content that are not in tags, as the tokenizer of bleach does. Then it parses the
// content as an HTML5 fragment, as bleach does, so that elements are closed and nested
// correctly. It removes each URI attribute with a scheme other than http, https and mailto,
// and it empties each style attribute. It returns the new HTML and the sorted names of the
// attributes in it, for the policy that does the rest. It returns an error when the
// content cannot be parsed or rendered.
func Prepare(content string, tags []string) (string, []string, error) {
	root := &html.Node{Type: html.ElementNode, Data: "div", DataAtom: atom.Div}
	nodes, err := html.ParseFragment(strings.NewReader(stripTags(content, tags)), root)
	if err != nil {
		return "", nil, fmt.Errorf("parse the content to sanitize as HTML: %w", err)
	}
	for _, node := range nodes {
		root.AppendChild(node)
	}

	attrNames := map[string]struct{}{}
	for node := range root.Descendants() {
		switch node.Type {
		case html.TextNode:
			node.Data = strings.Map(replaceInvisible, node.Data)
		case html.ElementNode:
			seen := map[string]struct{}{}
			kept := node.Attr[:0]
			for _, attr := range node.Attr {
				// html5lib keeps the first of two attributes with the same name.
				if _, ok := seen[attr.Key]; ok {
					continue
				}
				seen[attr.Key] = struct{}{}
				if uriAttributes[attr.Key] && !isAllowedURI(attr.Val) {
					continue
				}
				// bleach has no CSS sanitizer here, so it empties each style attribute.
				if attr.Key == "style" {
					attr.Val = ""
				}
				attrNames[attr.Key] = struct{}{}
				kept = append(kept, attr)
			}
			node.Attr = kept
		}
	}

	var b strings.Builder
	for child := root.FirstChild; child != nil; child = child.NextSibling {
		if err := html.Render(&b, child); err != nil {
			return "", nil, fmt.Errorf("render the content to sanitize: %w", err)
		}
	}
	return b.String(), slices.Sorted(maps.Keys(attrNames)), nil
}
