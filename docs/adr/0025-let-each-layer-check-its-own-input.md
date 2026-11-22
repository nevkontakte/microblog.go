# 25. Let each layer check its own input

Date: 2026-11-28

## Status

Accepted

## Context

ADR [0018](0018-serve-http-with-the-standard-library.md) turns FastAPI's checking
dependencies into middleware: the admin session check, the CSRF check and the 0-RTT check.
FastAPI runs a route's steps in another order (`fastapi/routing.py:186-214`):

1. It parses the body. A malformed body gives 400 ("There was an error parsing the body").
2. It solves the dependencies and validates the route's fields together. Missing or empty
   form fields, the dependency's `csrf_token` included, are reported in one 422 body, CSRF
   first (inventory row `app/admin.py` `login_validation`).

With the checks as middleware, the port differs in two cases:

- **A malformed body** on a route that takes a form gets 302 (no admin session) or 425
  (`Early-Data: 1`), where the original gives 400.
- **A request without `csrf_token`** gets a 422 that lists only `csrf_token`, where the
  original lists every missing field.

Matching both would need a body parse outside the middleware chain, and a CSRF middleware
that hands a pending error to the route's validation. That couples the layers for
responses that a browser on the app's own pages doesn't trigger: it sends a well-formed
body, and the form carries the CSRF token that the page rendered. The rulebook allows a tolerated
difference only with the owner's approval and an ADR (`migration/RULEBOOK.md` §0). The
owner approved both in the review of the inventory
([#40](https://github.com/nevkontakte/microblog.go/pull/40)).

## Decision

- Each middleware checks its own input and refuses on its own. The handler parses the
  body and validates its own fields.
- A malformed body gets whatever response the first layer that refuses gives; the
  handler gives the 400 when every middleware lets the request through.
- The CSRF middleware answers a missing or empty token with FastAPI's 422 body for that
  field alone, and an invalid token with 403.
- The judge doesn't send malformed bodies, and its form posts always carry a CSRF token
  (`internal/judge/client.go`).

## Consequences

- The middleware stays independent of the handlers, as ADR 0018 intends.
- A client that sends a malformed body, or omits the CSRF token and other fields, sees
  another status or a shorter 422 list than with the original.
- Rulebook amendments 18 and 19 record the rule. The inventory row for `login_validation`
  changes with amendment 19.
