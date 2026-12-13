// Library port, no Python file (SOURCE `-`): the Pygments styles that chroma does not have
// (ADR 0043).

package highlight

import (
	"fmt"
	"log/slog"

	"github.com/alecthomas/chroma/v3"
	"github.com/alecthomas/chroma/v3/styles"
)

// renamedStyles maps a Pygments style to the chroma style with the same colors under
// another name.
var renamedStyles = map[string]string{
	"default":      "pygments",
	"gruvbox-dark": "gruvbox",
	"one-dark":     "onedark",
}

// substituteStyles maps a Pygments style that chroma does not have to the chroma style
// with the closest colors (ADR 0043). Only nord-darker has a close match: nord has its
// token colors and a lighter background.
var substituteStyles = map[string]string{
	"inkpot":      "kanagawa-wave",
	"lilypond":    "algol_nu",
	"material":    "nord",
	"nord-darker": "nord",
	"sas":         "modus-operandi",
	"staroffice":  "lovelace",
	"stata":       "xcode",
	"stata-dark":  "nord",
	"stata-light": "xcode",
	"zenburn":     "evergarden",
}

// friendlyGrayscale is the Pygments style friendly_grayscale, the default theme of the
// original. Chroma does not have it, and no chroma style is close. The entries are those
// of pygments/styles/friendly_grayscale.py in Pygments 2.15.1 (BSD license, copyright
// 2006-2023 by the Pygments team).
var friendlyGrayscale = chroma.MustNewStyle("friendly_grayscale", chroma.StyleEntries{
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

// themeStyle gives the chroma style for the name of a theme: a chroma style, or a
// Pygments style through the maps above. A substitute gives a warning in the log. An
// unknown name is an error, as in the original.
func themeStyle(name string) (*chroma.Style, error) {
	if name == friendlyGrayscale.Name {
		return friendlyGrayscale, nil
	}
	chromaName := name
	if renamed, ok := renamedStyles[name]; ok {
		chromaName = renamed
	} else if substitute, ok := substituteStyles[name]; ok {
		slog.Warn("chroma does not have this code highlighting theme, so the port uses the closest one",
			"theme", name, "substitute", substitute)
		chromaName = substitute
	}
	style, ok := styles.Lookup(chromaName)
	if !ok {
		return nil, fmt.Errorf("unknown code highlighting theme %q", name)
	}
	return style, nil
}
