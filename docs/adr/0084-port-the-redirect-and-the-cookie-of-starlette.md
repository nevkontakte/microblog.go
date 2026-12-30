# 84. Port the redirect and the cookie of Starlette

Date: 2026-12-30

## Status

Accepted

## Context

The routes of `app/admin.py` answer with `RedirectResponse(url, status_code=302)`, and the
login and the logout set the cookie `session` with `Response.set_cookie`. Later route
files do the same. These are HTTP responses, so the port must keep them
([0003](0003-keep-wire-and-disk-compatibility.md)).

Starlette 0.19.1 and the standard library write them in different ways:

- `RedirectResponse` writes an empty body with `Content-Length: 0`. It quotes the URL with
  `urllib.parse.quote` and the safe characters `:/%#?=@[]!$&'()*+,;`. `http.Redirect`
  writes an HTML body for GET, sets `Content-Type`, and changes a relative URL.
- `set_cookie` writes `session=<value>; Path=/; SameSite=lax`. `http.SetCookie` writes
  `SameSite=Lax`.

The rulebook names no package for these behaviors (§2, "HTTP").

## Decision

The new package `internal/response` ports the two behaviors:

- `response.Redirect(w, url, status)` is `RedirectResponse`. It escapes the URL with
  `url.Parse` and `url.URL.String` of the standard library
  ([0030](0030-use-the-standard-library-for-urls-base64-and-templates.md)), not with a
  port of `urllib.parse.quote`, as the owner asked in the review. The text is different
  from Starlette in some cases, which the godoc of `Redirect` names.
- `response.SetCookie(w, key, value)` is `set_cookie` with its default arguments. The port
  does not quote a value as `http.cookies` does. `SetCookie` returns an error for a value
  that needs quotes. A signed token never needs them.

The package has a file `NOTICE` with the license of Starlette
([0078](0078-keep-the-license-notices-of-a-ported-library-in-its-package.md)). The
rulebook gets a rule for these responses (§2, "HTTP", "Responses").

## Consequences

- A route never calls `http.Redirect` or `http.SetCookie`.
- The `Location` of a redirect can be different from Starlette. Examples are a URL with a
  space in the query, with a control character, or with a space and an escaped `/` in the
  path.
- A route that needs another argument of `set_cookie` adds it to `internal/response`.
- The redirect of `HTTPException(status_code=302, headers={"Location": ...})` is not
  `RedirectResponse`. It is an `httperror.ServerError`, which the handler wrapper writes.
