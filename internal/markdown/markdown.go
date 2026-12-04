// Translated from mistletoe 0.9.0 (mistletoe/__init__.py, html_renderer.py).

// Package markdown renders Markdown to HTML with goldmark. For the same input, the HTML
// is the same as the HTML that mistletoe's markdown() function gives with its default
// HTMLRenderer (ADR 0021). The package imports no package of the port.
//
// Differences from mistletoe that goldmark cannot close are marked with BUG(port).
package markdown

import (
	"bytes"
	"fmt"
	"html"
	"regexp"
	"strings"
	"unicode"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	gmhtml "github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// converter parses like mistletoe: CommonMark with tables and "~~" strikethrough, and no
// other extension. goldmark's own Strikethrough extension also reads "~x~", which
// mistletoe does not. Its node renderer (priority 100) takes the place of the default one.
var converter = goldmark.New(
	goldmark.WithExtensions(extension.Table),
	goldmark.WithParserOptions(parser.WithInlineParsers(util.Prioritized(strikethroughParser{}, 500))),
	goldmark.WithRendererOptions(
		gmhtml.WithXHTML(),
		renderer.WithNodeRenderers(util.Prioritized(htmlRenderer{}, 100)),
	),
)

// Markdown is mistletoe's markdown(text) with the default HTMLRenderer.
//
// BUG(port): these inputs give another HTML than mistletoe's:
//   - A CR in the input: mistletoe keeps "\r\n" inside a paragraph, a code block and an
//     HTML block, and goldmark writes "\n". A NUL becomes U+FFFD.
//   - A table: mistletoe needs only "---" in the second line and "|" in each line, so it
//     makes no table of "|:--|--:|" or "a | b" with "--|--", reads "|:-:|" as no column,
//     and a paragraph can contain a table. goldmark follows GFM.
//   - A link or image destination in "<...>" (goldmark reads it, mistletoe does not).
//   - "\\" before a line end (mistletoe makes a hard break), a tab before a line end
//     (goldmark removes it), and a line of NBSP only (mistletoe sees a blank line).
//   - A strikethrough: mistletoe's regexp has no flanking rule and no limit on the length of
//     a run of "~". goldmark's delimiters have both, so Go gives plain text for "~~ a ~~"
//     (mistletoe: "<del> a </del>"), "a~~b ~~c" ("a<del>b </del>c"), "a~~*b*~~c"
//     ("a<del><em>b</em></del>c"), "~~a~~~" ("<del>a</del>~"), "~~~a~~" ("<del>~a</del>")
//     and "~~~x~~~".
//   - A table row with more cells than the header (mistletoe keeps the extra cells, goldmark
//     drops them), and a line without a pipe after a table row (mistletoe ends the table,
//     goldmark makes a row of it).
//   - A numeric character reference to a control character, to DEL or to a noncharacter,
//     such as "&#1;", "&#127;" or "&#xfdd0;": mistletoe gives an empty string, Go gives the
//     character.
//   - An empty indented code block ("    ") gives no HTML.
func Markdown(text string) string {
	var buf bytes.Buffer
	if err := converter.Convert([]byte(splitLines(text)), &buf); err != nil {
		panic(err) // goldmark's Convert fails only on a write error, and a Buffer has none.
	}
	return buf.String()
}

// lineBreak matches the line ends that Python's str.splitlines() knows, but not "\n".
var lineBreak = regexp.MustCompile(`\r\n?|[\v\f\x1c-\x1e\x{85}\x{2028}\x{2029}]`)

// splitLines does what Document.__init__ does with the text: it ends each line with "\n".
func splitLines(text string) string {
	text = lineBreak.ReplaceAllStringFunc(text, func(s string) string {
		if s == "\r\n" {
			return s
		}
		return s + "\n"
	})
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	return text
}

// pyEscaper is Python's html.escape(s, quote=True).
var pyEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#x27;")

// escapeSequence matches a backslash escape. charReference matches the character
// references that mistletoe's html._charref accepts (only those that end with ";").
const (
	escapeSequence = `\\([!-/:-@\[-` + "`" + `{-~])`
	charReference  = `&(?:#[0-9]+;|#[xX][0-9a-fA-F]+;|[^\t\n\f <&#;]{1,32};)`
)

var (
	pyUnescape      = regexp.MustCompile(escapeSequence + "|" + charReference)
	backslashEscape = regexp.MustCompile(escapeSequence)
	charRef         = regexp.MustCompile(charReference)
)

// unescape is the text of a RawText: it removes the backslash of an escape sequence and
// decodes the character references in one pass (html.unescape of each fragment between the
// escape sequences).
func unescape(raw []byte) string {
	return pyUnescape.ReplaceAllStringFunc(string(raw), func(s string) string {
		if s[0] == '\\' {
			return s[1:]
		}
		return html.UnescapeString(s)
	})
}

// strip is EscapeSequence.strip, which mistletoe uses for a destination, a title and the
// language of a fence: it removes the backslashes, and then it decodes the character
// references of the result, so "\&amp;" gives "&", not "&amp;".
func strip(raw []byte) string {
	return charRef.ReplaceAllStringFunc(backslashEscape.ReplaceAllString(string(raw), "$1"), html.UnescapeString)
}

// quoteSafe is the characters that escape_url keeps, besides the letters, the digits and
// "_.-~", which urllib.parse.quote keeps always.
const quoteSafe = "/#:()*?=%@+,&;"

// escapeURL is HTMLRenderer.escape_url: html.escape(quote(raw, safe=quoteSafe)).
func escapeURL(raw string) string {
	var b strings.Builder
	for _, c := range []byte(raw) {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9',
			strings.IndexByte("_.-~"+quoteSafe, c) >= 0:
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return pyEscaper.Replace(b.String())
}

// isPySpace is true for the characters that Python's str.strip() removes.
func isPySpace(r rune) bool {
	return unicode.IsSpace(r) || (r >= 0x1c && r <= 0x1f)
}

var spaceRun = regexp.MustCompile(`[ \n]+`)

// codeSpanText is the text of InlineCode: ' '.join(re.split('[ \n]+', content.strip())).
func codeSpanText(n ast.Node, source []byte) string {
	var content strings.Builder
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		content.Write(c.(*ast.Text).Segment.Value(source))
	}
	return spaceRun.ReplaceAllString(strings.TrimFunc(content.String(), isPySpace), " ")
}

// plainText is HTMLRenderer.render_to_plain, the text of the alt attribute of an image.
func plainText(n ast.Node, source []byte) string {
	var b strings.Builder
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		switch c := c.(type) {
		case *ast.Text:
			b.WriteString(pyEscaper.Replace(unescape(c.Segment.Value(source))))
		case *ast.CodeSpan:
			b.WriteString(pyEscaper.Replace(codeSpanText(c, source)))
		case *ast.RawHTML:
			b.WriteString(pyEscaper.Replace(string(c.Segments.Value(source))))
		case *ast.AutoLink:
			b.WriteString(pyEscaper.Replace(string(c.Label(source))))
		default:
			b.WriteString(plainText(c, source))
		}
	}
	return b.String()
}

