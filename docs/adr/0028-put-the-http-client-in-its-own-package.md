# 28. Put the HTTP client in its own package

Date: 2026-11-28

## Status

Accepted

## Context

ADR [0016](0016-define-the-port-scope-and-layout.md) puts the translated files in layered
packages. `internal/webfinger`, `internal/microformats` and `internal/webmention` are in
layer 3. `internal/app`, the ActivityPub core, is in layer 4 and imports them.

The original makes HTTP requests with httpx in all of these files. Each one builds its own
`httpx.AsyncClient`, and several catch httpx's errors (`except httpx.HTTPError`,
`except httpx.HTTPStatusError`). The rulebook translates those errors to `ClientError`, an
error status that our HTTP client got from another server, and `IsHTTPError`, the test
for any httpx error (amendment 6). It also translates httpx's per-phase timeouts the same
way at every call site (amendment 11).

Amendment 6 first put `ClientError` in `internal/app/activitypub.go`, next to what it took
to be its only user. Applying the amendment showed users in layer 3 too, which would need
an import from layer 3 to layer 4: a cycle.

## Decision

- A leaf package, `internal/httpclient`, holds what every HTTP call site shares:
  - the constructor of an `http.Client` with the source's timeouts (rulebook §2, "HTTP
    client");
  - `ClientError{Response}`;
  - `IsHTTPError(err)`.
- It imports no in-scope package. It sits in layer 1 of ADR 0016's layout, next to
  `internal/text`.
- It has no Python counterpart: it holds the translation of httpx's behavior, which every
  file shares.
- Each call site still builds or reuses a client as its source file does, and sets the
  source's headers itself.

## Consequences

- Layers 3 and 4 use the same error type and the same timeout rules, without a cycle.
- The package is the one place to change if httpx's behavior needs another translation.
- ADR 0016's layer list gains one Go-only package. The dependency map
  (`migration/depmap/`) is unchanged, because it maps Python files.
