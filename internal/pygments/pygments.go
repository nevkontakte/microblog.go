// Port of the style friendly_grayscale of Pygments 2.15.1 (ADR 0043). No file of the
// original. The file NOTICE gives the license notice of Pygments.

// Package pygments holds the Pygments styles that the original uses and that chroma does
// not have.
package pygments

import "github.com/alecthomas/chroma/v3"

// FriendlyGrayscale is the Pygments style friendly_grayscale, the default theme of
// microblog.pub. Chroma does not have it, and no chroma style is close. The entries are
// those of pygments/styles/friendly_grayscale.py in Pygments 2.15.1.
var FriendlyGrayscale = chroma.MustNewStyle("friendly_grayscale", chroma.StyleEntries{
	chroma.Background:     "bg:#f0f0f0",
	chroma.LineHighlight:  "bg:#ffffcc",
	chroma.TextWhitespace: "#bbbbbb",
	chroma.Comment:        "italic #959595",
	chroma.CommentPreproc: "noitalic #575757",
	chroma.CommentSpecial: "noitalic bg:#F4F4F4",
	// In Pygments, Comment.PreprocFile is a child of Comment. In chroma, it is a child of
	// CommentPreproc, so it needs the style of Comment here.
	chroma.CommentPreprocFile:    "italic #959595",
	chroma.Keyword:               "bold #575757",
	chroma.KeywordPseudo:         "nobold",
	chroma.KeywordType:           "nobold #4F4F4F",
	chroma.Operator:              "#666666",
	chroma.OperatorWord:          "bold #575757",
	chroma.NameBuiltin:           "#575757",
	chroma.NameFunction:          "#3F3F3F",
	chroma.NameClass:             "bold #7E7E7E",
	chroma.NameNamespace:         "bold #7E7E7E",
	chroma.NameException:         "#575757",
	chroma.NameVariable:          "#9A9A9A",
	chroma.NameConstant:          "#A5A5A5",
	chroma.NameLabel:             "bold #363636",
	chroma.NameEntity:            "bold #848484",
	chroma.NameAttribute:         "#707070",
	chroma.NameTag:               "bold #3B3B3B",
	chroma.NameDecorator:         "bold #555555",
	chroma.LiteralString:         "#717171",
	chroma.LiteralStringDoc:      "italic",
	chroma.LiteralStringInterpol: "italic #9F9F9F",
	chroma.LiteralStringEscape:   "bold #717171",
	chroma.LiteralStringRegex:    "#575757",
	chroma.LiteralStringSymbol:   "#676767",
	chroma.LiteralStringOther:    "#7E7E7E",
	chroma.LiteralNumber:         "#888888",
	chroma.GenericHeading:        "bold #373737",
	chroma.GenericSubheading:     "bold #5A5A5A",
	chroma.GenericDeleted:        "#545454",
	chroma.GenericInserted:       "#7D7D7D",
	chroma.GenericError:          "#898989",
	chroma.GenericEmph:           "italic",
	chroma.GenericStrong:         "bold",
	chroma.GenericPrompt:         "bold #7E7E7E",
	chroma.GenericOutput:         "#888888",
	chroma.GenericTraceback:      "#6D6D6D",
	chroma.Error:                 "border:#898989",
})
