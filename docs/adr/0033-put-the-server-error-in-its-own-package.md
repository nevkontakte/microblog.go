# 33. Put the server error in its own package

Date: 2026-11-29

## Status

Accepted

## Context

The rulebook (§4) put `ServerError`, the port of FastAPI's `HTTPException`, in
`internal/web`. But files of `internal/app` also raise `HTTPException`. For example,
`app/httpsig.py:222` gives a 401 for a bad signature. `internal/web` imports
`internal/app` ([0016](0016-define-the-port-scope-and-layout.md)), so `internal/app`
cannot import `internal/web`. In round 2 of the stress test, the translation that followed
the rule did not build (`migration/stress-test/diff-httpsig.tsv`, D13). The owner approved
a separate package in the review of
[#45](https://github.com/nevkontakte/microblog.go/pull/45) (T2).

[0028](0028-put-the-http-client-in-its-own-package.md) solved the same problem for
`ClientError`.

## Decision

- A new leaf package, `internal/httperror`, holds `ServerError`. It imports no package of
  the port.
- `internal/app` and `internal/web` both return `*httperror.ServerError` for
  `raise HTTPException(...)`.
- The handler wrapper in `internal/web` writes the response for a `ServerError`, as
  before.

## Consequences

- Every file that raises `HTTPException` uses one error type, so the handler wrapper
  treats all of them in the same way.
- The port has one more small package.
