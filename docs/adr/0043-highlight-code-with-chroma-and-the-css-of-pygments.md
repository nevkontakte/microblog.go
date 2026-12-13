# 43. Highlight code with chroma and the CSS of Pygments

Date: 2026-12-13

## Status

Accepted

## Context

`app/utils/highlight.py` highlights the code blocks of a post when a page shows it. It
uses Pygments 2.15.1 with the style that `code_highlighting_theme` in `profile.toml` names
(`friendly_grayscale` by default):

- `HIGHLIGHT_CSS` is the CSS of the style. The layout puts it in a `<style>` element, and
  the `Content-Security-Policy` header gives its SHA-256 hash.
- `highlight()` replaces each `<pre><code data-microblogpub-lexer="ALIAS">` with the
  output of Pygments' `HtmlFormatter`: a `<div class="highlight"><pre>` with one `<span>`
  for each token. The class of a span is a short Pygments name, such as `k` or `nf`.
  `main.scss` styles `div.highlight`.
- The result goes to `bleach.clean`, which keeps only the classes in
  `ALLOWED_CSS_CLASSES`: the short Pygments names and `highlight`. The page shows the
  result. The port never stores it or sends it to another server.

The rulebook maps Pygments to chroma ([0020](0020-adopt-the-go-dependency-set.md)), and
[0026](0026-render-code-of-an-unknown-language-as-plain-text.md) decides the lexer of an
unknown alias. These facts about chroma v2.27.0 decide the rest:

- Chroma has 30 of the 48 Pygments styles. It does not have `friendly_grayscale`, the
  default.
- Chroma's CSS puts `.chroma` in front of each selector (`.chroma .k`), and its HTML puts
  the class `chroma` on the `pre`. bleach removes that class, so the CSS of chroma does
  not apply to the page.
- In classes mode, chroma gives a token the same short class as Pygments. The style has no
  effect on the HTML in that mode.
- Chroma's lexers are not the same programs as Pygments' lexers. So for some code, the
  tokens and their classes are not the same.

## Decision

- **The CSS is the CSS of Pygments.** A script (`migration/scripts/gen_highlight_data.py`)
  writes the output of `HtmlFormatter(style=name).get_style_defs()` from Pygments 2.15.1
  for each of the 48 styles to `internal/highlight/css/`. The port embeds these files. So
  `HIGHLIGHT_CSS` and its hash are the same bytes as in the original, for each style. An
  unknown style is an error at start, as in the original.
- **The HTML comes from chroma.** Chroma's HTML formatter writes the tokens in classes
  mode, inside `<div class="highlight"><pre>`, the layout of Pygments. The port parses
  this output and puts it into the tree in place of the `pre`, as the original does.
- **The lexer of an alias comes from Pygments' aliases.** The same script writes the table
  of Pygments aliases (rulebook §2, "Code blocks"). The port looks up the alias of the
  lexer there, and gives that alias to chroma.
- **The tokens can differ.** Where a chroma lexer splits the code in other tokens than the
  Pygments lexer, the page shows other colors for the same code. The text of the code is
  the same.
- **The text that goes to the lexer is the text of bs4.** The original gives the lexer the
  HTML of the code element as bs4 writes it, so the page shows `&lt;` for a `<` in the
  code. The port keeps this defect (`BUG(port)`). It writes the HTML with `html.Render`
  ([0042](0042-write-html-with-html-render.md)) and changes `&#34;` and `&#39;` back to
  `"` and `'`, as bs4 writes them in a text. An attribute value with a quote, inside a
  code element, is the one case where the text is different from bs4's.

## Consequences

- The page has the colors and the CSP hash of the original for each Pygments style, also
  for the styles that chroma does not have.
- The port has 48 generated CSS files (about 270 KB) and a generated table of aliases. A
  new version of Pygments in the original needs a new run of the script.
- The judge cannot compare highlighted HTML byte for byte. A test of highlighted code
  compares the text of the code and the classes of the tokens that both lexers find.
- Chroma's own styles are not used.
