// SPDX-License-Identifier: GPL-3.0-only

// Port of html2text 2020.1.16, the subset that app/templates.py reaches (rulebook §1). No
// file of the original. The file NOTICE gives the license of this package.

// Package html2text turns HTML into text with Markdown marks, as html2text 2020.1.16 does
// with ignore_links and ignore_images set and all other options at their defaults.
//
// The port gives the same text as the original for the HTML of the Markdown renderer of
// the application, which is the only input of the templates. For other HTML, it does what
// is simple in Go (owner's decision in the review of #137):
//
//   - The HTML parser of golang.org/x/net/html reads the input, so broken markup and
//     character references follow HTML5. A reference gives its character: "&copy;" gives
//     "©", where the original gives "(C)".
//   - A text with references is one piece of text. The original splits it at each
//     reference, and applies its rules for the start of a text to each piece: it gives
//     "_a &b_" for "<em>a&amp;b</em>", and the port gives "_a&b_".
//   - The text of script and style elements is dropped. The other elements that the
//     original knows and the renderer does not make, such as abbr, q and dl, give their
//     text only.
//   - A line wraps at a space only. The original can also wrap after the hyphen of a
//     hyphenated word.
package html2text

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/nevkontakte/microblog.go/internal/text"
)

const (
	// bodyWidth is the width, in code points, at which the lines wrap.
	bodyWidth    = 78
	ulItemMark   = "*"
	emphasisMark = "_"
	strongMark   = "**"
)

var (
	whitespaceRun = regexp.MustCompile(`[` + text.PySpace + `]+`)

	// The character after the mark is a lookahead in the original. Here the match
	// includes it, which gives the same result: no other match can start on it.
	mdDotMatcher = regexp.MustCompile(
		`(?m)^([` + text.PySpace + `]*\p{Nd}+)(\.[` + text.PySpace + `])`)
	mdPlusMatcher = regexp.MustCompile(`(?m)^([` + text.PySpace + `]*)(\+[` + text.PySpace + `])`)
	mdDashMatcher = regexp.MustCompile(`(?m)^([` + text.PySpace + `]*)(-[-` + text.PySpace + `])`)

	// The original calls match, so these patterns match at the start only.
	orderedListMatcher   = regexp.MustCompile(`^\p{Nd}+\.[` + text.PySpace + `]`)
	unorderedListMatcher = regexp.MustCompile(`^[-\*\+][` + text.PySpace + `]`)
	spacePlusMatcher     = regexp.MustCompile(`^[` + text.PySpace + `]\+`)

	wordOrSpaces = regexp.MustCompile(`[^ ]+| +`)
)

// Convert gives the text of an HTML fragment. The text has Markdown marks, escapes the
// characters that would start a Markdown list or rule, and has lines wrapped at 78 code
// points where a space permits it. A link gives only its text, and an image gives nothing.
// The result ends with a newline. Any string is valid input.
func Convert(fragment string) string {
	body := &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body}
	nodes, err := html.ParseFragment(strings.NewReader(fragment), body)
	if err != nil {
		// ParseFragment returns only an error of the reader, and a strings.Reader has none.
		panic(fmt.Sprintf("html2text: parse the fragment: %v", err))
	}
	// app/templates.py uses one HTML2Text object for all calls, so state goes from one call
	// to the next. Each call here starts clean (owner's decision in the review of #137).
	c := &converter{}
	for _, n := range nodes {
		c.walk(n)
	}
	return optwrap(c.finish())
}

// listElement is one open ul or ol element.
type listElement struct {
	ordered bool // an ol element, not a ul element
	num     int  // the number of the last item of an ol
}

