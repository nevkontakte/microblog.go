// Translated from app/utils/highlight.py.

// Package highlight highlights the code blocks of a post with chroma, and it gives the CSS
// of the highlighting theme.
package highlight

import (
	"container/list"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"slices"
	"strings"
	"sync"

	"github.com/alecthomas/chroma/v3"
	chromahtml "github.com/alecthomas/chroma/v3/formatters/html"
	"github.com/alecthomas/chroma/v3/lexers"
	"github.com/alecthomas/chroma/v3/styles"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/nevkontakte/microblog.go/internal/config"
)

// TODO(post-parity): keep the CSS, its hash and the cache in a value that Init gives, not
// in package variables (migration/post-parity/highlight.md, "Package variables").

// CSS is the CSS of the highlighting theme (HIGHLIGHT_CSS in the original). Init sets it.
var CSS string

// CSSHash is the base64 of the SHA-256 of CSS (HIGHLIGHT_CSS_HASH in the original). Init sets it.
var CSSHash string

// Init makes the CSS of the theme that the configuration names (ADR 0043). The original
// does this when it imports the module, and it crashes on an unknown style, so an unknown
// theme is an error.
func Init() error {
	style, err := themeStyle(config.CodeHighlightingTheme)
	if err != nil {
		return err
	}
	var css strings.Builder
	if err := formatter.WriteCSS(&css, style); err != nil {
		return err
	}
	CSS = css.String()
	sum := sha256.Sum256([]byte(CSS))
	CSSHash = base64.StdEncoding.EncodeToString(sum[:])
	return nil
}

// pygmentsAliases maps the first alias of a chroma lexer to another alias, where Pygments
// 2.15.1 does not have chroma's alias, or has it for a different lexer (ADR 0045). The
// remote microblog.pub instances give the alias to Pygments. The value is an alias that
// Pygments has for the same lexer. Pygments has no lexer for V, and it reads "v" as
// Verilog, so V gets chroma's other alias.
var pygmentsAliases = map[string]string{
	"bash-session":    "console",
	"erb":             "rhtml",
	"java-properties": "properties",
	"lean4":           "lean",
	"sol":             "solidity",
	"v":               "vlang",
}

// pygmentsLexers maps an alias that chroma reads as the name of one lexer, and Pygments as
// an alias of another lexer, to the alias of the Pygments lexer in chroma (ADR 0045). The
// value is empty where chroma does not have the Pygments lexer.
var pygmentsLexers = map[string]string{
	"hy": "", // Hybris; chroma's Hy is "hylang" in Pygments
	"v":  "verilog",
}

// lexerByAlias gives the chroma lexer that has the alias, or the name, in any case, or nil.
// Some chroma lexers have a Pygments alias only as their name, for example Markdown.
// lexers.Get also matches a file name, so it can give an unrelated lexer:
// get_lexer_by_name in the original does not look at file names.
func lexerByAlias(alias string) chroma.Lexer {
	alias = strings.ToLower(alias)
	if pygments, ok := pygmentsLexers[alias]; ok {
		if pygments == "" {
			return nil
		}
		alias = pygments
	}
	l := lexers.Get(alias)
	if l == nil || !(slices.Contains(l.Config().Aliases, alias) || strings.EqualFold(l.Config().Name, alias)) {
		return nil
	}
	return l
}

// LexerAlias gives the alias that app/source.py writes for the language of a fenced code
// block: the first alias of the lexer (ADR 0045). It is false for an alias that chroma
// does not have, and for the empty one.
func LexerAlias(language string) (string, bool) {
	l := lexerByAlias(language)
	if l == nil {
		return "", false
	}
	aliases := l.Config().Aliases
	if len(aliases) == 0 {
		return strings.ToLower(language), true // a match of the name
	}
	alias := aliases[0]
	if pygments, ok := pygmentsAliases[alias]; ok {
		alias = pygments
	}
	return alias, true
}

// divPreWrapper puts the code in <div class="highlight"><pre class="chroma">. main.scss
// styles div.highlight, and chroma's CSS styles .chroma.
type divPreWrapper struct{}

func (divPreWrapper) Start(code bool, styleAttr string) string {
	return `<div class="highlight"><pre` + styleAttr + `>`
}

func (divPreWrapper) End(code bool) string {
	return `</pre></div>`
}

