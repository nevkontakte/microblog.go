# Translation, batch 23

Date: 2026-12-30. Prompt: `migration-kit/prompts/04-translation-kickoff.md`. Rulebook: as
after batch 22.

## What ran

- **Units:** the ten public pages of `app/templates` (361 lines). They go to
  `internal/templates/html` with the same names (388 lines, 1 `BUG(port)`). Their data
  types are in `internal/templates/pages.go` (2 new `BUG(port)`). No unit has a
  `TODO(port)`.

  | Pages of the original                    | Data                              |
  | ---------------------------------------- | --------------------------------- |
  | `index.html`, `articles.html`            | `IndexPage`, `ArticlesPage`       |
  | `object.html`                            | `ObjectPage`, with `ReplyNode`    |
  | `followers.html`, `following.html`       | `FollowersPage`, `FollowingPage`  |
  | `custom_page.html`, `remote_follow.html` | `CustomPage`, `RemoteFollowPage`  |
  | `remote_interact.html`                   | `RemoteInteractPage`              |
  | `lookup.html`, `indieauth_flow.html`     | `LookupPage`, `IndieAuthFlowPage` |

- **Design.** Each page is a template of its own file, as the pages of batch 21 are. It
  uses the defines of batch 22. A field of a data type holds a value that the route gives
  to `render_template`. A method does only what a Go template cannot do as Jinja does:
  arithmetic, a test of a `*string` by its value, and the excerpt of `object.html`. The
  macro `display_replies_tree` becomes a recursive define.

- **New helpers.**

  - `text.PyStrip` is `str.strip()` of Python. The templates call it as the Jinja filter
    `trim`, and `opengraph.go` uses it.
  - `truncateWords` is the Jinja filter `truncate(50)` without `killwords`.

- **Pipeline:** an implementer, two reviewers and the tests for each part on Sonnet 5.6,
  in parallel. I wrote the design, was the judge, applied the confirmed findings and did
  the clean-up and the review against `STYLE.md`, on Opus 5.5.

  1. **`index.html` and `articles.html`** (#163). 4 points, 2 confirmed.
  2. **`object.html`** (#164). 3 points, 2 confirmed. I also found that the excerpt must
     take the summary when the content is `""`.
  3. **Five small pages** (#165). 3 points, 2 confirmed.
  4. **`lookup.html` and `indieauth_flow.html`** (#166). 3 points, 2 confirmed.

  Six of the 13 points were the same: the code of `str.strip()` was in three places. No
  confirmed point changed the markup of a page.

- **Tests.** Four agents wrote their own helper to cut a part of a page. I kept one,
  `between`, in all four test commits. A probe program checked the expected strings. The
  expected markup comes from runs of the original templates with Jinja. `go test` is not
  allowed in this session, so CI runs the tests.

## Decisions

- **No ADR.** The batch follows ADR 0076 and the decisions of batches 21 and 22.
- **No `og:image` without an icon** on `index.html`, `object.html` and `custom_page.html`,
  as you decided in #153.
- **The typo of `indieauth_flow.html`.** The original has `<div class"indieauth-box">`,
  with no `=`. html/template does not parse it, and a browser gives that element no class.
  You asked in #166 to fix the typo. So the port writes `<div class="indieauth-box">`, and
  the rules of the stylesheet for this class now apply.
- **`IndieAuthFlowPage` has its own fields for the client.** `app/utils/indieauth.py` is
  not translated yet. The route will copy the logo, the name and the URL of the client.
- **One finding not confirmed.** A reviewer said that `html2text` differs from the
  original on some escapes, for example after `<br>` or a link. Five probes gave the same
  text as Python. Tell me if you know a case.

## For the routes

The routes are not translated yet. The godocs say what each page needs. The most important
points:

- Each object of `IndexPage.Objects` must have its attachments loaded. A share must have
  its object loaded. Else the page shows an empty box, without an error.
- `ObjectPage` needs the work of `_merge_replies`, `_filter_webmentions` and the merge of
  the faces of `main.py`.

## Burndown and next

- **Done:** 10,575 of 16,471 lines of the original (64%). This batch adds 361 lines.
- **Next (batch 24):** the admin pages: the eight `admin_*.html` files and
  `notifications.html` (about 420 lines), after your review of this stack.
- **Cost:** about $20 in 16 active minutes, with 16 subagents: $9.21 on Opus and $11.19 on
  Sonnet (line `3-batch23` of `migration/cost-log.tsv`). I calculated it from the token
  counts of the transcripts, with the list prices and the price of a one-hour cache write.
