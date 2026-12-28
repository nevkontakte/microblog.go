// No file of the original: the Pygments styles of the original in chroma (ADR 0043).

package highlight

import (
	"fmt"
	"log/slog"

	"github.com/alecthomas/chroma/v3"
	"github.com/alecthomas/chroma/v3/styles"

	"github.com/nevkontakte/microblog.go/internal/pygments"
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

// themeStyle gives the chroma style for the name of a theme: a chroma style, or a
// Pygments style through the maps above. A substitute gives a warning in the log. An
// unknown name is an error, as in the original.
func themeStyle(name string) (*chroma.Style, error) {
	if name == pygments.FriendlyGrayscale.Name {
		return pygments.FriendlyGrayscale, nil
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
