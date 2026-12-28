# 74. Declare the core of the HTTP server before the route files

Date: 2026-12-28

## Status

Accepted

Amends [0036](0036-translate-in-batches-of-packages.md)

## Context

The port translates the files in import order
([0036](0036-translate-in-batches-of-packages.md)). A file comes after all the files that
it imports, so its agent reads their real Go code.

The routers of the original are in `app/webmentions.py`, `app/admin.py`,
`app/indieauth.py` and `app/micropub.py`. `app/main.py` imports all of them, so it comes
after them in `migration/depmap/order.txt`. But in the port, each route is a method of
`*web.Server`, and the handler wrapper and `urlFor` write its errors and its URLs
(rulebook §2, "HTTP"). These are in `internal/web/main.go`, the port of `app/main.py`. So
the first route file, `app/webmentions.py`, needs declarations of a file that comes later.

The same is true for `internal/form`, the form helpers that rulebook §4 puts in their own
package. They port behavior of FastAPI and Starlette, not a file of the original, so no
batch owns them.

The rulebook solves the same problem for the two cycles of `internal/app` with
declarations: a signature with a body that panics, which the owner reviews at a gate
before the cycle (§4). The rulebook has no rule for the route files.

## Decision

1. Before the first route file, these names get a declaration, as the declarations of the
   cycles have one:
   - `internal/web/main.go`: the type `Server`, the type `handlerFunc` of a route method,
     the handler wrapper `Server.handle`, and `Server.urlFor`.
   - `internal/form/form.go`: `MaxMemory`, `FieldError` and `ValidationError`.
2. The owner reviews them at the gate of batch 17.
3. The agent of `app/main.py` writes the bodies of the names of `internal/web/main.go`,
   and adds the fields of `Server`. It keeps the signatures. If a signature must change,
   it writes a `TODO(port)` and reports it.
4. `internal/form` has no parser of the body. Each site calls
   `r.ParseMultipartForm(form.MaxMemory)`, which also parses a URL-encoded body, as the
   rulebook says (§2, "Forms").
5. Until `app/main.py` is translated, the route methods are not registered. Their tests
   call a method directly and check the error that it returns, so they do not need the
   handler wrapper.

## Consequences

- The route files translate in the order of `order.txt`, before `app/main.py`.
- The tests of a route file do not cover the handler wrapper and the registration. The
  tests of `app/main.py` cover them, and the judge covers the routes from the outside.
- `Server` has no fields until `app/main.py` is translated. A route method that needs a
  dependency of the server takes it from the request context or from a package, as the
  original does, or writes a `TODO(port)`.
