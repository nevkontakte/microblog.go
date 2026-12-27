# 64. Escape the code of a code block

Date: 2026-12-27

## Status

Accepted

## Context

Rulebook §3 tells the port to copy the behavior of the original, also where it is a
defect. The owner can decide to change a behavior before parity, and an ADR records each
change.

`render_block_code` in `app/source.py` writes the code of a code block without escaping.
So the browser reads `<b>` in a code block as HTML, and the reader of a post with an HTML
snippet does not see the snippet. CommonMark says that the content of a code block is
literal text, and goldmark escapes it.

goldmark's renderer for a code block cannot write the attribute `data-microblogpub-lexer`,
which other microblog.pub servers read to highlight the code.

## Decision

The port keeps its own renderer for code blocks, with the attribute and the newlines of
the original. The renderer escapes the code with goldmark's writer, as goldmark's own
renderer does.

## Consequences

- A new post with an HTML snippet in a code block shows the snippet as text.
- The page of a post with `a < b` in a code block does not change, because the highlight
  step reads `<` and `&lt;` as the same text.
- Posts already in the database keep their stored HTML.
