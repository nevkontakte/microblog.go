# Changes to `internal/highlight`

Status: open, for after parity. Asked by the owner in the review of batch 3
([#59](https://github.com/nevkontakte/microblog.go/pull/59)).

## The text of the code

`highlight()` in `app/utils/highlight.py` gives the lexer the HTML of the code element as
bs4 writes it, not its text. So a `<` in the code goes to the lexer as `&lt;`, and the
page shows `&lt;`. The port keeps this defect (`BUG(port)` in
`internal/highlight/highlight.go`,
[ADR 0043](../../docs/adr/0043-highlight-code-with-the-styles-and-lexers-of-chroma.md)).

After parity, give the lexer the text of the code element, and delete the code that
changes `&#34;` and `&#39;` back to quotes.

## Package variables

`CSS`, `CSSHash` and the cache are package variables, as the module variables and the
`@lru_cache` of the original. After parity, make `Init` give a value that holds them, and
give that value to the code that shows a page. See also
[config-as-dependency.md](config-as-dependency.md).

## Two code elements in a pre

A `pre` with two `code` elements that have a lexer makes `Highlight` fail, because the
original raises `ValueError` for it (`BUG(port)`). After parity, highlight each code
element and keep the page.

## The language class

The HTML standard suggests the class `language-NAME` on a `code` element for the language
of the code. GoToSocial writes it and keeps it. Mastodon and Akkoma remove all the
attributes of `code`. microblog.pub writes and reads only `data-microblogpub-lexer`.

After parity:

1. Also write `class="language-ALIAS"` on the `code` element of a fenced block. Keep
   `data-microblogpub-lexer`, so that microblog.pub readers still work.
2. When a code element has no `data-microblogpub-lexer`, read the language from
   `class="language-…"`. Then posts from GoToSocial get highlighting too.
