# 43. Highlight code with the styles and lexers of chroma

Date: 2026-12-13

## Status

Accepted

## Context

`app/utils/highlight.py` highlights the code blocks of a post when a page shows it. It
uses Pygments 2.15.1 with the style that `code_highlighting_theme` in `profile.toml` names
(`friendly_grayscale` by default):

- `HIGHLIGHT_CSS` is the CSS of the style, from `get_style_defs()` without a selector: one
  rule for each short token class, such as `.k`, and no rule for the background.
  `main.scss` styles `div.highlight`. The layout puts the CSS in a `<style>` element, and
  the `Content-Security-Policy` header gives its SHA-256 hash.
- `highlight()` replaces each `<pre><code data-microblogpub-lexer="ALIAS">` with the
  output of Pygments' `HtmlFormatter`: a `<div class="highlight"><pre>` with one `<span>`
  for each token. The class of a span is a short Pygments name, such as `k` or `nf`.
- The result goes to `bleach.clean`, which keeps a class only when its value is in
  `ALLOWED_CSS_CLASSES`: the short Pygments names and `highlight`.

`app/source.py` writes `ALIAS` when it renders a fenced code block of the owner's post. It
is the first alias of the Pygments lexer of the fence's language. The HTML is the
`content` of the Note, so the attribute is stored and federated. Each reader passes it to
`get_lexer_by_name`: the local instance when it shows the post, and every remote
microblog.pub instance that receives the Note. Without the attribute, a reader does not
highlight the block. Other servers remove the attribute.

