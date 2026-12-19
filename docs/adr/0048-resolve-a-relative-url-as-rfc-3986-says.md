# 48. Resolve a relative URL as RFC 3986 says

Date: 2026-12-19

## Status

Accepted

## Context

Rulebook §0 lets the port differ from the original only when the owner approves the
difference and an ADR records it.

`make_abs` of `app/utils/url.py` makes the URL of a link absolute against the URL of its
page. It has two defects:

- It does not resolve a reference against the page. It replaces the path of the page with
  the reference.
- It keeps each reference that starts with `http` as it is. So `httpissilly.com/blah`, a
  relative path, stays relative.

In the review of [#66](https://github.com/nevkontakte/microblog.go/pull/66), the owner
chose `url.URL.ResolveReference` of the standard library in place of an exact port, and
asked to check the scheme of the parsed reference in place of its first characters.

## Decision

`MakeAbs` of `internal/urlcheck` parses the reference. When the reference has a scheme, it
is absolute, and `MakeAbs` returns it as it is. Otherwise `MakeAbs` resolves it against
the page with `url.URL.ResolveReference`.

For a page `https://h.com/a/b`, these references give another URL than the original:

- A relative path: `p` gives `https://h.com/a/p`. The original gives `https://h.com/p`.
- A relative path that starts with `http`: `httpissilly.com/blah` gives
  `https://h.com/a/httpissilly.com/blah`. The original gives `httpissilly.com/blah`.
- An absolute URL with another scheme: `mailto:a@b.c` stays as it is. The original gives
  `https://h.com/mailto:a@b.c`.
- Dot segments: `../p` gives `https://h.com/p`. The original gives `https://h.com/../p`.
- A network-path reference: `//cdn/x` gives `https://cdn/x`. The original gives
  `https://h.com//cdn/x`.
- A query only, or an empty reference: the result keeps the path of the page. The original
  gives the root of the host.
- A space or a non-ASCII character gets a percent-escape.
- A bad percent-escape in the reference gives an error (ADR 0030). This is also true for
  an absolute reference, such as `http://h.com/%zz`, which the original keeps as it is.

A test (ADR 0037) that covers one of these inputs asserts the port's result.

## Consequences

- A link of a remote page gives the URL that a browser gives.
- The callers are the discovery of a Webmention endpoint, the photos of a Webmention,
  OpenGraph and the logo of an IndieAuth client. None of them is ActivityPub wire.
- The judge sends only links with an absolute path, so its recordings do not change.
- A remote page with a malformed absolute link gets an error from the port. The original
  keeps the link as it is.
