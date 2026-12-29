# Translation, batch 22

Date: 2026-12-29. Prompt: `migration-kit/prompts/04-translation-kickoff.md`. Rulebook: as
after batch 21.

## What ran

- **Unit:** `app/templates/utils.html` (853 lines). The plan said 37 macros. The file has
  32 macros. It goes to `internal/templates/html/utils.html` (615 lines, 3 `BUG(port)`).
  The Go code is in `internal/templates`:

  | File             | Lines | `BUG(port)` | What                                            |
  | ---------------- | ----: | ----------: | ----------------------------------------------- |
  | `utils.go`       |   386 |           2 | the buttons, the box filters, the actor action  |
  | `actor.go`       |    86 |           1 | `ActorBox`, the data of `display_actor`         |
  | `attachments.go` |   145 |           2 | `NewAttachmentItems`, for `display_attachments` |
  | `object.go`      |   439 |           2 | `ObjectBox`, the data of `display_object`       |

  No unit has a `TODO(port)`.

- **The form of each macro** (ADR 0076, item 6). Each macro is a `{{define}}` with a data
  type. No macro is a Go function that returns `template.HTML`. Each macro writes markup
  that a reader must compare with the original. A define keeps that markup in a template.

  | Macros of the original                     | Define                       | Data                 |
  | ------------------------------------------ | ---------------------------- | -------------------- |
  | `embed_csrf_token`, `embed_redirect_url`   | `csrf_token`, `redirect_url` | a string             |
  | 17 `admin_*_button` macros that post       | `post_button`                | `PostButton`         |
  | 5 `admin_*_button` macros that open a page | `get_button`                 | `GetButton`          |
  | `display_box_filters`                      | `box_filters`                | `BoxFilters`         |
  | `display_tiny_actor_icon`                  | `tiny_actor_icon`            | the URL of the icon  |
  | `actor_action`                             | `actor_action`               | `ActorAction`        |
  | `display_actor`                            | `actor`                      | `ActorBox`           |
  | `display_webmention_reply`                 | `webmention_reply`           | `WebmentionReplyBox` |
  | `display_og_meta`                          | `og_meta`                    | one map of `og_meta` |
  | `display_attachments`                      | `attachments`                | `[]AttachmentItem`   |
  | `display_object`                           | `object`                     | `ObjectBox`          |

  The 22 buttons share two defines. A method of `Layout` with the name of the macro makes
  the data of each button. A template calls the methods of `app.BaseActor` and
  `app.BaseObject` directly. The data types add only what a Go template cannot do as Jinja
  does:

  - a field that one model has and the others do not.
  - a `*bool` or a `*string` that Jinja tests by its value.
  - a comparison of a value that is not a string.
  - the forms in which Python prints a time or a number.

- **Pipeline:** for each part, an implementer, two reviewers and the tests on Sonnet 5.6.
  I wrote the design of each part, was the judge, applied the confirmed findings and did
  the clean-up and the review against `STYLE.md`, on Opus 5.5.

  1. **The forms** (#157). The reviewers found 9 points, and I confirmed 4 different
     points. The largest: `RequestURL` must write the decoded path, as Starlette does. In
     your review, you asked about `r.URL.String()`. The port now keeps the encoded path,
     because the decoded path breaks a path with `%3F` or `%23`.
  2. **`display_actor` and `display_webmention_reply`** (#158). 10 points, 5 confirmed.
     The largest: a field of a remote profile with a `type` that is not a string failed
     the page. The original skips it.
  3. **`display_og_meta` and `display_attachments`** (#159). 6 points, 3 confirmed. The
     largest: the port read the sensitive flag and the inlined images of each object. The
     original reads them only for an object with an attachment or an image.
  4. **`display_object`** (#160). 11 points, 6 confirmed. None changed the markup. The
     test agent found that the h-card of the local actor wrote `None` for an actor without
     an icon. I applied your decision of #153 there too.

- **PRs:** a stack of five, by group of macros: #157, #158, #159, #160 and this report.

- **Tests:** CI passed on #157, #158 and #159. `go test` is not allowed in this session,
  so a probe program checked each expected value against the output of the port. CI runs
  the tests of #160.

## Decisions

- **No `template.HTML` functions.** ADR 0076 let this batch select a function for a macro.
  No macro needed one, so the batch adds no ADR.
- **`None` in the page.** Where the original writes `None` for a missing value, the port
  writes `None` too, with a `BUG(port)` comment (rulebook §2). There are two exceptions:
  - The h-card of the local actor writes no `u-photo`, as you decided in #153.
  - A field of a profile or an item of a poll with a null `name` shows an empty name. The
    header does the same, and such data is not valid ActivityPub.
- **Links with another scheme.** html/template writes `#ZgotmplZ` for a link with a scheme
  other than `http`, `https` or `mailto`, as `magnet:` or `at:`. The original writes the
  URL. This also blocks `javascript:` links, so the port keeps the difference. A comment
  in `utils.html` says this. Tell me if you want an allow list.

## Plan of the next batches

- **Batch 23, the public pages** and **batch 24, the admin pages.** They use the defines
  of this batch.
- Then `app/admin.py` and the other routes.

## Burndown and next

- **Done:** 10,214 of 16,471 lines of the original (62%). This batch adds 853 lines.
- **Next (batch 23):** the public pages, after your review of this stack.
- **Cost:** about $24 in 27 active minutes, with 16 subagents: $10.90 on Opus and $12.74
  on Sonnet (line `3-batch22` of `migration/cost-log.tsv`). I calculated it from the token
  counts of the transcripts, with the list prices and the price of a one-hour cache write.