The rulebook maps Pygments to chroma ([0020](0020-adopt-the-go-dependency-set.md)), and
[0026](0026-render-code-of-an-unknown-language-as-plain-text.md) decides the lexer of an
unknown alias. These facts about chroma v3.1.1 decide the rest. The owner asked for a
comparison of the colors and of the aliases in the review of this ADR
([#59](https://github.com/nevkontakte/microblog.go/pull/59)).

- **Styles.** Pygments has 48 styles, chroma has 80. A probe compared the colors of 30
  common token types with the CIE76 distance (ΔE). ΔE below about 5 is hard to see.
  - 34 Pygments styles have a chroma style with the same name. 25 of them have the same
    colors. 4 differ a little (mean ΔE 2 to 7): xcode, github-dark, native and
    rainbow_dash. 5 are visibly different (mean ΔE 18 to 34): rrt, dracula,
    solarized-light, solarized-dark and gruvbox-light. Chroma follows the upstream
    palettes: for example, dracula's strings are purple in Pygments (`#bd93f9`) and yellow
    in chroma (`#f1fa8c`).
  - The probe matches a style by the `name` in its chroma XML file. Chroma also has
    `darcula`, a different style from JetBrains, and other names that are near a Pygments
    name: `nordic`, `zenblue`, `monokailight`, `solarized-dark256`. The probe compares
    them with all Pygments styles, but never as a same-name pair.
  - 3 have another name in chroma: `default` is `pygments` and `one-dark` is `onedark`,
    with close colors (mean ΔE 2 and 4). `gruvbox-dark` is `gruvbox`, which is visibly
    different (mean ΔE 31).
  - 11 are missing. Only `nord-darker` has a close match: `nord` has its token colors and
    a lighter background. For the other 10, the best match has a mean ΔE of 17 to 64. The
    default, `friendly_grayscale`, is one of them.
- **CSS.** Chroma's CSS puts `.chroma` in front of each class, for example
  `.chroma .k { … }`, and its HTML puts the class `chroma` on the `pre`. In classes mode,
  chroma gives a token the same short class as Pygments. The CSS goes only to the browser,
  not to other servers, so it must give the same look, not the same bytes.
- **Aliases.** For each of the 851 Pygments aliases, the first alias of the chroma lexer:
  - is the same as Pygments' for 307.
  - is another Pygments alias of the same lexer for 43, for example `js` (Pygments:
    `javascript`), `ts`, `rb`, `md`.
  - is not a Pygments alias for 9. These 9 give 6 chroma aliases: `bash-session`, `erb`,
    `hylang`, `lean4`, `java-properties`, `sol`.
  - does not exist for 492. These are all the aliases of 334 Pygments lexers that chroma
    does not have. Most are niche, but some are common: `pycon`, `pytb`, `psql`, `less`,
    `haml`, `pug`, `cuda`.
- Chroma's lexers are not the same programs as Pygments' lexers. So for some code, the
  tokens and their classes are not the same.

## Decision

- **The port uses chroma v3** (`github.com/alecthomas/chroma/v3`). This ADR changes the
  module path of chroma in [0020](0020-adopt-the-go-dependency-set.md) from `chroma/v2` to
  `chroma/v3`. The other decisions of 0020 stand.
- **The style is a chroma style.** `Init` takes the chroma style with the name of the
  theme. It maps the 3 renamed Pygments styles to their chroma names, and the 10 missing
  styles other than `friendly_grayscale` to the closest chroma style
  (`internal/highlight/styles.go`), with a warning in the log. A chroma-only name works
  too. An unknown name is an error at start, as in the original.
- **`friendly_grayscale` is defined in the port,** because it is the default and no chroma
  style is close. Its entries are those of Pygments 2.15.1, which has a BSD license.
- **The CSS is chroma's.** `Init` writes the CSS with chroma's `WriteCSS`, and the
  `Content-Security-Policy` hash is the hash of this text. The formatter adds
  `line-height: 125%` to `.chroma`, as the CSS of Pygments has it for `pre`.
- **The cleaner keeps the class `chroma`.** The original passes the highlighted HTML to
  `bleach.clean`, which keeps a class only when its value is in `ALLOWED_CSS_CLASSES`. The
  port does this step with bluemonday ([0020](0020-adopt-the-go-dependency-set.md)), and
  its list also has `chroma`. Without it, chroma's CSS does not apply to remote posts.
- **The code box has the theme's colors.** `.chroma` has the background and the text color
  of the theme. For `friendly_grayscale` these are the colors of the original: the
  background `#f0f0f0` of `div.highlight` in `main.scss`, and the text color of the site.
  For the other themes, the original shows the colors of the tokens on `#f0f0f0`, and the
  port shows them on the background of the theme, inside `div.highlight`.
- **The alias is chroma's.** `highlight.LexerAlias` gives the first alias of the chroma
  lexer that has the fence's language as an alias or as its name. A map changes the 6
  chroma aliases that Pygments does not have to a Pygments alias of the same lexer. The
  reader looks up the attribute the same way, so it reads all the aliases that it writes,
  and the Pygments aliases that chroma also has.
- **The HTML comes from chroma.** Chroma's HTML formatter writes the tokens in classes
  mode, inside `<div class="highlight"><pre>`, the layout of Pygments. The port parses
  this output and puts it into the tree in place of the `pre`, as the original does.
- **The tokens can differ.** Where a chroma lexer splits the code in other tokens than the
  Pygments lexer, the page shows other colors for the same code. The text of the code is
  the same.
- **The text that goes to the lexer is the text of bs4.** The original gives the lexer the
  HTML of the code element as bs4 writes it, so the page shows `&lt;` for a `<` in the
  code. The port keeps this defect (`BUG(port)`). It writes the HTML with `html.Render`
  ([0042](0042-write-html-with-html-render.md)) and changes `&#34;` and `&#39;` back to
  `"` and `'`, as bs4 writes them in a text. An attribute value with a quote, inside a
  code element, is the one case where the text is different from bs4's. After parity, the
  lexer gets the text of the code
  ([post-parity note](../../migration/post-parity/highlight.md)).

These are tolerated differences, so they need the owner's explicit approval
(`migration/RULEBOOK.md` §0). The owner approved them in the review of this ADR
([#59](https://github.com/nevkontakte/microblog.go/pull/59)).

## Consequences

- The port has no Pygments data except `friendly_grayscale`, and no generator script.
- The bluemonday policy of the port has one class more than `ALLOWED_CSS_CLASSES`:
  `chroma`.
- The CSS and its hash are not the bytes of the original. The colors are the same or close
  for the default, for 29 styles with the same name, and for `default` and `one-dark`.
  They differ visibly for 5 styles with the same name, for `gruvbox-dark` and for the 10
  substituted styles.
- The `data-microblogpub-lexer` attribute in a Note differs from the original's for 43
  aliases. A remote microblog.pub instance picks the same lexer for them. For the
  languages of the 334 Pygments lexers that chroma does not have, the port writes no
  attribute, so no reader highlights these blocks. The original's readers highlight them.
- The judge cannot compare highlighted HTML or the CSS byte for byte. A test of
  highlighted code compares the text of the code and the classes of the tokens that both
  lexers find.
