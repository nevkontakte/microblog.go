# 43. Highlight code with the styles and lexers of chroma

Date: 2026-12-13

## Status

Accepted

## Context

`app/utils/highlight.py` highlights the code blocks of a post with Pygments 2.15.1. It
uses the style that `code_highlighting_theme` in `profile.toml` names. The default style
is `friendly_grayscale`.

- `HIGHLIGHT_CSS` is the CSS of the style. It has one rule for each short token class,
  such as `.k`. The layout puts the CSS in a `<style>` element, and the
  `Content-Security-Policy` header gives its SHA-256 hash.
- `highlight()` replaces each `<pre><code data-microblogpub-lexer="ALIAS">` with the HTML
  of Pygments: a `<div class="highlight"><pre>` with one `<span>` for each token.
- `bleach.clean` then keeps only the classes in `ALLOWED_CSS_CLASSES`.

[0020](0020-adopt-the-go-dependency-set.md) maps Pygments to chroma. Chroma v3.1.1 differs
from Pygments in these ways:

- **Styles.** A probe compared the colors of 30 common token types in each style. Of the
  48 Pygments styles:
  - 29 have a chroma style with the same name and the same or close colors.
  - 5 have a chroma style with the same name but visibly different colors: rrt, dracula,
    solarized-light, solarized-dark and gruvbox-light.
  - 3 have another name in chroma: `default` is `pygments`, `one-dark` is `onedark` and
    `gruvbox-dark` is `gruvbox`. Only `gruvbox` is visibly different.
  - 11 are missing. The default, `friendly_grayscale`, is one of them.
- **CSS.** Chroma puts `.chroma` in front of each class, for example `.chroma .k`. Its
  HTML puts the class `chroma` on the `pre`. The token classes are the same short names as
  in Pygments. The CSS goes only to the browser, so it must give the same look, not the
  same bytes.
- **Lexers.** Chroma's lexers are different programs. For some code, they find other
  tokens than Pygments.

The owner asked for this comparison in the review of this ADR
([#59](https://github.com/nevkontakte/microblog.go/pull/59)). The lexer aliases are a
separate decision ([0045](0045-name-the-lexer-of-a-code-block-with-chroma-aliases.md)).

## Decision

- **The port uses chroma v3** (`github.com/alecthomas/chroma/v3`). This changes the module
  path in 0020 from `chroma/v2` to `chroma/v3`. The other decisions of 0020 stay.
- **The style is a chroma style.** `Init` uses the chroma style with the name of the
  theme. A table in `internal/highlight/styles.go` maps the 3 renamed styles to their
  chroma names. It maps 10 of the missing styles to the chroma style with the closest
  colors, and logs a warning. A chroma-only name also works. An unknown name is an error
  at start, as in the original.
- **The port defines `friendly_grayscale`,** because it is the default and no chroma style
  is close. Its entries come from Pygments 2.15.1, which has a BSD license.
- **The CSS is chroma's.** The hash in `Content-Security-Policy` is the hash of this CSS.
- **The code box has the colors of the theme.** For `friendly_grayscale`, these are the
  colors of the original. For other themes, the original shows the token colors on the
  gray background of `main.scss`. The port shows them on the background of the theme.
- **The sanitizer keeps the class `chroma`.** The port replaces bleach with bluemonday
  (0020), and its list of classes also has `chroma`. Without it, the CSS does not apply to
  remote posts.
- **The HTML comes from chroma,** in the layout of Pygments: a `<div class="highlight">`
  with a `<pre>`. The port puts it into the tree in place of the `pre`, as the original
  does.
- **The lexer gets the same text as in the original.** The original gives the lexer the
  HTML of the code element, so the page shows `&lt;` for a `<` in the code. The port keeps
  this defect and marks it `BUG(port)`. The port writes this HTML with `html.Render`
  ([0042](0042-write-html-with-html-render.md)). It then undoes the escapes that bs4 does
  not make in text: `&#34;`, `&#39;` and `&#13;`. After parity, the lexer gets the text of
  the code ([post-parity note](../../migration/post-parity/highlight.md)).

These are tolerated differences, so they need the owner's explicit approval
(`migration/RULEBOOK.md` §0). The owner approved them in the review of this ADR
([#59](https://github.com/nevkontakte/microblog.go/pull/59)).

## Consequences

- The port has no Pygments data except `friendly_grayscale`.
- The bluemonday policy has one class more than `ALLOWED_CSS_CLASSES`: `chroma`.
- The CSS and its hash differ from the original. The colors are the same or close for
  `friendly_grayscale`, for 29 styles with the same name, and for `default` and
  `one-dark`. They differ visibly for the 5 other styles with the same name, for
  `gruvbox-dark` and for the 10 substituted styles.
- Where a chroma lexer finds other tokens, the page shows other colors. The text of the
  code is the same.
- The judge cannot compare highlighted HTML or the CSS byte for byte. A test compares the
  text of the code and the classes of the tokens that both lexers find.
