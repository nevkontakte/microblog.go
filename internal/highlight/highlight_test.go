// Translated from app/utils/highlight.py.

package highlight_test

import (
	"crypto/sha256"
	"encoding/base64"
	"strings"
	"testing"

	"github.com/nevkontakte/microblog.go/internal/config"
	"github.com/nevkontakte/microblog.go/internal/highlight"
)

func TestLexerAlias(t *testing.T) {
	tests := []struct {
		language string
		want     string
		wantOK   bool
	}{
		{"Python3", "python", true},
		{"python", "python", true},
		{"", "", false},
		{"no-such-language", "", false},
	}
	for _, tt := range tests {
		got, ok := highlight.LexerAlias(tt.language)
		if got != tt.want || ok != tt.wantOK {
			t.Errorf("LexerAlias(%q) = %q, %v; want %q, %v", tt.language, got, ok, tt.want, tt.wantOK)
		}
	}
}

func TestInit(t *testing.T) {
	old := config.CodeHighlightingTheme
	defer func() { config.CodeHighlightingTheme = old }()

	config.CodeHighlightingTheme = "friendly_grayscale"
	if err := highlight.Init(); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(highlight.CSS, "pre { line-height: 125%; }") {
		t.Errorf("CSS starts with %q", highlight.CSS[:40])
	}
	sum := sha256.Sum256([]byte(highlight.CSS))
	if want := base64.StdEncoding.EncodeToString(sum[:]); highlight.CSSHash != want {
		t.Errorf("CSSHash = %q, want %q", highlight.CSSHash, want)
	}

	config.CodeHighlightingTheme = "no-such-theme"
	if err := highlight.Init(); err == nil {
		t.Error("Init with an unknown theme gave no error")
	}
}

func TestHighlightWithoutLexer(t *testing.T) {
	tests := []struct {
		name, in, want string
	}{
		{
			"class values are split and joined",
			`<pre><code class="a  b">x &lt; y</code></pre>`,
			`<pre><div class="a b highlight">x &lt; y</div></pre>`,
		},
		{
			"only a code in a pre",
			`<p>hi</p><pre><code>plain</code></pre><code>inline</code>`,
			`<p>hi</p><pre><div class="highlight">plain</div></pre><code>inline</code>`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := highlight.Highlight(tt.in)
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("Highlight(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestHighlightWithLexer(t *testing.T) {
	tests := []struct {
		name, in string
		prefix   string
		contains []string
		absent   []string
	}{
		{
			// The lexer gets the escaped HTML (BUG(port)), so the page shows "&lt;" as text.
			name:     "plain text, br and escaped markup",
			in:       `<pre><code data-microblogpub-lexer="text">print("a") &lt; b` + "\n" + `c<br>d</code></pre>`,
			prefix:   `<div class="highlight"><pre>`,
			contains: []string{`print(&#34;a&#34;) &amp;lt; b`, "c\n"},
			absent:   []string{"<br", "<code"},
		},
		{
			name:     "unknown lexer falls back to plain text",
			in:       `<pre><code data-microblogpub-lexer="no-such-language">x</code></pre>`,
			prefix:   `<div class="highlight"><pre>`,
			contains: []string{"x"},
		},
		{
			name:     "token classes of Pygments",
			in:       `<pre><code data-microblogpub-lexer="python">def f(x) -&gt; int: return 'a'</code></pre>`,
			prefix:   `<div class="highlight"><pre>`,
			contains: []string{`<span class="k">def</span>`, `<span class="nf">f</span>`, "-&gt;"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := highlight.Highlight(tt.in)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.HasPrefix(got, tt.prefix) {
				t.Errorf("output %q does not start with %q", got, tt.prefix)
			}
			for _, s := range tt.contains {
				if !strings.Contains(got, s) {
					t.Errorf("output %q does not contain %q", got, s)
				}
			}
			for _, s := range tt.absent {
				if strings.Contains(got, s) {
					t.Errorf("output %q contains %q", got, s)
				}
			}
		})
	}
}

func TestHighlightKeepsTheTextAsPygmentsDoes(t *testing.T) {
	// The shape that render_block_code in app/source.py writes: a newline after <code> and
	// before </code>, and the code ends in a newline.
	in := `<pre><code data-microblogpub-lexer="python">` + "\nx = 1\n\n" + `</code></pre>`
	got, err := highlight.Highlight(in)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got, "<pre>\n") {
		t.Errorf("output %q has a newline before the code", got)
	}
	if want := "1</span>\n</pre>"; !strings.Contains(got, want) {
		t.Errorf("output %q does not contain %q: one newline must follow the code", got, want)
	}
	if strings.Contains(got, "\n\n") {
		t.Errorf("output %q has an empty line", got)
	}
}

func TestHighlightWritesNoSpanWithoutTokenClass(t *testing.T) {
	in := `<pre><code data-microblogpub-lexer="python">` + "a = 1\nb = 2\n" + `</code></pre>`
	got, err := highlight.Highlight(in)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got, "<span>") {
		t.Errorf("output %q has a span without a class", got)
	}
}

func TestHighlightAliasOfPygmentsOnly(t *testing.T) {
	// Pygments has the alias "ecl", chroma has not. lexers.Get("ecl") matches a file name
	// glob and gives the Prolog lexer, but the page shows plain text.
	in := `<pre><code data-microblogpub-lexer="ecl">` + "a(b) :- c.\n" + `</code></pre>`
	got, err := highlight.Highlight(in)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got, "<span") {
		t.Errorf("output %q has tokens: the lexer is not plain text", got)
	}
}

func TestHighlightTwoCodesWithLexerInOnePre(t *testing.T) {
	in := `<pre><code data-microblogpub-lexer="text">a</code><code data-microblogpub-lexer="text">b</code></pre>`
	if got, err := highlight.Highlight(in); err == nil {
		t.Errorf("Highlight(%q) = %q, want an error", in, got)
	}
}

func TestHighlightCache(t *testing.T) {
	in := `<pre><code>cached</code></pre>`
	first, err := highlight.Highlight(in)
	if err != nil {
		t.Fatal(err)
	}
	second, err := highlight.Highlight(in)
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Errorf("results differ: %q and %q", first, second)
	}
}
