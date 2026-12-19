# 51. Fix the defects of the WebFinger lookup

Date: 2026-12-19

## Status

Accepted

## Context

Rulebook §0 lets the port differ from the original only when the owner approves the
difference and an ADR records it. Rulebook §3 tells the port to copy a defect of the
original and mark it `BUG(port)`.

`app/webfinger.py` finds the WebFinger URL of a host and requests the document of an
account. It has four defects. In the review of
[#67](https://github.com/nevkontakte/microblog.go/pull/67), the owner asked to fix them
when no test depends on them. No judge scenario depends on them: each scenario sends an
account such as `@b@b.test` to WebFinger, and the judge does not record the
`Authorization` header that the user info of a URL adds. No test of the original calls
`app/webfinger.py`: `tests/test_outbox.py` replaces `get_actor_url` with a mock.

## Decision

`internal/webfinger` fixes these defects:

1. **The order of the host-meta requests.** The original tries the set `{"http", "https"}`
   for host-meta, so the order changes with the hash seed. The port always tries https
   first, as it does for WebFinger.
2. **A success after a 404.** The original keeps its "not found" flag after a 403, 404 or
   410, so a document that the next URL gives is dropped. The port uses the document.
3. **An account with a leading `@`.** The original takes the host of `@alice@example.com`
   before it removes the leading `@`. So the host is `alice@example.com`, and the request
   carries the user info `alice`. The port takes the host `example.com`.
4. **A URL as the resource.** The original makes the WebFinger URL of an `http://` or
   `https://` resource, but never requests it, so it returns `None`. The port requests it,
   with the URL as the resource. No caller of the original sends a URL.

A test (ADR 0037, ADR 0047) that covers one of these inputs asserts the port's result.

## Consequences

- `internal/webfinger` has no `BUG(port)` marker.
- WebFinger sends other requests than the original only for the inputs of items 1 to 4. Of
  these, the judge sends only accounts with a leading `@` (item 3), and the requests that
  it records are the same.
