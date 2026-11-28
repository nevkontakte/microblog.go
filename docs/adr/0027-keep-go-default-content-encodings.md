# 27. Keep Go's default content encodings

Date: 2026-11-28

## Status

Accepted

## Context

The original's HTTP client is httpx 0.23.0, and the original depends on Brotli
(`pyproject.toml:44`). So httpx sends `Accept-Encoding: gzip, deflate, br` on every
outgoing request, and decodes gzip, deflate and Brotli bodies (probed in the original's
venv). The requests go to other servers: ActivityPub fetches and deliveries, WebFinger,
the media proxy, link previews and webmentions.

Go's `http.Transport` sends `Accept-Encoding: gzip` and decodes gzip by itself. Matching
the original would need the client to set the header, turn off the transport's gzip
handling, and decode the three encodings itself, with a Brotli module added to the
dependency set ([0020](0020-adopt-the-go-dependency-set.md)).

A server picks an encoding from the ones the client lists. With Go's header it answers
with gzip or without an encoding, which Go reads. The content that the port receives is
then the same as the original's; only the request header differs.

The rulebook allows a tolerated difference only with the owner's approval and an ADR
(`migration/RULEBOOK.md` §0). The owner chose Go's default in the review of the
inventory ([#40](https://github.com/nevkontakte/microblog.go/pull/40)): "This should not
be a problem in practice."

## Decision

- The port's HTTP client keeps `http.Transport`'s default compression: it sends
  `Accept-Encoding: gzip` and decodes gzip.
- It doesn't decode `deflate` or `br`. The dependency set gets no Brotli module.
- The judge doesn't compare the `Accept-Encoding` header of outgoing requests.

## Consequences

- Outgoing requests carry another `Accept-Encoding` header than the original's. A server
  that logs or fingerprints it sees the difference.
- A server that ignores the header and sends `deflate` or `br` anyway gives a body that
  the port can't read, where the original reads it. No such server is known.
- The client stays the standard library's, with no decoding code of its own.