// titleAttr is the title attribute of a link or an image. An empty title has none.
func titleAttr(title []byte) string {
	if t := strip(title); t != "" {
		return ` title="` + pyEscaper.Replace(t) + `"`
	}
	return ""
}

// strikethroughParser reads "~~x~~". It is goldmark's strikethrough parser, except that it
// refuses a run of one "~".
type strikethroughParser struct{}

func (strikethroughParser) Trigger() []byte { return []byte{'~'} }

func (strikethroughParser) Parse(parent ast.Node, block text.Reader, pc parser.Context) ast.Node {
	before := block.PrecendingCharacter()
	line, segment := block.PeekLine()
	node := parser.ScanDelimiter(line, before, 1, strikethroughDelimiters{})
	if node == nil || node.OriginalLength != 2 || before == '~' {
		return nil
	}
	node.Segment = segment.WithStop(segment.Start + node.OriginalLength)
	block.Advance(node.OriginalLength)
	pc.PushDelimiter(node)
	return node
}

func (strikethroughParser) CloseBlock(parent ast.Node, pc parser.Context) {}

type strikethroughDelimiters struct{}

func (strikethroughDelimiters) IsDelimiter(b byte) bool { return b == '~' }

func (strikethroughDelimiters) CanOpenCloser(opener, closer *parser.Delimiter) bool {
	return opener.Char == closer.Char
}

func (strikethroughDelimiters) OnMatch(consumes int) ast.Node { return east.NewStrikethrough() }

// htmlRenderer has the render_* methods of HTMLRenderer that goldmark's renderer does not
// match. For the other nodes, goldmark's output is the same as mistletoe's.
type htmlRenderer struct{}

func (htmlRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(ast.KindText, renderText)
	reg.Register(ast.KindCodeSpan, renderCodeSpan)
	reg.Register(ast.KindFencedCodeBlock, renderFencedCodeBlock)
	reg.Register(ast.KindCodeBlock, renderCodeBlock)
	reg.Register(ast.KindHTMLBlock, renderHTMLBlock)
	reg.Register(ast.KindRawHTML, renderRawHTML)
	reg.Register(ast.KindLink, renderLink)
	reg.Register(ast.KindImage, renderImage)
	reg.Register(ast.KindAutoLink, renderAutoLink)
	reg.Register(east.KindStrikethrough, renderStrikethrough)
	reg.Register(east.KindTable, renderTable)
	reg.Register(east.KindTableHeader, renderTableHeader)
	reg.Register(east.KindTableRow, renderTableRow)
	reg.Register(east.KindTableCell, renderTableCell)
}

