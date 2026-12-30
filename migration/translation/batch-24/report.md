# Translation, batch 24

Date: 2026-12-30. Prompt: `migration-kit/prompts/04-translation-kickoff.md`. Rulebook: as
after batch 23.

## What ran

- **Units:** the six admin pages and the notifications of `app/templates` (368 lines).
  They go to `internal/templates/html` with the same names (379 lines, 2 `BUG(port)`, 2
  `TODO(port)`). Their data types are in the new file `internal/templates/admin_pages.go`
  (2 `BUG(port)`). With this batch, the port has all the templates of the original.

  | Pages of the original                              | Data                                          |
  | -------------------------------------------------- | --------------------------------------------- |
  | `admin_stream.html`, `admin_inbox.html`            | `AdminStreamPage`, `AdminInboxPage`           |
  | `admin_outbox.html`                                | `AdminOutboxPage`                             |
  | `admin_profile.html`, `admin_direct_messages.html` | `AdminProfilePage`, `AdminDirectMessagesPage` |
  | `admin_new.html`                                   | `AdminNewPage`                                |
  | `notifications.html`                               | `NotificationsPage`                           |

- **Design.** As in batch 23, each page uses the defines of batch 22. A field holds a
  value that the route gives to `render_template`. A method does only what a Go template
  cannot do as Jinja does.

- **Changes outside the templates.**

  - `Layout.ActorAction` and the notifications share the helper `actorActionAt`.
  - `app.NotificationType` has the method `Value`, the value of the member in the original
    (`"new_follower"`). `IsNotificationEnabled` uses it too.

- **Pipeline:** an implementer, two reviewers and the tests for each part on Sonnet 5.6,
  in parallel. I wrote the design, was the judge, applied the confirmed findings and did
  the clean-up and the review against `STYLE.md`, on Opus 5.5.

  1. **The stream, the inbox and the outbox.** 2 points, the same, confirmed (godoc).
  2. **The profile and the direct messages.** 4 points: 3 confirmed, 1 for you (below).
  3. **The form of a new post.** 8 points, all confirmed. `ContentWarning` and
     `Visibility` became strings, and a `TODO(port)` records the change that `new.js`
     needs.
  4. **The notifications.** 4 points, all confirmed. One changed the output: a
     notification without a type writes "Implement None", as in the original, and does not
     fail the page.

- **Tests.** One test commit for each part, in `admin_pages_test.go`. A probe program
  checked the expected strings. The expected markup comes from runs of the original
  templates with Jinja. `go test` is not allowed in this session, so CI runs the tests.

## Decisions

- **No ADR.** The batch follows ADR 0076, ADR 0079 and the decisions of batches 21 to 23.
- **The title of `admin_profile.html`.** The original puts its `block head` before its
  `extends`. So Jinja writes the `<title>` twice: once before `<!DOCTYPE HTML>`, and once
  in the head. The text before the doctype puts the browser in quirks mode. The port
  writes the title only in the head, as you decided in #170.
- **"See more" links.** `request.url._path` is not an attribute of the URL of Starlette
  0.19.1, so the original writes "" for it. The links of the inbox, the profile and the
  notifications are thus relative (`?cursor=…`), in the port too.
- **The author of a Webmention notification.** The original writes
  `facepile_item.actor_url`, which does not exist. So its link is `href=""`. The port
  writes the same, with a `BUG(port)`.
- **The emoji of `admin_new.html`** are text (ADR 0079). The original writes the emoji of
  the configuration as HTML. The port escapes them. A `TODO(port)` says that the port of
  `new.js` must insert the text of an emoji that has no image.
- **The fallback of `admin_inbox.html`** writes the type of an unknown activity, but not
  its object as Python writes a dict. The port has no such function (`TODO(port)`).

## For the routes

The routes are not translated yet. The godocs say what each page needs. The most important
points:

- An object must have its relations loaded. These are the actor of an inbox object, the
  attachments of an outbox object, and the object that a share or a like relates to. Else
  the page shows no box, without an error.
- `admin_bookmarks` and `admin_outbox` of the original do not load all of these. The route
  of the port must load them.

## Burndown and next

- **Done:** 10,943 of 16,471 lines of the original (66%). This batch adds 368 lines.
- **Next (batch 25):** the routes of `app/admin.py` (1,282 lines), in parts, after your
  review of this stack.
- **Cost:** about $19 in 12 active minutes, with 16 subagents: $6.96 on Opus and $11.67 on
  Sonnet (line `3-batch24` of `migration/cost-log.tsv`). I calculated it from the token
  counts of the transcripts, with the list prices and the price of a one-hour cache write.
