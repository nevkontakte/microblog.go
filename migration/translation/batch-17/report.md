# Translation, batch 17

Date: 2026-12-28. Prompt: `migration-kit/prompts/04-translation-kickoff.md`. Rulebook:
amended in this PR (§4, "Order", by ADR 0074).

## What ran

- **Scope.** The declaration of the core of `internal/web`, before the first route file.
  The owner reviews it at this gate. The owner chose this way in the session, from three
  options: this gate, the web files last, or this gate with a parallel batch.
- **Why.** The next file, `app/webmentions.py`, is the first file of `internal/web`. Its
  route must be a method of `*web.Server`, and the handler wrapper writes its errors
  (rulebook §2, "HTTP"). These are in `internal/web/main.go`, the port of `app/main.py`,
  which comes near the end of `migration/depmap/order.txt` because it imports all the
  routers. The rulebook had a rule for this problem only for the cycles of `internal/app`.
- **Declaration**
  ([ADR 0074](../../../docs/adr/0074-declare-the-core-of-the-http-server-before-the-route-files.md)):

  | Name                 | File                   | Writes the body            |
  | -------------------- | ---------------------- | -------------------------- |
  | `Server` (no fields) | `internal/web/main.go` | `app/main.py` (the fields) |
  | `handlerFunc`        | `internal/web/main.go` | — (a type)                 |
  | `Server.handle`      | `internal/web/main.go` | `app/main.py`              |
  | `Server.urlFor`      | `internal/web/main.go` | `app/main.py`              |
  | `MaxMemory`          | `internal/form`        | — (a constant)             |
  | `FieldError`         | `internal/form`        | — (a type)                 |
  | `ValidationError`    | `internal/form`        | — (a type, with `Error`)   |

  - Each body panics with `TODO(port): declaration`.
  - The route methods are not registered until `app/main.py`. Their tests call a method
    directly and check the error that it returns.

- **Rulebook.** §4, "Order", has a new item that lists these declarations, and cites
  ADR 0074. ADR 0036 has the status line "Amended by 0074". §2, "Forms", tells how a site
  parses a form with Go's parser, after the review.
- **Pipeline:** I wrote the declaration, the ADR and this report myself, on Opus, with no
  subagents.
- **Checks:** `go build ./...`, `go vet` of the two packages and gofmt pass.

## Decisions for you

1. **The signatures.** My recommendation is in the code:

   - A route method is `func(w http.ResponseWriter, r *http.Request) error`. It returns an
     `*httperror.ServerError` or a `*form.ValidationError`, and the wrapper writes it. Any
     other error is a defect, and the wrapper panics with it (rulebook §2, "The handler
     wrapper").
   - `urlFor(r, name, params...)` takes the path parameters as pairs of a name and a
     value, as the rulebook writes the call. The other choice is a `map[string]string`.
     Only a few calls of the original have parameters, for example
     `url_for("outbox_by_public_id", public_id=...)`.
   - ~~`form.Parse(r)` fills `r.PostForm` and returns only an error.~~ Removed in the
     review: Go's `r.ParseMultipartForm(form.MaxMemory)` does the same, and a helper would
     hide which error a site wants. The rulebook (§2, "Forms") now tells each site how to
     call it and which error to give.

   **The first two are accepted in the review of #131. The owner agreed to remove the
   third.**

2. **`app/templates.py` was never translated.** It is in the first group of
   `migration/depmap/order.txt`, but no batch translated it, and
   `internal/templates/templates.go` does not exist. `app/admin.py`, `app/redirect.py`,
   `app/indieauth.py` and `app/main.py` import it. `app/webmentions.py` does not. My
   recommendation: batch 18 is `app/webmentions.py`, and batch 19 is `app/templates.py`,
   before `app/admin.py`. **Accepted in the review of #131.**

## Corrections to earlier reports

- **Burndown.** The report of batch 16 says 33 of 58 units. A count of the manifest
  targets that exist on the branch of the batch 16 report gives 38 of 58. The earlier
  reports counted fewer units than were done. From this report on, the count is the number
  of manifest targets that exist.

## Burndown and next

- **Done:** 38 of 58 units (66%). This gate adds no unit: the declarations belong to
  `app/main.py`, and `internal/form` has no Python file.
- **Next (batch 18):** `app/webmentions.py`, after the owner merges this PR.
- **Cost:** $2.54 in 5 active minutes, all Opus (line `3-batch17` of
  `migration/cost-log.tsv`). The review of batch 16 (the compatibility layer, ADR 0073 and
  the answers) cost $8.00 in 29 active minutes (line `3-batch16-review`).
