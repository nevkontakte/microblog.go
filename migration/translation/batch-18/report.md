# Translation, batch 18

Date: 2026-12-28. Prompt: `migration-kit/prompts/04-translation-kickoff.md`. Rulebook:
after #131 (ADR 0074).

## What ran

- **Unit:** `app/webmentions.py`, the first route file of `internal/web`. Its route is a
  method of `*web.Server` and is not registered until `app/main.py` (ADR 0074).

  | File             | Python lines | Go lines | Test lines | `TODO(port)` | `BUG(port)` |
  | ---------------- | -----------: | -------: | ---------: | -----------: | ----------: |
  | `webmentions.go` |          232 |      480 |        470 |            0 |           3 |

- **Pipeline** (`migration/translation/prompts/README.md`), all nine steps:
  1. The implementer, both reviewers, the fixer and the tests on Sonnet 5.6. The judge,
     the cleanup and the quality review on Opus 5.5. The file is not on the protocol list
     of the model plan.
  2. The reviewers gave 6 findings. The judge confirmed 5: 1 behavior and 4 markers. The
     sixth was a duplicate.
  3. The quality review gave 3 style findings. The cleanup applied all 3.
  4. My own review against `STYLE.md`: I changed one godoc and one test comment.
- **PRs:** a stack of three, by component
  ([ADR 0070](../../../docs/adr/0070-split-a-batch-into-pull-requests-by-component.md)),
  as the owner asked in the session:
  1. The link check `IsSourceContainingTarget`, with its tests. The cleanup did not change
     it, so this PR has no cleanup commit.
  2. The middleware `form.RemoveFiles` (decision 1), then the endpoint
     `WebmentionEndpoint` and its two helpers, with the translation, cleanup and test
     commits. The helpers only serve the endpoint, so they stay in its PR.
  3. This report.
- **Tests:** `webmentions_test.go` calls `WebmentionEndpoint` directly, inside
  `database.SessionMiddleware`, with `testdb` and `testserver`. It covers each path of the
  handler: the invalid payloads, an invalid target, a source without a link, a new and an
  updated Webmention, the three types, a target under `/articles/`, and a failed fetch.
  One case sends a multipart body. CI runs the tests.

## Decisions

You decided each item in the review.

1. **The temporary files of a multipart form.** `r.ParseMultipartForm` writes the part of
   a body over `form.MaxMemory` to temporary files. `net/http` removes them only for the
   request that it made. `database.SessionMiddleware` gives the handler a copy
   (`r.WithContext`), so the server never removes the files of the copy. Each large POST
   would leave files on the disk.
   - **Decision:** a middleware removes them by default. #132 adds `form.RemoveFiles`
     with its test, and a rule in the rulebook, §2, "Forms": the server wraps each route
     in it, inside each middleware that copies the request. The batch of `app/main.py`
     does this. The routes do not remove the files.
2. **The defects of the original** (the BUG rule):

   - A link to a host that does not resolve, before the link to the target, gives a 500.
     **Fixed in #133**:
     [ADR 0075](../../../docs/adr/0075-skip-the-links-that-do-not-resolve-in-a-webmention-source.md)
     skips such a link with a warning.
   - A source that answers 404 or 410 gives a 500, and its stored Webmention stays. The
     judge scenario `webmention__gone_source` shows it. **Fix after parity.**
   - `webmention.source` has a unique index, so a second target from the same source page
     gives a 500. **Fix after parity.**
   - A stored Webmention with no type, from an old version of the original, gives a 500.
     **Keep.**

   The three defects that stay have a `BUG(port)` marker. The two fixes after parity are
   in
   [`migration/post-parity/webmention-defects.md`](../../post-parity/webmention-defects.md).

## Queued amendments

- **Inventory.** The rows 663 to 675 of `app/webmentions.py` write `web.ServerError`. The
  type is `httperror.ServerError` (ADR 0033). Row 663 puts the `Early-Data` check (425) in
  this route. It is a dependency of the whole app, in `app/main.py`.

## Burndown and next

- **Done:** 39 of 58 units (67%). `internal/web/main.go` exists, but only as the
  declaration of batch 17.
- **Next (batch 19):** `app/templates.py`, as you decided in the review of #131.
- **Cost:** $7.42 in 11 active minutes, with 8 subagents: $4.75 on Opus and $2.67 on
  Sonnet (line `3-batch18` of `migration/cost-log.tsv`). The review of batch 17 cost $4.24
  in 20 active minutes (line `3-batch17-review`).
