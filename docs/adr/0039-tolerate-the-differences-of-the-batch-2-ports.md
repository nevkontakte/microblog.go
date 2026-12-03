# 39. Tolerate the differences of the batch-2 ports

Date: 2026-12-03

## Status

Accepted

## Context

Rulebook §0 lets the port differ from the original only when the owner approves the
difference and an ADR records it. The second batch of the translation ports
`app/config.py`, `app/utils/privacy_replace.py` and the Markdown renderer (ADR 0021). The
reviews found differences that the port cannot remove without a copy of a Python library.
Each one applies only to input that the original's callers do not normally receive.

## Decision

The port keeps these differences from the original:

1. **Markdown (`internal/markdown`).** goldmark gives another HTML than mistletoe for
   these inputs:
   - a CR in the input: mistletoe keeps `\r\n` in a paragraph, a code block and an HTML
     block, and goldmark writes `\n`. A NUL becomes U+FFFD.
   - a table that does not follow GFM: mistletoe needs only `---` in the second line and
     `|` in each line. goldmark follows GFM. A row with more cells than the header, and a
     line without a pipe after a row, also give other HTML.
   - a link destination in `<...>`: goldmark reads it, and mistletoe does not.
   - `\\` before a line end, a tab before a line end, and a line of NBSP only.
   - a strikethrough with `~~` that is not next to text (`~~ a ~~`), or with a run of
     three or more `~`. mistletoe's regular expression has no flanking rule.
   - a numeric character reference to a control character, DEL or a noncharacter (`&#1;`):
     mistletoe gives an empty string, and goldmark gives the character.
   - an empty indented code block.

   The BUG(port) comment of `markdown.Markdown` lists each input with the output of the
   original.

2. **Links that `url.Parse` refuses (`internal/privacyreplace`).** ADR 0030 tolerates a
   bad `%` escape and a space or control character in the host. `url.Parse` also refuses a
   port that is not a number, a leading space, and a tab or a newline in the URL. urlparse
   reads these links. For such a link, the port keeps the original host, logs a warning
   and does not apply the privacy replacement.

3. **Compressed signed tokens (`internal/config`).** itsdangerous compresses the payload
   of a token with zlib when the result is shorter. The zlib of Go writes other bytes than
   the zlib of Python, so a compressed token has other bytes. Each side reads the tokens
   of the other side, so the cookies of a session that started before the binary swap stay
   valid. A token with an uncompressed payload is the same, byte for byte.

A test (ADR 0037) that covers one of these inputs asserts the port's result and cites this
ADR.

## Consequences

- The port uses goldmark and `net/url` with no copy of mistletoe or of urlparse.
- A post with one of these Markdown inputs gets other HTML after the binary swap. Posts
  already in the database keep their stored HTML.
- A link with one of these malformed forms keeps its original host in a post.
