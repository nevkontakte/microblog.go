// Translated from app/utils/highlight.py.

package highlight_test

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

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
		{"javascript", "js", true}, // chroma's first alias, which Pygments has too
		{"markdown", "md", true},   // the name of chroma's lexer
		{"shell-session", "console", true},
		{"ecl", "", false}, // Pygments only; lexers.Get matches a file name
		{"", "", false},
		{"no-such-language", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.language, func(t *testing.T) {
			got, ok := highlight.LexerAlias(tt.language)
			if got != tt.want || ok != tt.wantOK {
				t.Errorf("LexerAlias(%q) = %q, %v; want %q, %v", tt.language, got, ok, tt.want, tt.wantOK)
			}
		})
	}
}

func TestInit(t *testing.T) {
	old := config.CodeHighlightingTheme
	t.Cleanup(func() { config.CodeHighlightingTheme = old })

	t.Run("CSS and hash", func(t *testing.T) {
		config.CodeHighlightingTheme = "friendly_grayscale"
		if err := highlight.Init(); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(highlight.CSS, ".chroma .k { ") {
			t.Errorf("CSS has no rule for keywords: %q", highlight.CSS)
		}
		sum := sha256.Sum256([]byte(highlight.CSS))
		if want := base64.StdEncoding.EncodeToString(sum[:]); highlight.CSSHash != want {
			t.Errorf("CSSHash = %q, want %q", highlight.CSSHash, want)
		}
	})

	for _, theme := range []string{
		"default",          // a Pygments name of a chroma style
		"zenburn",          // a Pygments style with a substitute
		"catppuccin-mocha", // a chroma-only style
	} {
		t.Run(theme, func(t *testing.T) {
			config.CodeHighlightingTheme = theme
			if err := highlight.Init(); err != nil {
				t.Error(err)
			}
		})
	}

	t.Run("unknown theme", func(t *testing.T) {
		config.CodeHighlightingTheme = "no-such-theme"
		if err := highlight.Init(); err == nil {
			t.Error("Init gave no error")
		}
	})
}

func TestHighlight(t *testing.T) {
	tests := []struct {
		name, in, want string
	}{
		{
			name: "no lexer: the code becomes a div with the class highlight",
			in:   `<pre><code class="a  b">x &lt; y</code></pre>`,
			want: `<pre><div class="a b highlight">x &lt; y</div></pre>`,
		},
		{
			name: "only a code in a pre",
			in:   `<p>hi</p><pre><code>plain</code></pre><code>inline</code>`,
			want: `<p>hi</p><pre><div class="highlight">plain</div></pre><code>inline</code>`,
		},
		{
			// The lexer gets the escaped HTML (BUG(port)), so the page shows "&lt;" as text.
			name: "plain text, br and escaped markup",
			in:   `<pre><code data-microblogpub-lexer="text">print("a") &lt; b` + "\n" + `c<br>d</code></pre>`,
			want: `<div class="highlight"><pre class="chroma">print(&#34;a&#34;) &amp;lt; b` + "\nc\nd\n" + `</pre></div>`,
		},
		{
			name: "unknown lexer: plain text",
			in:   `<pre><code data-microblogpub-lexer="no-such-language">x</code></pre>`,
			want: `<div class="highlight"><pre class="chroma">x` + "\n" + `</pre></div>`,
		},
		{
			// Pygments has the alias "ecl", chroma has not. lexers.Get("ecl") matches a file
			// name and gives the Prolog lexer.
			name: "alias of Pygments only: plain text",
			in:   `<pre><code data-microblogpub-lexer="ecl">` + "a(b) :- c.\n" + `</code></pre>`,
			want: `<div class="highlight"><pre class="chroma">a(b) :- c.` + "\n" + `</pre></div>`,
		},
		{
			name: "token classes and the arrow of a return type",
			in:   `<pre><code data-microblogpub-lexer="python">def f(x) -&gt; int: return 'a'</code></pre>`,
			want: `<div class="highlight"><pre class="chroma"><span class="k">def</span> <span class="nf">f</span>` +
				`<span class="p">(</span><span class="n">x</span><span class="p">)</span> <span class="o">-&gt;</span> ` +
				`<span class="nb">int</span><span class="p">:</span> <span class="k">return</span> ` +
				`<span class="s1">&#39;a&#39;</span>` + "\n" + `</pre></div>`,
		},
		{
			// The shape that render_block_code in app/source.py writes. Pygments strips the
			// newlines at both ends and adds one at the end.
			name: "newlines around the code",
			in:   `<pre><code data-microblogpub-lexer="python">` + "\nx = 1\n\n" + `</code></pre>`,
			want: `<div class="highlight"><pre class="chroma"><span class="n">x</span> <span class="o">=</span> ` +
				`<span class="mi">1</span>` + "\n" + `</pre></div>`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := highlight.Highlight(tt.in)
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("Highlight(%q): -want +got:\n%s", tt.in, diff)
			}
		})
	}
}

func TestHighlightTwoCodesWithLexerInOnePre(t *testing.T) {
	// TODO(post-parity): expect highlighted HTML (migration/post-parity/highlight.md, "Two
	// code elements in a pre").
	in := `<pre><code data-microblogpub-lexer="text">a</code><code data-microblogpub-lexer="text">b</code></pre>`
	if got, err := highlight.Highlight(in); err == nil {
		t.Errorf("Highlight(%q) = %q, want an error", in, got)
	}
}

// BenchmarkHighlight measures Highlight without the cache: each input is new.
func BenchmarkHighlight(b *testing.B) {
	var code strings.Builder
	for i := range 10 {
		fmt.Fprintf(&code, "def f%d(x: int) -&gt; int:\n    return x * %d  # c\n", i, i)
	}
	for _, bm := range []struct{ name, content string }{
		{"20 lines of Python", strings.Repeat(`<p>Hello <a href="x">world</a></p>`, 3) +
			`<pre><code data-microblogpub-lexer="python">` + "\n" + code.String() + `</code></pre><p>end</p>`},
		{"no code", strings.Repeat(`<p>Hello <a href="x">world</a></p>`, 5)},
	} {
		b.Run(bm.name, func(b *testing.B) {
			i := 0
			for b.Loop() {
				i++
				if _, err := highlight.Highlight(bm.content + fmt.Sprintf("<p>%d</p>", i)); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
