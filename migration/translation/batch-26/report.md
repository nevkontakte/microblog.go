# Translation, batch 26

Date: 2026-12-31. Prompt: `migration-kit/prompts/04-translation-kickoff.md`. Rulebook: as
after batch 25, with project rule 8 of `CLAUDE.md` for the cost log (#185).

## What ran

- **Units:**

  | Part | Source                       | Target                                | Source lines | Target lines | `BUG(port)` |
  | ---- | ---------------------------- | ------------------------------------- | -----------: | -----------: | ----------: |
  | 1    | `app/incoming_activities.py` | `internal/app/incoming_activities.go` |          165 |          317 |           2 |
  | 2    | `app/redirect.py`            | `internal/web/redirect.go`            |           28 |           41 |           0 |

  Neither file has a `TODO(port)` or a `PERF(port)`. Nothing calls the new code yet. The
  port of `app/main.py` registers the inbox route and starts the incoming worker, and the
  IndieAuth routes call `redirect`.

- **Pipeline:** an implementer, two reviewers and the tests for each part on Sonnet 5.6. I
  wrote the design, was the judge, applied the confirmed findings and did the clean-up and
  the review against `STYLE.md`, on Opus 5.5.

  1. **Part 1** (#187). 3 points, all confirmed. An object whose first type is not a
     string was an error, and the original takes it as an object that is not an actor. A
     row without an object or a sender stays due and blocks the later rows (`BUG(port)`).
     A comment about `begin_nested` was not complete.
  2. **Part 2** (#186). 6 points: 5 confirmed, 2 pairs the same, and 1 for you (below).
     The reviewers asked for the Latin-1 encoding of Starlette in the Refresh header, and
     for an error on a control character. You decided in the review not to reproduce these
     defects. So the port sends the UTF-8 bytes, and the inventory row of `indieauth_flow`
     now says the same.

- **Tests.** One test commit for each part. `go test` is not allowed in this session, so
  CI is their first run. The 60 s limit of the incoming worker has no test, because a test
  must not depend on time (STYLE 7.7).

## Decisions

- **`begin_nested` has no Go form.** Each failure of the original rolls back the whole
  transaction, so the savepoint changes nothing.
- **Two copies of the retry helpers.** The original has 8 tries in the incoming worker and
  16 in the outgoing worker, so the port keeps two copies.
- **The error texts of `redirect` do not contain the URL,** because the IndieAuth flow
  puts its authorization code in it.

## Closed questions

- **`Content-Length` of the pages** (#186). `templates.RenderTemplate` sets no
  `Content-Length`, so Go sends a page larger than 2 KiB with chunked encoding. Starlette
  always sends `Content-Length`. You decided to leave it: only browsers read these pages,
  and each HTTP/1.1 client accepts a chunked response.

## Burndown and next

- **Done:** 12,418 of 16,471 lines of the original (75%). This batch adds 193 lines.
- **Next (batch 27):** IndieAuth: `app/utils/indieauth.py` (53 lines) and
  `app/indieauth.py` (552 lines), after your review of this batch. Then Micropub and
  `app/main.py`.
- **Cost:** about $14 in 24 active minutes, with 8 subagents: $11.13 on Opus and $3.28 on
  Sonnet (line `3-batch26` of `migration/cost-log.tsv`). The window starts at the gate of
  batch 25, so it also includes the work on #185. I calculated it with
  `migration/scripts/session_cost.py`.