// converter has the state of the class HTML2Text that the configuration reaches.
type converter struct {
	out strings.Builder

	tdCount     int  // the number of cells in the open row
	splitNextTD bool // a "| " is due before the next cell
	tableStart  bool // the first row of the table is open: its end tag writes the underline

	pendingNL  int  // p_p: the number of newlines to write before the next output
	started    bool // the inverse of self.start: something was written
	space      bool // a space is due before the next output
	list       []listElement
	blockquote int
	pre        bool   // inside a pre element
	startPre   bool   // a pre element started and its first output is not written yet
	code       bool   // inside an inline code mark
	brToggle   string // the text before the next pending newline: "" or two spaces
	lastWasNL  bool   // the output ends with a newline

	lastWasList bool // the last tag was ul or ol

	// stressed tells that the last output was the start mark of an emphasis, so the next
	// text loses its leading and trailing white space.
	stressed bool
	// precedingStressed tells that the text before was emphasized, so the next text can
	// need a space.
	precedingStressed bool
	precedingData     string // the last text given to output
	currentTag        string // the name of the last tag
}

// walk gives the start tag, the content and the end tag of n to the handlers, in the order
// of the document.
func (c *converter) walk(n *html.Node) {
	switch n.Type {
	case html.TextNode:
		c.handleData(n.Data)
		return
	case html.ElementNode:
	default:
		return
	}
	if n.Data == "script" || n.Data == "style" {
		return
	}
	c.handleTag(n, true)
	for child := range n.ChildNodes() {
		c.walk(child)
	}
	c.handleTag(n, false)
}

// headingLevel gives the level of a heading tag, and 0 for another tag.
func headingLevel(tag string) int {
	if len(tag) == 2 && tag[0] == 'h' && '1' <= tag[1] && tag[1] <= '6' {
		return int(tag[1] - '0')
	}
	return 0
}

// handleTag takes the start tag of n, when start is true, or its end tag.
func (c *converter) handleTag(n *html.Node, start bool) {
	tag := n.Data
	c.currentTag = tag

	if level := headingLevel(tag); level > 0 {
		c.p()
		if !start {
			return
		}
		c.o(strings.Repeat("#", level) + " ")
	}

	switch tag {
	case "p", "div":
		c.p()
	case "br":
		if start {
			if c.blockquote > 0 {
				c.o("  \n> ")
			} else {
				c.o("  \n")
			}
		}
	case "hr":
		if start {
			c.p()
			c.o("* * *")
			c.p()
		}
	case "blockquote":
		if start {
			c.p()
			c.output("> ", false, true, false)
			c.started = false
			c.blockquote++
		} else {
			c.blockquote--
			c.p()
		}
	case "em", "i", "u":
		c.stress(emphasisMark, start)
	case "strong", "b":
		c.stress(strongMark, start)
	case "del", "strike", "s":
		c.stress("~~", start)
	case "code", "kbd", "tt":
		if !c.pre {
			c.o("`")
			c.code = !c.code
		}
	}

	if tag == "ol" || tag == "ul" {
		if len(c.list) == 0 && !c.lastWasList {
			c.p()
		}
		if start {
			c.list = append(c.list, listElement{ordered: tag == "ol", num: listNumberingStart(n)})
		} else {
			c.list = c.list[:len(c.list)-1]
			if len(c.list) == 0 {
				c.o("\n")
			}
		}
		c.lastWasList = true
	} else {
		c.lastWasList = false
	}

	switch tag {
	case "li":
		c.pbr()
		if start {
			li := &listElement{}
			if len(c.list) > 0 {
				li = &c.list[len(c.list)-1]
			}
			c.o(strings.Repeat("  ", len(c.list)))
			if !li.ordered {
				c.o(ulItemMark + " ")
			} else {
				li.num++
				c.o(strconv.Itoa(li.num) + ". ")
			}
			c.started = false
		}
	case "table":
		if start {
			c.tableStart = true
		}
	case "td", "th":
		if !start {
			break
		}
		if c.splitNextTD {
			c.o("| ")
		}
		c.splitNextTD = true
		c.tdCount++
	case "tr":
		if start {
			c.tdCount = 0
			break
		}
		c.splitNextTD = false
		c.softBR()
		if c.tableStart {
			// Underline the table header.
			c.o(strings.Join(slices.Repeat([]string{"---"}, c.tdCount), "|"))
			c.softBR()
			c.tableStart = false
		}
	case "pre":
		if start {
			c.startPre = true
		}
		c.pre = start
		c.p()
	}
}

