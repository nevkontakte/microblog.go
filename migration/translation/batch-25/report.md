# Translation, batch 25

Date: 2026-12-31. Prompt: `migration-kit/prompts/04-translation-kickoff.md`. Rulebook: as
after batch 24, with the new rule "Responses" (ADR 0084).

## What ran

- **Units:** the routes of `app/admin.py` (1,282 lines). They go to
  `internal/web/admin.go` (about 1,990 lines, 20 `BUG(port)`, 2 `TODO(port)`, 6
  `PERF(port)`, 1 `TODO(post-parity)`). The routes are not registered yet. `app/main.py`
  registers them, with its middleware (ADR 0074).

  | Part | Routes of the original                                                           |
  | ---- | -------------------------------------------------------------------------------- |
  | 1    | `user_session_or_redirect`, `get_lookup`, `admin_new`, `admin_bookmarks`         |
  | 2    | `admin_stream`, `admin_inbox`, `admin_direct_messages`                           |
  | 3    | `admin_outbox`, `get_notifications`, `admin_object`, `admin_profile`             |
  | 4    | the 17 actions from `admin_actions_force_delete` to `admin_actions_unpin`        |
  | 5    | `admin_actions_new`, `admin_actions_vote`, `login`, `login_validation`, `logout` |

- **Changes before the routes** (first PR, three ADRs):

  - `web.Server` gets the field `Templates` (ADR 0083). The port of `app/main.py` adds the
    other fields.
  - The new package `internal/response` has `Redirect` and `SetCookie`. They write the
    same headers as `RedirectResponse` and `set_cookie` of Starlette (ADR 0084). The
    redirect of the standard library writes a body, and its cookie writes `SameSite=Lax`.
  - `internal/app` exports the full scans of the models, so that a route can select rows
    with its own query (ADR 0085).

- **New helpers** (clean-up of part 1):

  - `form.Parse`, `form.Last`, `form.Fields` and `form.ParseFields` read a form as the
    `Form(...)` parameters of FastAPI do. `Fields` collects the errors of all fields in
    one `form.ValidationError`. It parses a bool as pydantic 1.10, and an int with
    `strconv.ParseInt`, as you decided in the review. Without them, each action had 25
    lines to read its form.
  - `templates.RenderPage`, `app.ActorByID`, `cursorTime` and the loaders of the rows
    remove the code that the handlers repeated (review of #177).
  - `config.CSRFMiddleware` is the dependency `verify_csrf_token`.

- **Pipeline:** an implementer, two reviewers and the tests for each part on Sonnet 5.6. I
  wrote the design, was the judge, applied the confirmed findings and did the clean-up and
  the review against `STYLE.md`, on Opus 5.5.

  1. **Part 1.** 6 points: 5 confirmed, 1 for you (below).
  2. **Part 2.** 9 points, 2 pairs the same, all confirmed. A repeated `cursor` or
     `filter_by` gave the first value, and Starlette gives the last. A mention with an
     `href` that is not a string gave a 500, and the original shows the page.
  3. **Part 3.** 7 points, 3 pairs the same, all confirmed. The notifications page wrote
     the page before it committed the new flags. So a failed commit could not give the 500
     of the original. The route now renders into a buffer, commits, then writes.
  4. **Part 4.** 7 points, 2 pairs the same, all confirmed (godocs, error texts, and the
     limits of an int).
  5. **Part 5.** 9 points, all confirmed. A large poll duration made a negative
     `time.Duration`, so the port published a poll that had already ended. It is now an
     error.

- **Tests.** One test commit for each part. Their fixtures are in
  `internal/web/admin_helpers_test.go`. `go test` is not allowed in this session. **Probes
  were blocked for parts 1, 4 and 5**: the auto mode check refused the `go run` of a probe
  program. So the expected values of these parts come from reading the code and from runs
  of the original in the venv. CI is their first run. The values of parts 2 and 3 were
  probed.

## Decisions

- **Three ADRs** in the first PR: 0083, 0084 and 0085.
- **A Create that wraps an actor** (`get_lookup`). `lookup.Lookup` gives such an actor as
  an object. As you agreed in the review, `lookUp` tests the type of the object, as the
  original does. A saved actor redirects to its profile. A new actor gives a 500, because
  `display_actor` reads `display_name`, which an object does not have (`BUG(port)`).
- **The redirect after the login is not checked** (`BUG(port)`). The original redirects to
  any `redirect` of the form, also to another site. The port does the same. I ask you on
  the PR if this stays until parity.
- **A body that does not parse.** FastAPI parses the form before the dependencies. So a
  POST without a session gives the 400 of a bad body before the redirect to the login, in
  the port too.
- **The parse of a URL-encoded body.** Go drops a pair that does not decode, such as
  `a=%zz`, and gives no error. Starlette keeps the text (`TODO(port)` in `form.Parse`).
- **Uploads.** Go keeps only the base of the name of a file, and gives the parts with an
  empty name apart from the files. Browsers send neither case (`TODO(port)`).
- **Numbers.** An int of a form is limited to int64, and a poll duration to the 292 years
  of a `time.Duration`. The original accepts more and fails later (`TODO(port)`).

## Burndown and next

- **Done:** 12,225 of 16,471 lines of the original (74%). This batch adds 1,282 lines.
- **Next (batch 26):** `app/incoming_activities.py` (165 lines) and `app/redirect.py` (28
  lines), after your review of this stack. Then the IndieAuth and Micropub routes.
- **Cost:** about $72 in 150 active minutes, with 25 subagents: $54.80 on Opus and $17.15
  on Sonnet (line `3-batch25` of `migration/cost-log.tsv`). The cost includes the reviews
  of this stack up to 2026-12-31 20:30 UTC, and the work on #182 and #183 that the reviews
  asked for. I calculated it from the token counts of the transcripts, with the list
  prices and the price of a one-hour cache write.
