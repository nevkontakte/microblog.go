// Port of emoji.replace_emoji of emoji 1.7.0 (rulebook §1). No file of the original. The
// file NOTICE gives the license notices of emoji and of the Unicode data.

// Package unicodeemoji finds the Unicode emoji of a text, as the Python library emoji
// 1.7.0 does.
package unicodeemoji

import (
	"strings"
	"unicode/utf8"
)

// prefixes has a key for each emoji, and for each start of an emoji that ends between two
// code points. The value is true when the key is an emoji itself.
var prefixes = makePrefixes(emojis)

// makePrefixes makes the table prefixes from a list of emoji.
func makePrefixes(emojis []string) map[string]bool {
	prefixes := make(map[string]bool, len(emojis))
	for _, emoji := range emojis {
		// The index of a range over a string is the start of a code point.
		for end := range emoji {
			if start := emoji[:end]; !prefixes[start] {
				prefixes[start] = false
			}
		}
		prefixes[emoji] = true
	}
	return prefixes
}

// Replace returns text with each emoji replaced by the result of replace, as
// emoji.replace_emoji of emoji 1.7.0 does with its default arguments and a callable.
// replace gets the code points of one emoji, as they stand in text. Its result is not
// searched again.
//
// An emoji is a key of EMOJI_DATA of emoji 1.7.0, of any status: also a component, such as
// a skin tone alone, and a form without U+FE0F. At each position, Replace reads as far as
// the text is the start of some emoji. The text that it read is an emoji, or there is no
// emoji at this position: Replace does not fall back to a shorter one. It then continues
// at the next code point. So in a sequence that stops in the middle of a longer emoji,
// the first code point can stay as it is.
//
// Replace also removes each variation selector (U+FE0E and U+FE0F) that is not part of an
// emoji, also in a text without emoji. Bytes that are not valid UTF-8 stay as they are.
func Replace(text string, replace func(emoji string) string) string {
	var result strings.Builder
	for i := 0; i < len(text); {
		// This is the walk of the search tree of demojize(), not a search for the longest
		// emoji. The get_emoji_regexp() of the library can give other matches, but
		// replace_emoji does not use it.
		end := i
		for end < len(text) {
			_, size := utf8.DecodeRuneInString(text[end:])
			if _, ok := prefixes[text[i:end+size]]; !ok {
				break
			}
			end += size
		}
		// BUG(port): demojize() does not fall back to a shorter emoji when the walk stops
		// inside a longer one, so it misses that emoji.
		if prefixes[text[i:end]] {
			result.WriteString(replace(text[i:end]))
			i = end
			continue
		}

		_, size := utf8.DecodeRuneInString(text[i:])
		// BUG(port): demojize() removes a variation selector that is not part of an emoji.
		if char := text[i : i+size]; char != "\ufe0e" && char != "\ufe0f" {
			result.WriteString(char)
		}
		i += size
	}
	return result.String()
}

// PORT STATUS: confidence=high todos=0