// formatter writes the token classes of chroma, which are the short names of Pygments, and
// the CSS of these classes. It writes no span for a line, as Pygments does not:
// PreventSurroundingPre omits these spans, and divPreWrapper replaces the empty wrapper of
// PreventSurroundingPre. The line height is that of the CSS of Pygments.
var formatter = chromahtml.New(
	chromahtml.WithClasses(true),
	chromahtml.PreventSurroundingPre(true),
	chromahtml.WithPreWrapper(divPreWrapper{}),
	chromahtml.WithCustomCSS(map[chroma.TokenType]string{chroma.PreWrapper: "line-height: 125%;"}),
)

// unescapeRender undoes what html.Render adds to bs4's encode_contents, which escapes only
// &, < and > in text, and writes a carriage return as it is.
var unescapeRender = strings.NewReplacer("&#34;", `"`, "&#39;", "'", "&#13;", "\r")

// normalizeNewlines changes the line breaks as Pygments does before it lexes the text.
var normalizeNewlines = strings.NewReplacer("\r\n", "\n", "\r", "\n")

// highlightCacheSize is the size of the cache that @lru_cache(256) makes in the original.
const highlightCacheSize = 256

// lruCache is a cache of the results of Highlight. It keeps the most recent entries.
//
// TODO(post-parity): store the rendered HTML of each object in the database, and remove
// this cache (migration/post-parity/pre-rendered-html.md).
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
//
// TODO(post-parity): change a parsed tree in place of HTML text
// (migration/post-parity/highlight.md, "One parse per post").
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
		// html.Parse fails only when its reader fails, and a strings.Reader does not.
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

		codeHTML, err := renderChildren(code)
		if err != nil {
			return "", err
		}
		// Replace <br> tags with line breaks (Mastodon sends code like this)
		codeContent := strings.NewReplacer("<br>", "\n", "<br/>", "\n").Replace(unescapeRender.Replace(codeHTML))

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
			lexer := lexerByAlias(lexerName)
			if lexer == nil {
				lexer = lexers.Fallback // ADR 0026
			}
			lexer = chroma.Coalesce(lexer)

			// Replace the code with the output of the formatter
			// XXX: the HTML escaping causes issue with Python type annotations
			codeContent = strings.ReplaceAll(codeContent, ") -&gt; ", ") -> ")
			// Pygments removes a byte order mark at the start, changes "\r\n" and "\r" to
			// "\n", strips the newlines at both ends of the text and adds one at the end.
			codeContent = normalizeNewlines.Replace(strings.TrimPrefix(codeContent, "\ufeff"))
			codeContent = strings.Trim(codeContent, "\n") + "\n"
			// BUG(port): the lexer gets the escaped HTML, so the page shows "&lt;" for "<".
			// TODO(post-parity): give the lexer the text of the code
			// (migration/post-parity/highlight.md, "The text of the code").
			tokens, err := lexer.Tokenise(codeContent)
			if err != nil {
				return "", err
			}
			var out strings.Builder
			// The formatter writes only classes, and does not use the style: the CSS of Init
			// gives the colors.
			if err := formatter.Format(&out, styles.Fallback, tokens); err != nil {
				return "", err
			}
			highlighted, err := html.ParseFragment(strings.NewReader(out.String()), &html.Node{
				Type:     html.ElementNode,
				Data:     "body",
				DataAtom: atom.Body,
			})
			if err != nil {
				// html.ParseFragment fails only when its reader fails, and a strings.Reader
				// does not.
				panic(err)
			}
			// BUG(port): a pre with two code elements that have a lexer crashes. bs4 raises
			// ValueError for the second one, as the first one detached the pre.
			// TODO(post-parity): highlight such a pre without an error
			// (migration/post-parity/highlight.md, "Two code elements in a pre").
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
	// parses it again, so only the document is important, not its bytes. The exception is
	// a carriage return: bs4 writes it as it is, and the next parse changes it to "\n".
	// html.Render writes "&#13;", and the next parse keeps it as "\r".
	result, err := renderChildren(body)
	return strings.ReplaceAll(result, "&#13;", "\r"), err
}

// renderChildren writes the HTML of the children of n: each child element, text and
// comment, as encode_contents() in bs4.
func renderChildren(n *html.Node) (string, error) {
	var b strings.Builder
	for c := range n.ChildNodes() {
		if err := html.Render(&b, c); err != nil {
			return "", err
		}
	}
	return b.String(), nil
}

// PORT STATUS: confidence=medium todos=0
