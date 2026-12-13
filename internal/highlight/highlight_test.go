// Translated from app/utils/highlight.py.

package highlight_test

import (
	"crypto/sha256"
	"encoding/base64"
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
		{"hylang", "hylang", true}, // Pygments has "hylang" for Hy, and "hy" for Hybris
		{"vlang", "vlang", true},   // Pygments reads "v" as Verilog
		{"v", "verilog", true},     // Verilog, as in Pygments, not chroma's V
		{"hy", "", false},          // Hybris in Pygments, which chroma does not have
		{"ecl", "", false},         // Pygments only; lexers.Get matches a file name
		{"", "", false},
		{"no-such-language", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.language, func(t *testing.T) {
			got, ok := highlight.LexerAlias(tt.language)
			if got != tt.want || ok != tt.wantOK {
				t.Errorf("want: LexerAlias(%q) returns %q, %v; got: %q, %v", tt.language, tt.want, tt.wantOK, got, ok)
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
			t.Fatalf("want: highlight.Init() returns no error; got: %s", err)
		}
		if !strings.Contains(highlight.CSS, ".chroma .k { ") {
			t.Errorf("want: highlight.CSS has a rule for keywords (.chroma .k); got: %q", highlight.CSS)
		}
		sum := sha256.Sum256([]byte(highlight.CSS))
		if want := base64.StdEncoding.EncodeToString(sum[:]); highlight.CSSHash != want {
			t.Errorf("want: highlight.CSSHash is %q; got: %q", want, highlight.CSSHash)
		}
	})

	themes := []string{
		"default",          // a Pygments name of a chroma style
		"zenburn",          // a Pygments style with a substitute
		"catppuccin-mocha", // a chroma-only style
	}
	for _, theme := range themes {
		t.Run(theme, func(t *testing.T) {
			config.CodeHighlightingTheme = theme
			if err := highlight.Init(); err != nil {
				t.Errorf("want: highlight.Init() returns no error for the theme %q; got: %s", theme, err)
			}
		})
	}

	t.Run("unknown theme", func(t *testing.T) {
		config.CodeHighlightingTheme = "no-such-theme"
		if err := highlight.Init(); err == nil {
			t.Error(`want: highlight.Init() returns an error for the theme "no-such-theme"; got: no error`)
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
			name: "a byte order mark and newlines at the start",
			in:   `<pre><code data-microblogpub-lexer="text">` + "\ufeff\nhello" + `</code></pre>`,
			want: `<div class="highlight"><pre class="chroma">hello` + "\n" + `</pre></div>`,
		},
		{
			name: "carriage returns in code with a lexer become newlines",
			in:   `<pre><code data-microblogpub-lexer="text">a&#13;b&#13;` + "\n" + `c</code></pre>`,
			want: `<div class="highlight"><pre class="chroma">a` + "\nb\nc\n" + `</pre></div>`,
		},
		{
			name: "a carriage return outside code stays raw",
			in:   `<p>a&#13;b</p>`,
			want: "<p>a\rb</p>",
		},
		{
			name: "unknown lexer: plain text",
			in:   `<pre><code data-microblogpub-lexer="no-such-language">x</code></pre>`,
			want: `<div class="highlight"><pre class="chroma">x` + "\n" + `</pre></div>`,
		},
		{
			// "ecl" is the Pygments alias of ECL (Enterprise Control Language). Chroma has no
			// ECL lexer, but its Prolog lexer has the file pattern *.ecl (for ECLiPSe Prolog).
			// So lexers.Get("ecl") gives the Prolog lexer.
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
				t.Fatalf("want: highlight.Highlight(%q) returns no error; got: %s", tt.in, err)
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("highlight.Highlight(%q) returned diff (-want,+got):\n%s", tt.in, diff)
			}
		})
	}
}

func TestHighlightTwoCodesWithLexerInOnePre(t *testing.T) {
	// TODO(post-parity): expect highlighted HTML (migration/post-parity/highlight.md, "Two
	// code elements in a pre").
	in := `<pre><code data-microblogpub-lexer="text">a</code><code data-microblogpub-lexer="text">b</code></pre>`
	if got, err := highlight.Highlight(in); err == nil {
		t.Errorf("want: highlight.Highlight(%q) returns an error; got: %q and no error", in, got)
	}
}
