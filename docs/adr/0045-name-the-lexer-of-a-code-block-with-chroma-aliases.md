# 45. Name the lexer of a code block with chroma's aliases

Date: 2026-12-19

## Status

Accepted

## Context

`app/source.py` renders a fenced code block of the owner's post as
`<pre><code data-microblogpub-lexer="ALIAS">`. `ALIAS` is the first alias of the Pygments
lexer for the language of the fence. This HTML is the `content` of the Note, so the
attribute is stored and federated.

Each reader gives the attribute to `get_lexer_by_name`. The readers are the local instance
and each remote microblog.pub instance that receives the Note. Without the attribute, a
reader does not highlight the block. Other servers remove the attribute.

The port highlights code with chroma
([0043](0043-highlight-code-with-the-styles-and-lexers-of-chroma.md)).
[0026](0026-render-code-of-an-unknown-language-as-plain-text.md) decides the lexer of an
unknown alias. A probe compared each of the 851 Pygments aliases with the first alias of
the chroma lexer for it:

- 307 are the same.
- 43 get another Pygments alias of the same lexer, for example `js` for `javascript`.
- 5 get an alias that Pygments does not have: `bash-session` (for `console` and
  `shell-session`), `lean4`, `java-properties` and `sol`.
- 4 get a Pygments alias of another lexer. `rhtml`, `html+erb` and `html+ruby` give `erb`.
  Chroma's lexer is HTML with ERB, but Pygments' `erb` is ERB without HTML. The fourth is
  `hy`, below.
- 492 have no chroma lexer. Most are rare, but some are common: `pycon`, `pytb`, `psql`,
  `less`, `haml`, `pug`, `cuda`.

Chroma looks at the names of its lexers before their aliases. Thus the fence `v` gives
chroma's V, but Pygments gives Verilog. The fence `hy` gives chroma's Hy, but Pygments
gives Hybris, which chroma does not have.

## Decision

`highlight.LexerAlias` gives the first alias of the chroma lexer that has the language of
the fence as an alias or as its name. A map changes 6 of these aliases:

- 5 get a Pygments alias of the same lexer: `bash-session` becomes `console`, `erb`
  becomes `rhtml`, `java-properties` becomes `properties`, `lean4` becomes `lean` and
  `sol` becomes `solidity`.
- V gets its other alias `vlang`, which Pygments does not have.

Before the lookup, a second map gives the fence `v` the Verilog lexer, and the fence `hy`
no lexer. Thus these fences give the lexer of the original, or plain text
([0026](0026-render-code-of-an-unknown-language-as-plain-text.md)).

The reader finds the lexer the same way. Thus it reads each alias that the port writes,
and each Pygments alias that chroma also has.

This is a tolerated difference, so it needs the owner's explicit approval
(`migration/RULEBOOK.md` §0). The owner approved it in the review of
[#59](https://github.com/nevkontakte/microblog.go/pull/59).

## Consequences

- With the maps, the port writes the alias of the original for 315 Pygments aliases. For
  42 more, it writes another alias of the same Pygments lexer, so a remote microblog.pub
  instance uses the same lexer.
- For the fence `erb`, the port writes `rhtml`, the Pygments lexer for HTML with ERB.
  Chroma has only this lexer, and Pygments' `erb` is ERB without HTML.
- 493 Pygments aliases give no chroma lexer. These are all the aliases of 337 Pygments
  lexers, and some aliases of 7 more, for example `c#` and `f#`. For these, the port
  writes no attribute. No reader highlights these blocks. The readers highlight them when
  the original writes the post.
