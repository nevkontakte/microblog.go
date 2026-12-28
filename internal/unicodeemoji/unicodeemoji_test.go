package unicodeemoji_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/nevkontakte/microblog.go/internal/unicodeemoji"
)

// markCodePoints returns the code points of emoji in hexadecimal, joined by "-" and in
// square brackets, so that a test shows what Replace gave to its replace function.
func markCodePoints(emoji string) string {
	var codes []string
	for _, r := range emoji {
		codes = append(codes, strconv.FormatInt(int64(r), 16))
	}
	return "[" + strings.Join(codes, "-") + "]"
}

func TestReplace(t *testing.T) {
	// The expected values come from emoji 1.7.0:
	//
	//	mark = lambda e, d: "[" + "-".join(hex(ord(c))[2:] for c in e) + "]"
	//	emoji.replace_emoji(s, replace=mark)
	tests := []struct {
		name string
		text string
		want string
	}{
		{name: "no emoji", text: "Hello, World!", want: "Hello, World!"},
		{name: "one emoji", text: "Hi \U0001f600!", want: "Hi [1f600]!"},
		{
			name: "ZWJ sequence",
			text: "\U0001f468\u200d\U0001f469\u200d\U0001f467",
			want: "[1f468-200d-1f469-200d-1f467]",
		},
		{name: "flag", text: "\U0001f1eb\U0001f1f7", want: "[1f1eb-1f1f7]"},
		{name: "skin tone alone", text: "\U0001f3fd", want: "[1f3fd]"},
		{
			name: "keycap with and without U+FE0F",
			text: "#\ufe0f\u20e3 #\u20e3",
			want: "[23-fe0f-20e3] [23-20e3]",
		},
		{
			name: "emoji with and without U+FE0F",
			text: "\u2764\ufe0f \u2764",
			want: "[2764-fe0f] [2764]",
		},
		// BUG(port): the original removes a variation selector that is not part of an emoji.
		{name: "lone variation selectors", text: "a\ufe0fb\ufe0ec", want: "abc"},
		// BUG(port): the original does not fall back to the shorter emoji U+1F468.
		{name: "partial sequence", text: "\U0001f468\u200da", want: "\U0001f468\u200da"},
		{name: "sequence cut at the end", text: "a\U0001f468\u200d", want: "a\U0001f468\u200d"},
		// No Python probe: a Python str cannot hold bytes that are not valid UTF-8.
		{name: "invalid UTF-8", text: "\xff\U0001f600\xf0\x9f", want: "\xff[1f600]\xf0\x9f"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := unicodeemoji.Replace(tt.text, markCodePoints)
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("unicodeemoji.Replace(%q, markCodePoints) returned diff (-want,+got):\n%s",
					tt.text, diff)
			}
		})
	}
}

func TestReplaceDoesNotSearchTheResult(t *testing.T) {
	const text = "a\U0001f600b"
	// The expected value comes from emoji 1.7.0:
	//
	//	emoji.replace_emoji("a\U0001F600b", replace=lambda e, d: "<" + e + ">")
	const want = "a<\U0001f600>b"

	got := unicodeemoji.Replace(text, func(emoji string) string { return "<" + emoji + ">" })

	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("unicodeemoji.Replace(%q, wrap) returned diff (-want,+got):\n%s", text, diff)
	}
}
