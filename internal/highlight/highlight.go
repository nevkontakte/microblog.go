// Translated from app/utils/highlight.py.

// Package highlight highlights the code blocks of a post with chroma, and it gives the CSS
// of the highlighting theme.
package highlight

import (
	"container/list"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/alecthomas/chroma/v2"
	chromahtml "github.com/alecthomas/chroma/v2/formatters/html"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/alecthomas/chroma/v2/styles"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/nevkontakte/microblog.go/internal/config"
)

// cssFiles holds, for each Pygments style, the text that HtmlFormatter(style=...).get_style_defs()
// gives. gen_highlight_data.py generates them.
//
//go:embed css/*.css
var cssFiles embed.FS

// CSS is the CSS of the highlighting theme (HIGHLIGHT_CSS in the original). Init sets it.
var CSS string

// CSSHash is the base64 of the SHA-256 of CSS (HIGHLIGHT_CSS_HASH in the original). Init sets it.
var CSSHash string

// Init reads the CSS of the theme that the configuration names. The original does this when
// it imports the module, and it crashes on an unknown style, so an unknown theme is an error.
func Init() error {
	css, err := cssFiles.ReadFile("css/" + config.CodeHighlightingTheme + ".css")
	if err != nil {
		return fmt.Errorf("unknown code highlighting theme %q: %w", config.CodeHighlightingTheme, err)
	}
	CSS = string(css)
	sum := sha256.Sum256(css)
	CSSHash = base64.StdEncoding.EncodeToString(sum[:])
	return nil
}

// LexerAlias gives the first alias of the Pygments lexer that has the alias language, as
// get_lexer_by_name finds it (Pygments 2.15.1). The lookup is in lower case. It is false for
// an unknown alias and for the empty one. render_block_code in app/source.py uses it too.
func LexerAlias(language string) (string, bool) {
	alias, ok := lexerAliases[strings.ToLower(language)]
	return alias, ok
}

// divPreWrapper gives the wrapper of the formatter of Pygments: <div class="highlight"><pre>.
// The CSS of the site styles this as div.highlight.
type divPreWrapper struct{}

func (divPreWrapper) Start(code bool, styleAttr string) string {
	return `<div class="highlight"><pre>`
}

func (divPreWrapper) End(code bool) string {
	return `</pre></div>`
}

// formatter writes the token classes of chroma, which are the short names of Pygments. It
// writes no span for a line, as Pygments does not. The wrapper option comes after
// PreventSurroundingPre, so that it replaces the wrapper that this one sets.
var formatter = chromahtml.New(
	chromahtml.WithClasses(true),
	chromahtml.PreventSurroundingPre(true),
	chromahtml.WithPreWrapper(divPreWrapper{}),
)

// unescapeQuotes undoes what html.Render adds to bs4's encode_contents, which escapes only
// &, < and > in text.
var unescapeQuotes = strings.NewReplacer("&#34;", `"`, "&#39;", "'")

// highlightCacheSize is the size of the cache that @lru_cache(256) makes in the original.
const highlightCacheSize = 256

// lruCache is a cache of the results of Highlight. It keeps the most recent entries.
type lruCache struct {
	mu      sync.Mutex
	entries map[string]*list.Element
	order   *list.List // The front is the most recent entry.
}

type lruEntry struct {
	key, value string
}

var highlightCache = &lruCache{entries: map[string]*list.Element{}, order: list.New()}

func (c *lruCache) get(key string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[key]
	if !ok {
		return "", false
	}
	c.order.MoveToFront(e)
	return e.Value.(*lruEntry).value, true
}

func (c *lruCache) put(key, value string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.entries[key]; ok {
		e.Value.(*lruEntry).value = value
		c.order.MoveToFront(e)
		return
	}
	c.entries[key] = c.order.PushFront(&lruEntry{key, value})
	if c.order.Len() > highlightCacheSize {
		oldest := c.order.Back()
		c.order.Remove(oldest)
		delete(c.entries, oldest.Value.(*lruEntry).key)
	}
}

