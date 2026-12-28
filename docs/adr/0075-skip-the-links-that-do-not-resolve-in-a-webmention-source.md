# 75. Skip the links that do not resolve in a Webmention source

Date: 2026-12-28

## Status

Accepted

## Context

Rulebook §2, "Rules from the kit", tells the port to copy a defect of the original and
mark it `BUG(port)`. The owner can decide, case by case, to fix a defect before parity
when no test depends on it. An ADR records each such fix.

A Webmention tells the server that a page, the source, links to a local object, the
target. `is_source_containing_target` of `app/webmentions.py` reads each link of the
source page and checks it with `is_url_valid` of `app/utils/url.py`. For a host that does
not resolve, `is_url_valid` does not return `False`: the DNS lookup raises, and nothing
catches the exception. So one dead link before the link to the target gives a 500 for the
whole Webmention, and the server does not store it. Dead links are common on old pages.

No judge scenario sends a source page with a link that does not resolve. No test of the
original covers it. In the review of
[#133](https://github.com/nevkontakte/microblog.go/pull/133), the owner asked to fix the
defect now.

## Decision

`IsSourceContainingTarget` in `internal/web/webmentions.go` skips a link whose host does
not resolve (`urlcheck.CheckURL` gives a `*net.DNSError`). It logs a warning with the link
and the error, and checks the next link.

- A cancelled request still stops the check and returns the error (rulebook §2,
  "Cancellation").
- Other errors of the check, such as a port out of range, still return an error, as in the
  original.

## Consequences

- A Webmention from a page with a dead link is stored when the page also links to the
  target. The original gives a 500.
- `IsSourceContainingTarget` has no `BUG(port)` marker. Its test asserts the port's
  result.