// stress writes the mark of an emphasis, strong or strike-through tag.
func (c *converter) stress(mark string, start bool) {
	if start {
		last, _ := utf8.DecodeLastRuneInString(c.precedingData)
		if c.precedingData != "" && !unicode.IsSpace(last) {
			mark = " " + mark
		}
	}
	c.o(mark)
	if start {
		c.stressed = true
	}
}

// listNumberingStart gives the number before the first item of an ol element: its start
// attribute minus one, or 0 when the attribute is not a number.
func listNumberingStart(n *html.Node) int {
	for _, a := range n.Attr {
		if a.Key != "start" {
			continue
		}
		start, err := strconv.Atoi(strings.TrimSpace(a.Val))
		if err != nil {
			return 0
		}
		return start - 1
	}
	return 0
}

// pbr asks for a line break.
func (c *converter) pbr() {
	if c.pendingNL == 0 {
		c.pendingNL = 1
	}
}

// p asks for an empty line.
func (c *converter) p() { c.pendingNL = 2 }

// softBR asks for a line break that a Markdown reader keeps: two spaces end the line.
func (c *converter) softBR() {
	c.pbr()
	c.brToggle = "  "
}

// write appends s to the output, and records whether the output ends with a newline.
func (c *converter) write(s string) {
	c.out.WriteString(s)
	if s != "" {
		c.lastWasNL = strings.HasSuffix(s, "\n")
	}
}

// o writes a mark with the indentation and the white space that are due.
func (c *converter) o(mark string) { c.output(mark, false, false, false) }

// output is o of the original. puredata is true for text of the document. force writes
// also an empty string, and keeps a ">" at the start of data next to the blockquote marks.
// end is force="end", at the end of the document.
func (c *converter) output(data string, puredata, force, end bool) {
	if puredata && !c.pre {
		data = whitespaceRun.ReplaceAllLiteralString(data, " ")
		if strings.HasPrefix(data, " ") {
			c.space = true
			data = data[1:]
		}
	}
	if data == "" && !force && !end {
		return
	}

	if c.startPre && !strings.HasPrefix(data, "\n") {
		data = "\n" + data
	}

	bq := strings.Repeat(">", c.blockquote)
	if !((force || end) && strings.HasPrefix(data, ">")) && c.blockquote != 0 {
		bq += " "
	}

	if c.pre {
		if len(c.list) == 0 {
			bq += "    "
		}
		bq += strings.Repeat("    ", len(c.list))
		data = strings.ReplaceAll(data, "\n", "\n"+bq)
	}

	if c.startPre {
		c.startPre = false
		if len(c.list) > 0 {
			// Use the indentation of the list.
			data = strings.TrimLeft(data, "\n")
		}
	}

	if !c.started {
		c.space = false
		c.pendingNL = 0
		c.started = true
	}

	if end {
		c.pendingNL = 0
		c.write("\n")
		c.space = false
	}

	if c.pendingNL > 0 {
		c.write(strings.Repeat(c.brToggle+"\n"+bq, c.pendingNL))
		c.space = false
		c.brToggle = ""
	}

	if c.space {
		if !c.lastWasNL {
			c.write(" ")
		}
		c.space = false
	}

	c.pendingNL = 0
	c.write(data)
}

// handleData takes a piece of text of the document.
func (c *converter) handleData(data string) {
	if data == "" {
		return
	}

	if c.stressed {
		data = strings.TrimSpace(data)
		c.stressed = false
		c.precedingStressed = true
	} else if c.precedingStressed {
		first, _ := utf8.DecodeRuneInString(data)
		if !unicode.IsSpace(first) && !strings.ContainsRune(".!?", first) &&
			headingLevel(c.currentTag) == 0 &&
			c.currentTag != "a" && c.currentTag != "code" && c.currentTag != "pre" {
			data = " " + data
		}
		c.precedingStressed = false
	}

	if !c.code && !c.pre {
		data = escapeMdSection(data)
	}
	c.precedingData = data
	c.output(data, true, false, false)
}

