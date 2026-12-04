# 39. Tolerate the differences of the batch-2 ports

Date: 2026-12-03

## Status

Accepted

## Context

Rulebook §0 lets the port differ from the original only when the owner approves the
difference and an ADR records it. The second batch of the translation ports
`app/config.py` and `app/utils/privacy_replace.py`. The reviews found differences that the
port cannot remove without a copy of a Python library. Each one applies only to input that
the original's callers do not normally receive.

## Decision

The port keeps these differences from the original:

1. **Links that `url.Parse` refuses (`internal/privacyreplace`).** ADR 0030 tolerates a
   bad `%` escape and a space or control character in the host. `url.Parse` also refuses a
   port that is not a number, a leading space, and a tab or a newline in the URL. urlparse
   reads these links. For such a link, the port keeps the original host, logs a warning
   and does not apply the privacy replacement.

2. **The text of a replaced link (`internal/privacyreplace`).** urlparse's `geturl()`
   writes the path, the query and the fragment of the link as they are. The port writes
   the link with `url.URL.String()`, which percent-encodes the characters that are not
   ASCII and the spaces in the path and the fragment, and keeps an empty `?`. The link is
   the same URL for a browser. Only a link whose host the port replaces is affected.

3. **Compressed signed tokens (`internal/config`).** itsdangerous compresses the payload
   of a token with zlib when the result is shorter. The zlib of Go writes other bytes than
   the zlib of Python, so a compressed token has other bytes. Each side reads the tokens
   of the other side, so the cookies of a session that started before the binary swap stay
   valid. A token with an uncompressed payload is the same, byte for byte.

A test (ADR 0037) that covers one of these inputs asserts the port's result and cites this
ADR.

## Consequences

- The port uses `net/url` with no copy of urlparse, also to write a replaced link.
- A link with one of these malformed forms keeps its original host in a post.