func renderText(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if entering {
		n := node.(*ast.Text)
		_, _ = w.WriteString(pyEscaper.Replace(unescape(n.Segment.Value(source))))
		if n.HardLineBreak() {
			_, _ = w.WriteString("<br />\n")
		} else if n.SoftLineBreak() {
			_ = w.WriteByte('\n')
		}
	}
	return ast.WalkContinue, nil
}

func renderCodeSpan(w util.BufWriter, source []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	if entering {
		_, _ = w.WriteString("<code>" + pyEscaper.Replace(codeSpanText(n, source)) + "</code>")
	}
	return ast.WalkSkipChildren, nil
}

// writeCode writes a code block. The language is empty for an indented block.
func writeCode(w util.BufWriter, language, content string) {
	attr := ""
	if language != "" {
		attr = ` class="language-` + pyEscaper.Replace(language) + `"`
	}
	_, _ = w.WriteString("<pre><code" + attr + ">" + pyEscaper.Replace(content) + "</code></pre>\n")
}

func renderFencedCodeBlock(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if entering {
		n := node.(*ast.FencedCodeBlock)
		writeCode(w, strip(n.Language(source)), string(n.Lines().Value(source)))
	}
	return ast.WalkSkipChildren, nil
}

func renderCodeBlock(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if entering {
		writeCode(w, "", strings.Trim(string(node.Lines().Value(source)), "\n")+"\n")
	}
	return ast.WalkSkipChildren, nil
}

func renderHTMLBlock(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if entering {
		n := node.(*ast.HTMLBlock)
		content := n.Lines().Value(source)
		if n.HasClosure() {
			content = append(content, n.ClosureLine.Value(source)...)
		}
		_, _ = w.WriteString(strings.TrimRight(string(content), "\n") + "\n")
	}
	return ast.WalkSkipChildren, nil
}

func renderRawHTML(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if entering {
		_, _ = w.Write(node.(*ast.RawHTML).Segments.Value(source))
	}
	return ast.WalkSkipChildren, nil
}

func renderLink(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if entering {
		n := node.(*ast.Link)
		_, _ = w.WriteString(`<a href="` + escapeURL(strip(n.Destination)) + `"` + titleAttr(n.Title) + ">")
	} else {
		_, _ = w.WriteString("</a>")
	}
	return ast.WalkContinue, nil
}

func renderImage(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if entering {
		n := node.(*ast.Image)
		// mistletoe writes the source as it is: no URL escape and no HTML escape.
		_, _ = w.WriteString(`<img src="` + strip(n.Destination) + `" alt="` + plainText(n, source) + `"` +
			titleAttr(n.Title) + " />")
	}
	return ast.WalkSkipChildren, nil
}

func renderAutoLink(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if entering {
		target := string(node.(*ast.AutoLink).Label(source))
		href := escapeURL(target)
		if strings.Contains(target, "@") && !strings.Contains(strings.ToLower(target), "mailto") {
			href = "mailto:" + target
		}
		_, _ = w.WriteString(`<a href="` + href + `">` + pyEscaper.Replace(target) + "</a>")
	}
	return ast.WalkSkipChildren, nil
}

func renderStrikethrough(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if entering {
		_, _ = w.WriteString("<del>")
	} else {
		_, _ = w.WriteString("</del>")
	}
	return ast.WalkContinue, nil
}

func renderTable(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if entering {
		_, _ = w.WriteString("<table>\n")
	} else {
		_, _ = w.WriteString("</tbody>\n</table>\n")
	}
	return ast.WalkContinue, nil
}

// renderTableHeader also opens the tbody, which mistletoe writes even for no row.
func renderTableHeader(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if entering {
		_, _ = w.WriteString("<thead>\n<tr>\n")
	} else {
		_, _ = w.WriteString("</tr>\n</thead>\n<tbody>\n")
	}
	return ast.WalkContinue, nil
}

func renderTableRow(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if entering {
		_, _ = w.WriteString("<tr>\n")
	} else {
		_, _ = w.WriteString("</tr>\n")
	}
	return ast.WalkContinue, nil
}

func renderTableCell(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	tag := "td"
	if node.Parent().Kind() == east.KindTableHeader {
		tag = "th"
	}
	if !entering {
		_, _ = w.WriteString("</" + tag + ">\n")
		return ast.WalkContinue, nil
	}
	// goldmark adds an empty cell, without alignment, to a short row. mistletoe gives it
	// the alignment of its column, so take the alignment from the table.
	column := 0
	for c := node.PreviousSibling(); c != nil; c = c.PreviousSibling() {
		column++
	}
	alignment := node.(*east.TableCell).Alignment
	if table, ok := node.Parent().Parent().(*east.Table); ok && column < len(table.Alignments) {
		alignment = table.Alignments[column]
	}
	align := "left"
	switch alignment {
	case east.AlignCenter:
		align = "center"
	case east.AlignRight:
		align = "right"
	}
	_, _ = w.WriteString("<" + tag + ` align="` + align + `">`)
	return ast.WalkContinue, nil
}

// PORT STATUS: confidence=medium todos=0
