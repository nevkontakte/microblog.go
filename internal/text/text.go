// Translated from app/utils/text.py.

// Package text has the text helpers of the port: Python's lower-casing and white space,
// and slugify.
package text

import (
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// PySpace is the set of characters that Python's \s matches. Put it inside a bracket
// expression. The rulebook (§2, "Unicode classes in a pattern") gives the set.
const PySpace = `\t\n\v\f\r\x{1c}-\x{1f}\x{85}\p{Z}`

var (
	nonSlugChar   = regexp.MustCompile(`[^\p{L}\p{N}_` + PySpace + `-]`)
	slugSeparator = regexp.MustCompile(`[-` + PySpace + `]+`)
	edgeSpace     = regexp.MustCompile(`^[` + PySpace + `]+|[` + PySpace + `]+$`)
)

// PyStrip gives the result of Python's str.strip(): s without the characters of PySpace
// at its start and at its end.
func PyStrip(s string) string {
	return edgeSpace.ReplaceAllString(s, "")
}

// PyLower gives the result of Python 3.11's str.lower(). It differs from
// strings.ToLower for U+0130 and for a capital sigma at the end of a word.
func PyLower(s string) string {
	runes := []rune(s)
	var b strings.Builder
	for i, r := range runes {
		switch {
		case r == 0x130:
			b.WriteString("i̇")
		case r == 0x3a3:
			if isFinalSigma(runes, i) {
				b.WriteRune('ς')
			} else {
				b.WriteRune('σ')
			}
		default:
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}

// isFinalSigma tells if the capital sigma at runes[i] ends a word: a cased letter comes
// before it, and none comes after it, when the case-ignorable characters are skipped.
func isFinalSigma(runes []rune, i int) bool {
	j := i - 1
	for j >= 0 && isCaseIgnorable(runes[j]) {
		j--
	}
	if j < 0 || !isCased(runes[j]) {
		return false
	}
	k := i + 1
	for k < len(runes) && isCaseIgnorable(runes[k]) {
		k++
	}
	return k == len(runes) || !isCased(runes[k])
}

// isCased is the Unicode property Cased.
func isCased(r rune) bool {
	return unicode.IsLower(r) || unicode.IsUpper(r) || unicode.IsTitle(r) ||
		unicode.Is(unicode.Other_Lowercase, r) || unicode.Is(unicode.Other_Uppercase, r)
}

// isCaseIgnorable is the Unicode property Case_Ignorable.
func isCaseIgnorable(r rune) bool {
	switch r {
	// The characters with Word_Break MidLetter, MidNumLet or Single_Quote.
	case 0x27, 0x2e, 0x3a, 0xb7, 0x387, 0x55f, 0x5f4, 0x2018, 0x2019, 0x2024, 0x2027,
		0xfe13, 0xfe52, 0xfe55, 0xff07, 0xff0e, 0xff1a:
		return true
	}
	return unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf, unicode.Lm, unicode.Sk)
}

func Slugify(text string) string {
	value := norm.NFKC.String(text)
	value = nonSlugChar.ReplaceAllString(PyLower(value), "")
	value = slugSeparator.ReplaceAllString(value, "-")
	return strings.Trim(value, "-_")
}

// PORT STATUS: confidence=high todos=0
