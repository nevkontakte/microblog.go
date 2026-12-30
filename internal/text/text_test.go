package text_test

import (
	"testing"

	"github.com/nevkontakte/microblog.go/internal/text"
)

func TestPyLower(t *testing.T) {
	// Probe: `ascii(s.lower())`, in Python 3.11.
	tests := []struct{ name, in, want string }{
		{"ascii", "Hello, World 42", "hello, world 42"},
		{"non-ASCII letters", "ÉÀ Ñ Ǆ", "éà ñ ǆ"},
		{"titlecase letter", "ǅ", "ǆ"},
		{"U+0130 gives i and a combining dot", "İSTANBUL", "i\u0307stanbul"},
		{"final sigma at the end of a word", "ΟΔΟΣ", "οδος"},
		{"final sigma before a space", "ΟΔΟΣ ΑΒ", "οδος αβ"},
		{"final sigma before punctuation", "ΑΣ!", "ας!"},
		{"final sigma before a hyphen", "ΑΣ-", "ας-"},
		{"final sigma before a digit", "ΑΣ1", "ας1"},
		{"final sigma before a full stop", "ΟΔΟΣ.", "οδος."},
		{"sigma alone", "Σ", "σ"},
		{"sigma at the start of a word", "ΣΑ", "σα"},
		{"sigma between letters", "ΑΣΑ", "ασα"},
		{"sigma between letters and an apostrophe", "ΑΣ'Β", "ασ'β"},
		{"sigma after a full stop", "Σ.Α", "σ.α"},
		{"two sigmas at the end of a word", "ΑΣΣ", "ασς"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := text.PyLower(tt.in); got != tt.want {
				t.Errorf("want: text.PyLower(%q) returns %q; got: %q", tt.in, tt.want, got)
			}
		})
	}
}

func TestSlugify(t *testing.T) {
	// Probe: `ascii(slugify(s))`, with `slugify` of app/utils/text.py.
	tests := []struct{ name, in, want string }{
		{"punctuation is dropped", "Hello, World!", "hello-world"},
		{"digits", "2024 Q1", "2024-q1"},
		{"spaces collapse and trim", "  Hello   World  ", "hello-world"},
		{"Latin letters with accents", "Ünïcödé Çafé", "ünïcödé-çafé"},
		{"CJK letters", "日本語 テスト", "日本語-テスト"},
		{"Greek final sigma", "ΟΔΟΣ", "οδος"},
		{"U+0130 loses its combining dot", "İstanbul", "istanbul"},
		{"PySpace characters", "a\tb\nc\x1cd\u0085e f g", "a-b-c-d-e-f-g"},
		{"line separator", "a\u2028b", "a-b"},
		{"hyphens and underscores at the ends", "-_a-_", "a"},
		{"underscore inside", "a_b-c", "a_b-c"},
		{"hyphens collapse but underscores stay", "a--b__c", "a-b__c"},
		{"only punctuation", "!!!", ""},
		{"full stop and slash are dropped", "a.b/c", "abc"},
		{"NFKC ligature", "ﬁne", "fine"},
		{"NFKC full-width letters and space", "ＡＢＣ　１２３", "abc-123"},
		{"NFKC superscripts and circled digit", "²³ ①", "23-1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := text.Slugify(tt.in); got != tt.want {
				t.Errorf("want: text.Slugify(%q) returns %q; got: %q", tt.in, tt.want, got)
			}
		})
	}
}

func TestPyStrip(t *testing.T) {
	// space is each character for which str.isspace() of Python 3.11 is true.
	const space = "\t\n\v\f\r\x1c\x1d\x1e\x1f \u0085\u00a0\u1680\u2000\u2001\u2002\u2003" +
		"\u2004\u2005\u2006\u2007\u2008\u2009\u200a\u2028\u2029\u202f\u205f\u3000"
	// Probe: `ascii(s.strip())`, in Python 3.11.
	tests := []struct{ name, in, want string }{
		{
			"each space character at the ends and inside",
			space + "a" + space + "b" + space,
			"a" + space + "b",
		},
		{"only spaces", " \t\n", ""},
		{"zero width space and byte order mark stay", "\u200b a \ufeff", "\u200b a \ufeff"},
		{"Mongolian vowel separator stays", "\u180e", "\u180e"},
		{"NUL stays", "\x00a\x00", "\x00a\x00"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := text.PyStrip(tt.in); got != tt.want {
				t.Errorf("want: text.PyStrip(%q) returns %q; got: %q", tt.in, tt.want, got)
			}
		})
	}
}