// finish ends the document and gives the text before the line wrap.
func (c *converter) finish() string {
	c.pbr()
	c.output("", false, false, true)
	return c.out.String()
}

// escapeMdSection escapes the characters that Markdown reads as marks in a section of
// text.
func escapeMdSection(s string) string {
	// Escape a backslash that comes before a character that Markdown can escape.
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) && strings.IndexByte("\\`*_{}[]()#+-.!", s[i+1]) >= 0 {
			b.WriteByte('\\')
		}
		b.WriteByte(s[i])
	}
	s = mdDotMatcher.ReplaceAllString(b.String(), `${1}\${2}`)
	s = mdPlusMatcher.ReplaceAllString(s, `${1}\${2}`)
	return mdDashMatcher.ReplaceAllString(s, `${1}\${2}`)
}

// skipwrap tells if a line, which is not empty, must stay as it is: a code block or a
// list item.
func skipwrap(para string) bool {
	if strings.HasPrefix(para, "    ") || strings.HasPrefix(para, "\t") {
		return true
	}
	// A line that starts with "--" and no third "-" is a dash, so it wraps.
	stripped := strings.TrimLeftFunc(para, unicode.IsSpace)
	if strings.HasPrefix(stripped, "--") && len(stripped) > 2 && stripped[2] != '-' {
		return false
	}
	if (strings.HasPrefix(stripped, "-") || strings.HasPrefix(stripped, "*")) &&
		!strings.HasPrefix(stripped, "**") {
		return true
	}
	return orderedListMatcher.MatchString(stripped) || unorderedListMatcher.MatchString(stripped)
}

// optwrap wraps each line of s at bodyWidth.
func optwrap(s string) string {
	var result strings.Builder
	newlines := 0
	for para := range strings.SplitSeq(s, "\n") {
		if para == "" {
			if newlines < 2 {
				result.WriteString("\n")
				newlines++
			}
			continue
		}
		if skipwrap(para) {
			if !spacePlusMatcher.MatchString(para) {
				result.WriteString(para + "\n")
				newlines = 1
			}
			continue
		}
		indent := ""
		if strings.HasPrefix(para, "  "+ulItemMark) {
			indent = "    "
		} else if strings.HasPrefix(para, "> ") {
			indent = "> "
		}
		result.WriteString(strings.Join(wrap(para, indent), "\n"))
		switch {
		case strings.HasSuffix(para, "  "):
			result.WriteString("  \n")
			newlines = 1
		case indent != "":
			result.WriteString("\n")
			newlines = 1
		default:
			result.WriteString("\n\n")
			newlines = 2
		}
	}
	return result.String()
}

// wrap breaks para into lines of at most bodyWidth code points, at spaces. Each line after
// the first starts with indent. A word that is longer than a line stays whole, on a line of
// its own. The spaces at the start of para stay, and so do the spaces between two words on
// one line. The spaces where a line breaks go.
func wrap(para, indent string) []string {
	var lines []string
	line, space := "", ""
	width := bodyWidth
	for _, chunk := range wordOrSpaces.FindAllString(para, -1) {
		if chunk[0] == ' ' {
			space = chunk
			continue
		}
		if line != "" && utf8.RuneCountInString(line+space+chunk) > width {
			lines = append(lines, line)
			line, space = "", ""
			width = bodyWidth - len(indent)
		}
		if line != "" || len(lines) == 0 {
			line += space
		}
		line += chunk
		space = ""
	}
	if line != "" {
		lines = append(lines, line)
	}
	for i := 1; i < len(lines); i++ {
		lines[i] = indent + lines[i]
	}
	return lines
}
