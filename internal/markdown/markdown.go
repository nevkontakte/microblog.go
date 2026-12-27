// Translated from mistletoe 0.9.0 (mistletoe/__init__.py).

// Package markdown renders Markdown to HTML with goldmark's own HTML renderer, in place of
// mistletoe's markdown() function (ADR 0041). The HTML is the same document as
// mistletoe's for common input. ADR 0041 lists the known differences.
package markdown

import (
	"bytes"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/renderer/html"
)

// New makes a converter that reads CommonMark with tables and strikethrough, as mistletoe
// does, and then applies extensions, for example the custom tokens of a renderer. Raw HTML
// passes through, as in mistletoe: the HTML is sanitized where it is displayed, not here.
// XHTML gives "<br />" and "<img ... />", as mistletoe writes them.
func New(extensions ...goldmark.Extender) goldmark.Markdown {
	return goldmark.New(
		goldmark.WithExtensions(extension.Table, extension.Strikethrough),
		goldmark.WithRendererOptions(html.WithXHTML(), html.WithUnsafe()),
		goldmark.WithExtensions(extensions...),
	)
}

// converter is the converter without extensions.
var converter = New()

// Markdown is mistletoe's markdown(text) with the default HTMLRenderer.
func Markdown(text string) string {
	var buf bytes.Buffer
	if err := converter.Convert([]byte(text), &buf); err != nil {
		panic(err) // goldmark's Convert fails only on a write error, and a Buffer has none.
	}
	return buf.String()
}

// PORT STATUS: confidence=high todos=0
