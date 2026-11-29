# 30. Use the standard library for URLs, base64 and templates

Date: 2026-11-29

## Status

Accepted

## Context

The stress test proposed four helpers in `internal/text` that copy Python behaviors
exactly (`migration/stress-test/amendments.md`, S4). In the review of
[#43](https://github.com/nevkontakte/microblog.go/pull/43), the owner asked why Go's
standard library does not do each job. A probe compared Python 3.11 with Go 1.26 for each
case:

- **`urlparse(u).hostname`** (22 uses in 8 files). `url.Parse` and `Hostname` give the
  same host for valid URLs. Python also lower-cases the host. `url.Parse` refuses some
  malformed URLs that `urlparse` reads: a space or a control character in the host, and
  a bad `%` escape.
- **`str.format` on a template from the config or the network** (`app/main.py:150`, the
  owner's CSP template, and `:1208`, `:1252`, the remote-follow template from another
  server's WebFinger answer). `fmt.Sprintf` cannot read Python's `{name}` syntax.
  `strings.ReplaceAll` gives the same result for every template that uses only the
  documented field. Python also turns `{{` into `{` and `}}` into `}`, and raises an
  error (a 500) for an unknown field.
- **`urllib.parse.quote`** (`app/admin.py:64`, the return URL of the login redirect).
  `url.QueryEscape` differs only for `/` (`%2F`) and space (`+`). Both forms are valid in
  a query, and both decode to the same URL in Starlette and in Go.
- **`base64.urlsafe_b64decode`** (the two media proxy routes and the page cursor).
  `base64.URLEncoding` refuses characters outside the base64 alphabet. Python ignores
  them. Our own server makes these values, and they contain only base64 characters.

The owner approved the standard library in each case, with the differences tolerated.

## Decision

- `urlparse(u).hostname` becomes `url.Parse(u)`, then `text.PyLower(u.Hostname())`. When
  `url.Parse` gives an error, the translation takes the path that the source takes for a
  URL without a host.
- A `str.format` template from the config or the network becomes
  `strings.ReplaceAll(template, "{field}", value)` for its documented field. A constant
  template in the source becomes `fmt.Sprintf`.
- `urllib.parse.quote(s)` becomes `url.QueryEscape(s)`.
- `base64.urlsafe_b64decode(s)` becomes `base64.URLEncoding.DecodeString(s)`. Where the
  source calls `.decode()` on the result, the translation also checks `utf8.Valid`.
- `internal/text` gets no helper for these four behaviors.

## Consequences

- A remote ID or a link with a space or a bad `%` escape in it is refused, where the
  original reads it. Common servers do not send such IDs.
- A remote-follow or CSP template with `{{`, `}}` or an unknown field gives a redirect or
  a header with that text, where the original gives a 500.
- The `Location` header of the login redirect has `%2F` and `+` where the original has `/`
  and `%20`. The login page gets the same return URL.
- A person can edit a proxy or page-cursor URL by hand and add a character outside the
  base64 alphabet. That URL gets an error, where the original shows the page.
- The code uses functions that every Go reader knows.
