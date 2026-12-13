# 41. Render Markdown with the default goldmark renderer

Date: 2026-12-13

## Status

Accepted

Supersedes [0021](0021-render-markdown-with-goldmark.md)

## Context

ADR 0021 chose goldmark for Markdown and asked for the same HTML as mistletoe 0.9, byte
for byte. The first port of mistletoe's `markdown()` got the same bytes with about 250
lines of custom renderers. It also added a strikethrough parser and a line-break step
before the parse.

In the review of [#49](https://github.com/nevkontakte/microblog.go/pull/49), these facts
were found:

- Of 100 mistletoe probes, goldmark's default renderer gives the same bytes for 74. The
  other 26 differ mostly in formatting only, and the rest are uncommon inputs.
- The custom renderers copied mistletoe's escaping, including a defect: mistletoe writes
  the `src` of an image without escaping it, which permits attribute injection.
- Custom escaping is a frequent cause of XSS. goldmark's renderer is widely used and
  escapes its output itself.
- The only reason for the same bytes is easier judge tests. The judge's Markdown inputs
  give the same bytes with the default renderer.

## Decision

The port renders Markdown with goldmark and its own HTML renderer, without custom
renderers or parsers. The options are:

- the table and strikethrough extensions, as mistletoe reads tables and `~~`
- XHTML output, as mistletoe writes `<br />` and `<img ... />`
- raw HTML passes through (`html.WithUnsafe`), as in mistletoe. The HTML is sanitized
  where it is displayed: the port of the `clean_html` template filter (bleach) does this
  for remote content.

The custom extensions of `CustomRenderer` in `app/source.py` (mentions, hashtags,
automatic links and code fences) stay goldmark extensions, as ADR 0021 says. They use
goldmark's escaping functions.

The port's HTML is the same document as mistletoe's for common input, but not always the
same bytes. The known differences:

- **Formatting only.** These differences give the same document: `'` is not escaped, an
  HTML block has no final newline, a table cell without alignment has no `align="left"`, a
  table without rows has no `tbody`, an empty title gives `title=""`, `&` in an image
  `src` is escaped, and `'`, `!` and `$` in a link are not percent-encoded.
- **Other meaning, in uncommon input:**
  - `~x~` is a strikethrough (mistletoe needs `~~`), and strikethrough follows goldmark's
    flanking rules
  - spaces in a code span are not collapsed
  - `<foo:a@b>` links to `foo:a@b`, not `mailto:foo:a@b`
  - HTML in the alt text of an image is removed, not escaped
  - character references are decoded once, not twice, in a title, a code fence language or
    an image `src`, and `&ampfoo;` stays text
  - `\v`, `\f`, `\x1c` to `\x1e`, U+0085, U+2028 and U+2029 do not end a line, and a CR is
    written as `\n`
  - tables follow GFM, and a link destination in `<...>` is read
  - a numeric character reference to a control character or a noncharacter gives that
    character, and `\\` or a tab before a line end follow CommonMark.

## Consequences

- `internal/markdown` is a configuration of goldmark, about 30 lines, with no code that
  writes or escapes HTML.
- The defect of mistletoe's image `src` is not in the port.
- A post with one of these inputs gets other HTML after the binary swap. Posts already in
  the database keep their stored HTML.
- Tests of Markdown compare with mistletoe's probes only for inputs that give the same
  bytes.