// Highlight highlights the code blocks (a code element in a pre element) of the HTML content,
// and it gives the HTML of the body. The cache keeps the last results.
func Highlight(content string) (string, error) {
	if result, ok := highlightCache.get(content); ok {
		return result, nil
	}
	result, err := highlight(content)
	if err != nil {
		return "", err
	}
	highlightCache.put(content, result)
	return result, nil
}

func highlight(content string) (string, error) {
	// html5lib parses the content of <noscript> as elements, so scripting is off.
	doc, err := html.ParseWithOptions(strings.NewReader(content), html.ParseOptionEnableScripting(false))
	if err != nil {
		// The Python original has no such error: html5lib accepts any input.
		panic(err)
	}

	var body *html.Node
	var codes []*html.Node
	for n := range doc.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		if n.Data == "body" && body == nil {
			body = n
		}
		if n.Data == "code" {
			codes = append(codes, n)
		}
	}

	for _, code := range codes {
		pre := code.Parent
		if pre == nil || pre.Type != html.ElementNode || pre.Data != "pre" {
			continue
		}

		// Replace <br> tags with line breaks (Mastodon sends code like this)
		var b strings.Builder
		for c := code.FirstChild; c != nil; c = c.NextSibling {
			if err := html.Render(&b, c); err != nil {
				return "", err
			}
		}
		codeContent := strings.NewReplacer("<br>", "\n", "<br/>", "\n").Replace(unescapeQuotes.Replace(b.String()))

		// If this comes from a microblog.pub instance we may have the language
		// in the class name
		var lexerName string
		hasLexer := false
		for _, a := range code.Attr {
			if a.Namespace == "" && a.Key == "data-microblogpub-lexer" {
				lexerName, hasLexer = a.Val, true
				break
			}
		}
		if hasLexer {
			lexer := lexers.Fallback
			if alias, ok := LexerAlias(lexerName); ok {
				// lexers.Get also matches the alias as a file name, so it can give an
				// unrelated lexer. Only a lexer that has the alias is the right one.
				if l := lexers.Get(alias); l != nil && slices.Contains(l.Config().Aliases, alias) {
					lexer = l
				}
			}
			lexer = chroma.Coalesce(lexer)

			// Replace the code with the output of the formatter
			// XXX: the HTML escaping causes issue with Python type annotations
			codeContent = strings.ReplaceAll(codeContent, ") -&gt; ", ") -> ")
			// Pygments strips the newlines at both ends of the text and adds one at the end.
			codeContent = strings.Trim(codeContent, "\n") + "\n"
			// BUG(port): the lexer gets the escaped HTML, so the page shows "&lt;" for "<".
			tokens, err := lexer.Tokenise(nil, codeContent)
			if err != nil {
				return "", err
			}
			var out strings.Builder
			if err := formatter.Format(&out, styles.Fallback, tokens); err != nil {
				return "", err
			}
			highlighted, err := html.ParseFragment(strings.NewReader(out.String()), &html.Node{
				Type:     html.ElementNode,
				Data:     "body",
				DataAtom: atom.Body,
			})
			if err != nil {
				// The Python original has no such error: html5lib accepts any input.
				panic(err)
			}
			// BUG(port): a pre with two code elements that have a lexer crashes. bs4 raises
			// ValueError for the second one, as the first one detached the pre.
			if pre.Parent == nil {
				return "", errors.New("cannot replace one element with another when the element to be replaced is not part of a tree")
			}
			pre.Parent.InsertBefore(highlighted[0], pre)
			pre.Parent.RemoveChild(pre)
		} else {
			code.Data = "div"
			code.DataAtom = atom.Div
			var classes []string
			classIndex := -1
			for i, a := range code.Attr {
				if a.Namespace == "" && a.Key == "class" {
					classes, classIndex = strings.Fields(a.Val), i
					break
				}
			}
			class := strings.Join(append(classes, "highlight"), " ")
			if classIndex >= 0 {
				code.Attr[classIndex].Val = class
			} else {
				code.Attr = append(code.Attr, html.Attribute{Key: "class", Val: class})
			}
		}
	}

	// The parser puts the content in a full document, with html, head and body. The content
	// is the children of body, as encode_contents() gives them.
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
			return "", err
		}
	}
	return b.String(), nil
}

// PORT STATUS: confidence=medium todos=0
