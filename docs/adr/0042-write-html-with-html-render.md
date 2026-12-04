# 42. Write HTML with html.Render

Date: 2026-12-13

## Status

Accepted

## Context

The original parses HTML with BeautifulSoup (bs4) and html5lib, changes the tree, and
writes it again with `decode_contents()`. The rulebook maps bs4 to
`golang.org/x/net/html`. The first port of `app/utils/privacy_replace.py` wrote the tree
with a custom function that copied the output form of bs4: it escaped only `&`, `<` and
`>`, it selected the quote of an attribute from its value, and it wrote `<br/>` for a void
element.

In the review of [#52](https://github.com/nevkontakte/microblog.go/pull/52), these facts
were found:

- Custom HTML writing is a frequent cause of XSS, as for the Markdown renderer
  ([0041](0041-render-markdown-with-the-default-goldmark-renderer.md)).
- `html.Render` writes the same document as bs4. Only the bytes are different: it escapes
  `"` and `'` in a text, and it always quotes an attribute with `"`.
- In `app/templates.py`, the HTML of `replace_content` goes to `bleach.clean`, which
  parses it again. So the bytes have no effect on the page.

## Decision

The port writes a parsed HTML tree with `html.Render` of `golang.org/x/net/html`. It does
not copy the output form of bs4 and has no custom HTML writer.

## Consequences

- The port has less code, and `golang.org/x/net/html` does all the escaping.
- Where the original writes bs4 output, the port writes the same document in other bytes.
  A judge test that compares such HTML compares the parsed documents, not the bytes.
