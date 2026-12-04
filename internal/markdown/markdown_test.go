package markdown_test

import (
	"testing"

	"github.com/nevkontakte/microblog.go/internal/markdown"
)

// TestMarkdown compares Markdown with mistletoe 0.9.0. Each expected value is the result of
// the probe in the comment above the case, run in the Python 3.11 environment of the
// original with: from mistletoe import markdown
func TestMarkdown(t *testing.T) {
	tests := []struct{ in, want string }{
		// markdown('hello')
		{"hello", "<p>hello</p>\n"},
		// markdown('line one\nline two')
		{"line one\nline two", "<p>line one\nline two</p>\n"},
		// markdown('line one  \nline two')
		{"line one  \nline two", "<p>line one<br />\nline two</p>\n"},
		// markdown('line one\\\nline two')
		{"line one\\\nline two", "<p>line one<br />\nline two</p>\n"},
		// markdown('*em* _em_ **strong** __strong__ ***both***')
		{"*em* _em_ **strong** __strong__ ***both***", "<p><em>em</em> <em>em</em> <strong>strong</strong> <strong>strong</strong> <em><strong>both</strong></em></p>\n"},
		// markdown('a_b_c snake_case_word')
		{"a_b_c snake_case_word", "<p>a_b_c snake_case_word</p>\n"},
		// markdown('~~strike~~')
		{"~~strike~~", "<p><del>strike</del></p>\n"},
		// markdown('~x~')
		{"~x~", "<p>~x~</p>\n"},
		// markdown('~~a\nb~~')
		{"~~a\nb~~", "<p><del>a\nb</del></p>\n"},
		// markdown('`code` and ``co`de`` and ` a `')
		{"`code` and ``co`de`` and ` a `", "<p><code>code</code> and <code>co`de</code> and <code>a</code></p>\n"},
		// markdown('`<b>&`')
		{"`<b>&`", "<p><code>&lt;b&gt;&amp;</code></p>\n"},
		// markdown('`` a  b ``')
		{"`` a  b ``", "<p><code>a b</code></p>\n"},
		// markdown('`a\nb`')
		{"`a\nb`", "<p><code>a b</code></p>\n"},
		// markdown('`  `')
		{"`  `", "<p><code></code></p>\n"},
		// markdown('[link](http://a.b/c "title")')
		{"[link](http://a.b/c \"title\")", "<p><a href=\"http://a.b/c\" title=\"title\">link</a></p>\n"},
		// markdown('[link](http://a.b/c \'ti"tle\')')
		{"[link](http://a.b/c 'ti\"tle')", "<p><a href=\"http://a.b/c\" title=\"ti&quot;tle\">link</a></p>\n"},
		// markdown('[link](http://a.b/c?x=1&y=2)')
		{"[link](http://a.b/c?x=1&y=2)", "<p><a href=\"http://a.b/c?x=1&amp;y=2\">link</a></p>\n"},
		// markdown('[link](http://a.b/é "t<>&")')
		{"[link](http://a.b/é \"t<>&\")", "<p><a href=\"http://a.b/%C3%A9\" title=\"t&lt;&gt;&amp;\">link</a></p>\n"},
		// markdown('[ref][1]\n\n[1]: http://x.y "T"')
		{"[ref][1]\n\n[1]: http://x.y \"T\"", "<p><a href=\"http://x.y\" title=\"T\">ref</a></p>\n"},
		// markdown("[a](http://x.y/'q')")
		{"[a](http://x.y/'q')", "<p><a href=\"http://x.y/%27q%27\">a</a></p>\n"},
		// markdown('[a](http://x.y/a#b?c=d;e@f+g,h*i!j$k~l)')
		{"[a](http://x.y/a#b?c=d;e@f+g,h*i!j$k~l)", "<p><a href=\"http://x.y/a#b?c=d;e@f+g,h*i%21j%24k~l\">a</a></p>\n"},
		// markdown('[a](http://x.y "")')
		{"[a](http://x.y \"\")", "<p><a href=\"http://x.y\">a</a></p>\n"},
		// markdown('[a](/u "a&amp;b")')
		{"[a](/u \"a&amp;b\")", "<p><a href=\"/u\" title=\"a&amp;b\">a</a></p>\n"},
		// markdown('[a](&copy;)')
		{"[a](&copy;)", "<p><a href=\"%C2%A9\">a</a></p>\n"},
		// markdown('[a](b "c\\"d")')
		{"[a](b \"c\\\"d\")", "<p><a href=\"b\" title=\"c&quot;d\">a</a></p>\n"},
		// markdown('[a](javascript:alert(1))')
		{"[a](javascript:alert(1))", "<p><a href=\"javascript:alert(1)\">a</a></p>\n"},
		// markdown('<http://a.b/c?d=e&f=g>')
		{"<http://a.b/c?d=e&f=g>", "<p><a href=\"http://a.b/c?d=e&amp;f=g\">http://a.b/c?d=e&amp;f=g</a></p>\n"},
		// markdown('<a@b.c>')
		{"<a@b.c>", "<p><a href=\"mailto:a@b.c\">a@b.c</a></p>\n"},
		// markdown('<mailto:a@b.c>')
		{"<mailto:a@b.c>", "<p><a href=\"mailto:a@b.c\">mailto:a@b.c</a></p>\n"},
		// markdown('<foo:a@b>')
		{"<foo:a@b>", "<p><a href=\"mailto:foo:a@b\">foo:a@b</a></p>\n"},
		// markdown('<a b@c.d>')
		{"<a b@c.d>", "<p>&lt;a b@c.d&gt;</p>\n"},
		// markdown('![alt](http://a.b/i.png)')
		{"![alt](http://a.b/i.png)", "<p><img src=\"http://a.b/i.png\" alt=\"alt\" /></p>\n"},
		// markdown('![alt *em* `c`](http://a.b/i.png "ti&tle")')
		{"![alt *em* `c`](http://a.b/i.png \"ti&tle\")", "<p><img src=\"http://a.b/i.png\" alt=\"alt em c\" title=\"ti&amp;tle\" /></p>\n"},
		// markdown('![a&b](http://a.b/i.png?x=1&y=2)')
		{"![a&b](http://a.b/i.png?x=1&y=2)", "<p><img src=\"http://a.b/i.png?x=1&y=2\" alt=\"a&amp;b\" /></p>\n"},
		// markdown('![a <b>x</b>](http://i)')
		{"![a <b>x</b>](http://i)", "<p><img src=\"http://i\" alt=\"a &lt;b&gt;x&lt;/b&gt;\" /></p>\n"},
		// markdown('![a *b* [c](d)](http://i)')
		{"![a *b* [c](d)](http://i)", "<p><img src=\"http://i\" alt=\"a b c\" /></p>\n"},
		// markdown('[![img](http://i)](http://l)')
		{"[![img](http://i)](http://l)", "<p><a href=\"http://l\"><img src=\"http://i\" alt=\"img\" /></a></p>\n"},
		// markdown('# H1\n## H2\n### H3\n#### H4\n##### H5\n###### H6')
		{"# H1\n## H2\n### H3\n#### H4\n##### H5\n###### H6", "<h1>H1</h1>\n<h2>H2</h2>\n<h3>H3</h3>\n<h4>H4</h4>\n<h5>H5</h5>\n<h6>H6</h6>\n"},
		// markdown('####### seven')
		{"####### seven", "<p>####### seven</p>\n"},
		// markdown('Setext\n===\n\nSetext2\n---')
		{"Setext\n===\n\nSetext2\n---", "<h1>Setext</h1>\n<h2>Setext2</h2>\n"},
		// markdown('- a\n- b\n- c')
		{"- a\n- b\n- c", "<ul>\n<li>a</li>\n<li>b</li>\n<li>c</li>\n</ul>\n"},
		// markdown('1. a\n2. b\n3. c')
		{"1. a\n2. b\n3. c", "<ol>\n<li>a</li>\n<li>b</li>\n<li>c</li>\n</ol>\n"},
		// markdown('3. a\n4. b')
		{"3. a\n4. b", "<ol start=\"3\">\n<li>a</li>\n<li>b</li>\n</ol>\n"},
		// markdown('- a\n\n- b')
		{"- a\n\n- b", "<ul>\n<li>\n<p>a</p>\n</li>\n<li>\n<p>b</p>\n</li>\n</ul>\n"},
		// markdown('- a\n\n  para\n- b')
		{"- a\n\n  para\n- b", "<ul>\n<li>\n<p>a</p>\n<p>para</p>\n</li>\n<li>\n<p>b</p>\n</li>\n</ul>\n"},
		// markdown('- a\n  - b\n  - c\n- d')
		{"- a\n  - b\n  - c\n- d", "<ul>\n<li>a\n<ul>\n<li>b</li>\n<li>c</li>\n</ul>\n</li>\n<li>d</li>\n</ul>\n"},
		// markdown('- a\n```\ncode\n```')
		{"- a\n```\ncode\n```", "<ul>\n<li>a</li>\n</ul>\n<pre><code>code\n</code></pre>\n"},
		// markdown('> quote')
		{"> quote", "<blockquote>\n<p>quote</p>\n</blockquote>\n"},
		// markdown('> a\n> b')
		{"> a\n> b", "<blockquote>\n<p>a\nb</p>\n</blockquote>\n"},
		// markdown('> a\n\n> b')
		{"> a\n\n> b", "<blockquote>\n<p>a</p>\n</blockquote>\n<blockquote>\n<p>b</p>\n</blockquote>\n"},
		// markdown('> # h\n> - l\n> \n> para')
		{"> # h\n> - l\n> \n> para", "<blockquote>\n<h1>h</h1>\n<ul>\n<li>l</li>\n</ul>\n<p>para</p>\n</blockquote>\n"},
		// markdown('> > nested')
		{"> > nested", "<blockquote>\n<blockquote>\n<p>nested</p>\n</blockquote>\n</blockquote>\n"},
		// markdown('```python\nprint(1)\n```')
		{"```python\nprint(1)\n```", "<pre><code class=\"language-python\">print(1)\n</code></pre>\n"},
		// markdown('```python extra\nx\n```')
		{"```python extra\nx\n```", "<pre><code class=\"language-python\">x\n</code></pre>\n"},
		// markdown('```<b>\nx\n```')
		{"```<b>\nx\n```", "<pre><code class=\"language-&lt;b&gt;\">x\n</code></pre>\n"},
		// markdown('```\nunclosed')
		{"```\nunclosed", "<pre><code>unclosed\n</code></pre>\n"},
		// markdown('```\n\n```')
		{"```\n\n```", "<pre><code>\n</code></pre>\n"},
		// markdown('    indented code\n    more')
		{"    indented code\n    more", "<pre><code>indented code\nmore\n</code></pre>\n"},
		// markdown('    <b>&</b>')
		{"    <b>&</b>", "<pre><code>&lt;b&gt;&amp;&lt;/b&gt;\n</code></pre>\n"},
		// markdown('para\n    not code')
		{"para\n    not code", "<p>para\nnot code</p>\n"},
		// markdown('***')
		{"***", "<hr />\n"},
		// markdown('a\n***\nb')
		{"a\n***\nb", "<p>a</p>\n<hr />\n<p>b</p>\n"},
		// markdown('<div>block</div>')
		{"<div>block</div>", "<div>block</div>\n"},
		// markdown('<div>\nblock\n</div>\n\npara')
		{"<div>\nblock\n</div>\n\npara", "<div>\nblock\n</div>\n<p>para</p>\n"},
		// markdown('<!-- c\nd -->')
		{"<!-- c\nd -->", "<!-- c\nd -->\n"},
		// markdown('<pre>\n x\n</pre>')
		{"<pre>\n x\n</pre>", "<pre>\n x\n</pre>\n"},
		// markdown('<span>inline</span> text')
		{"<span>inline</span> text", "<p><span>inline</span> text</p>\n"},
		// markdown('text <b>bold</b> <i>it</i> <br/> <img src="x" alt=\'a\'>')
		{"text <b>bold</b> <i>it</i> <br/> <img src=\"x\" alt='a'>", "<p>text <b>bold</b> <i>it</i> <br/> <img src=\"x\" alt='a'></p>\n"},
		// markdown('a < b > c & d')
		{"a < b > c & d", "<p>a &lt; b &gt; c &amp; d</p>\n"},
		// markdown('a &amp; b &lt; c &copy; &#35; &#x41; &nbsp; &unknown; &amp')
		{"a &amp; b &lt; c &copy; &#35; &#x41; &nbsp; &unknown; &amp", "<p>a &amp; b &lt; c © # A \u00a0 &amp;unknown; &amp;amp</p>\n"},
		// markdown('&copy &copy; &amp;lt; &#x1F600; &#65; &AMP; &ampfoo;')
		{"&copy &copy; &amp;lt; &#x1F600; &#65; &AMP; &ampfoo;", "<p>&amp;copy © &amp;lt; 😀 A &amp; &amp;foo;</p>\n"},
		// markdown('"quotes" and \'single\'')
		{"\"quotes\" and 'single'", "<p>&quot;quotes&quot; and &#x27;single&#x27;</p>\n"},
		// markdown('\\*not em\\* \\_ \\` \\[ \\] \\\\ \\< \\& \\" \\\' \\a')
		{"\\*not em\\* \\_ \\` \\[ \\] \\\\ \\< \\& \\\" \\' \\a", "<p>*not em* _ ` [ ] \\ &lt; &amp; &quot; &#x27; \\a</p>\n"},
		// markdown('| a | b |\n|---|---|\n| 1 | 2 |')
		{"| a | b |\n|---|---|\n| 1 | 2 |", "<table>\n<thead>\n<tr>\n<th align=\"left\">a</th>\n<th align=\"left\">b</th>\n</tr>\n</thead>\n<tbody>\n<tr>\n<td align=\"left\">1</td>\n<td align=\"left\">2</td>\n</tr>\n</tbody>\n</table>\n"},
		// markdown('| a | *b* |\n|---|---|\n| `c` | [d](e) |')
		{"| a | *b* |\n|---|---|\n| `c` | [d](e) |", "<table>\n<thead>\n<tr>\n<th align=\"left\">a</th>\n<th align=\"left\"><em>b</em></th>\n</tr>\n</thead>\n<tbody>\n<tr>\n<td align=\"left\"><code>c</code></td>\n<td align=\"left\"><a href=\"e\">d</a></td>\n</tr>\n</tbody>\n</table>\n"},
		// markdown('| a |\n|---|\n\npara')
		{"| a |\n|---|\n\npara", "<table>\n<thead>\n<tr>\n<th align=\"left\">a</th>\n</tr>\n</thead>\n<tbody>\n</tbody>\n</table>\n<p>para</p>\n"},
		// markdown('|a|b|\n|:---|---:|\n|1|2|')
		{"|a|b|\n|:---|---:|\n|1|2|", "<table>\n<thead>\n<tr>\n<th align=\"left\">a</th>\n<th align=\"right\">b</th>\n</tr>\n</thead>\n<tbody>\n<tr>\n<td align=\"left\">1</td>\n<td align=\"right\">2</td>\n</tr>\n</tbody>\n</table>\n"},
		// markdown('|a|b|\n|---|:---:|\n|1|2|\n|3|')
		{"|a|b|\n|---|:---:|\n|1|2|\n|3|", "<table>\n<thead>\n<tr>\n<th align=\"left\">a</th>\n<th align=\"center\">b</th>\n</tr>\n</thead>\n<tbody>\n<tr>\n<td align=\"left\">1</td>\n<td align=\"center\">2</td>\n</tr>\n<tr>\n<td align=\"left\">3</td>\n<td align=\"center\"></td>\n</tr>\n</tbody>\n</table>\n"},
		// markdown('a\x1cb')
		{"a\x1cb", "<p>a\x1c\nb</p>\n"},
		// markdown('a\x85b')
		{"a\u0085b", "<p>a\u0085\nb</p>\n"},
		// markdown('a  ')
		{"a  ", "<p>a</p>\n"},
		// markdown('[a](\\&amp;)')
		{"[a](\\&amp;)", "<p><a href=\"&amp;\">a</a></p>\n"},
		// markdown('[a](/u\\&amp;x)')
		{"[a](/u\\&amp;x)", "<p><a href=\"/u&amp;x\">a</a></p>\n"},
		// markdown('[a](/u "t\\&amp;x")')
		{"[a](/u \"t\\&amp;x\")", "<p><a href=\"/u\" title=\"t&amp;x\">a</a></p>\n"},
		// markdown('```a\\&amp;b\nx\n```')
		{"```a\\&amp;b\nx\n```", "<pre><code class=\"language-a&amp;b\">x\n</code></pre>\n"},
		// markdown('![x\\&amp;y](/i\\&amp;z)')
		{"![x\\&amp;y](/i\\&amp;z)", "<p><img src=\"/i&z\" alt=\"x&amp;amp;y\" /></p>\n"},
		// markdown('a\x0bb')
		{"a\u000bb", "<p>a\u000b\nb</p>\n"},
		// markdown('a\u2028b\n')
		{"a\u2028b\n", "<p>a\u2028\nb</p>\n"},
		// markdown('é ü 😀 日本語')
		{"é ü 😀 日本語", "<p>é ü 😀 日本語</p>\n"},
		// markdown('@user@example.com hello #tag http://x.y/z')
		{"@user@example.com hello #tag http://x.y/z", "<p>@user@example.com hello #tag http://x.y/z</p>\n"},
		// markdown('para\n- list')
		{"para\n- list", "<p>para</p>\n<ul>\n<li>list</li>\n</ul>\n"},
		// markdown('para\n2. notlist')
		{"para\n2. notlist", "<p>para\n2. notlist</p>\n"},
		// markdown('2. a\n3. b')
		{"2. a\n3. b", "<ol start=\"2\">\n<li>a</li>\n<li>b</li>\n</ol>\n"},
		// markdown('- a\n\n\n\n- b')
		{"- a\n\n\n\n- b", "<ul>\n<li>\n<p>a</p>\n</li>\n<li>\n<p>b</p>\n</li>\n</ul>\n"},
		// markdown('1. a\n\n2. b')
		{"1. a\n\n2. b", "<ol>\n<li>\n<p>a</p>\n</li>\n<li>\n<p>b</p>\n</li>\n</ol>\n"},
		// markdown('> a\n>\n> b')
		{"> a\n>\n> b", "<blockquote>\n<p>a</p>\n<p>b</p>\n</blockquote>\n"},
		// markdown('- > q\n  > r')
		{"- > q\n  > r", "<ul>\n<li>\n<blockquote>\n<p>q\nr</p>\n</blockquote>\n</li>\n</ul>\n"},
		// markdown('- a\n\n    b')
		{"- a\n\n    b", "<ul>\n<li>\n<p>a</p>\n<p>b</p>\n</li>\n</ul>\n"},
		// markdown('`` x ` y ``')
		{"`` x ` y ``", "<p><code>x ` y</code></p>\n"},
		// markdown('\nx')
		{"\nx", "<p>x</p>\n"},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			if got := markdown.Markdown(tt.in); got != tt.want {
				t.Errorf("Markdown(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}
