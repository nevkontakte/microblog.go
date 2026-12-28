// SPDX-License-Identifier: GPL-3.0-only

package html2text_test

import (
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/nevkontakte/microblog.go/internal/html2text"
)

func TestConvert(t *testing.T) {
	// The inputs have the form that the Markdown renderer of the application gives. The
	// expected values are what the original gives, except where a comment says otherwise:
	// h = html2text.HTML2Text(); h.ignore_links = True; h.ignore_images = True; h.handle(in)
	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "paragraphs", in: "<p>one</p>\n<p>two</p>\n", want: "one\n\ntwo\n\n"},
		{name: "br", in: "<p>one<br />\ntwo</p>\n", want: "one  \ntwo\n\n"},
		{
			name: "br in blockquote",
			in:   "<blockquote>\n<p>one<br />\ntwo</p>\n</blockquote>\n",
			want: "> one  \n>  two\n\n",
		},
		{
			name: "emphasis",
			in:   "<p>a <em>b</em> <strong>c</strong> <del>d</del></p>\n",
			want: "a _b_ **c** ~~d~~\n\n",
		},
		{name: "emphasis against a word", in: "<p>a<em>b</em>c</p>\n", want: "a _b_ c\n\n"},
		{name: "inline code", in: "<p>run <code>a*b</code> now</p>\n", want: "run `a*b` now\n\n"},
		{
			name: "code block",
			in:   "<pre><code>x := 1\n  y := x * 2\n</code></pre>\n",
			want: "\n    x := 1\n      y := x * 2\n    \n\n",
		},
		{
			name: "unordered list",
			in:   "<ul>\n<li>a</li>\n<li>b</li>\n</ul>\n",
			want: "  * a\n  * b\n\n",
		},
		{
			name: "ordered list with start",
			in:   "<ol start=\"3\">\n<li>a</li>\n<li>b</li>\n</ol>\n",
			want: "  3. a\n  4. b\n\n",
		},
		{
			name: "nested lists",
			in:   "<ul>\n<li>a\n<ol>\n<li>b</li>\n</ol>\n</li>\n<li>c</li>\n</ul>\n",
			want: "  * a \n    1. b\n  * c\n\n",
		},
		{
			name: "blockquote",
			in:   "<p>a</p>\n<blockquote>\n<p>b</p>\n</blockquote>\n<p>c</p>\n",
			want: "a\n\n> b\n\nc\n\n",
		},
		{name: "heading", in: "<h2>title</h2>\n<p>text</p>\n", want: "## title\n\ntext\n\n"},
		{name: "horizontal rule", in: "<p>a</p>\n<hr />\n<p>b</p>\n", want: "a\n\n* * *\n\nb\n\n"},
		{
			name: "mention, hashtag, link and image",
			in: `<p>Hi <span class="h-card"><a href="https://r.example/@bob" ` +
				`class="u-url mention">@<span>bob</span></a></span>, ` +
				`<a href="https://me.example/t/go" class="mention hashtag" rel="tag">` +
				`#<span>go</span></a> <a href="https://go.dev/">docs</a> ` +
				`<img src="x.png" alt="alt" /></p>` + "\n",
			want: "Hi @bob, #go docs\n\n",
		},
		{
			name: "table",
			in: "<table>\n<thead>\n<tr>\n<th>a</th>\n<th>b</th>\n</tr>\n</thead>\n" +
				"<tbody>\n<tr>\n<td>c</td>\n<td>d</td>\n</tr>\n</tbody>\n</table>\n",
			want: "a | b  \n---|---  \nc | d\n\n",
		},
		{
			name: "wrapped line",
			in:   "<p>" + strings.Repeat("word ", 20) + "end</p>",
			want: strings.Repeat("word ", 14) + "word\n" + strings.Repeat("word ", 5) + "end\n\n",
		},
		{
			name: "escaped line starts",
			in:   "<p>1. a</p>\n<p>+ b</p>\n<p>- c</p>\n",
			want: "1\\. a\n\n\\+ b\n\n\\- c\n\n",
		},
		{name: "number sign and asterisk", in: "<p># a *b* _c_</p>\n", want: "# a *b* _c_\n\n"},
		{name: "backslash before a mark", in: "<p>a\\*b</p>\n", want: "a\\\\*b\n\n"},
		{
			name: "character references",
			in:   "<p>a &amp; b &lt;c&gt; &quot;d&quot;</p>\n",
			want: "a & b <c> \"d\"\n\n",
		},
		{
			name: "script and style",
			in:   "<script>a</script><style>b</style><p>c</p>\n",
			want: "c\n\n",
		},
		{name: "empty", in: "", want: "\n\n"},

		// The known differences of the port (package comment). The original gives
		// "(C) --", "_a &b_" and "... self-\nhosting".
		{name: "reference with an ASCII text", in: "<p>&copy; &mdash;</p>\n", want: "© —\n\n"},
		{name: "reference in emphasis", in: "<p><em>a&amp;b</em></p>\n", want: "_a&b_\n\n"},
		{
			name: "hyphenated word at the end of a line",
			in:   "<p>" + strings.Repeat("word ", 14) + "self-hosting</p>",
			want: strings.Repeat("word ", 13) + "word\nself-hosting\n\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if diff := cmp.Diff(tt.want, html2text.Convert(tt.in)); diff != "" {
				t.Errorf("html2text.Convert(%q) returned diff (-want,+got):\n%s", tt.in, diff)
			}
		})
	}
}
