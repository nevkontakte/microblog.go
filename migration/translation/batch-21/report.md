# Translation, batch 21

Date: 2026-12-29. Prompt: `migration-kit/prompts/04-translation-kickoff.md`. Rulebook:
after #151 (ADR 0081).

## What ran

- **Units:** the frame of the pages, as the report of batch 20 proposed:

  | Source                                       | Target                                 | Source lines | Target lines | `BUG(port)` |
  | -------------------------------------------- | -------------------------------------- | -----------: | -----------: | ----------: |
  | `app/scss/main.scss`                         | `internal/static/css/main.css`         |          571 |          629 |           0 |
  | `app/templates/layout.html`                  | `internal/templates/html/layout.html`  |           60 |           74 |           0 |
  | `app/templates/header.html`                  | `internal/templates/html/header.html`  |           62 |           59 |           0 |
  | `app/templates/error.html`                   | `internal/templates/html/error.html`   |           12 |           15 |           1 |
  | `app/templates/redirect.html`                | `.../redirect.html`                    |           15 |           16 |           0 |
  | `app/templates/redirect_to_remote_instance…` | `.../redirect_to_remote_instance.html` |           15 |           16 |           0 |
  | `app/templates/login.html`                   | `internal/templates/html/login.html`   |           21 |           23 |           0 |

  The Go code of the pages is in `internal/templates`. It has the methods of `Layout` for
  the URLs and the links, and `Embedded`. The data types of the pages are in `pages.go`
  (79 lines, 1 `BUG(port)`). No unit has a `TODO(port)`.

- **Homes:**

  - **The route table** (ADR 0081, #151). The templates make URLs from route names. The
    table cannot be in `internal/web`, which imports `internal/templates`. A script read
    the 72 routes of the original from their decorators into `internal/route`.
    `route.Path` is `url_path_for`, and `route.URL` is `request.url_for`, with one
    `TODO(port)` for the scheme of ProxyHeaders.
  - **The static files** (ADR 0082, #152). `internal/static` embeds them, with the paths
    of `app/static`. `config.CSSHash` now reads the embedded CSS.

- **Pipeline:** for each unit, an implementer, two reviewers and the tests on Sonnet 5.6.
  A fixer on Sonnet applied the findings of the pages, and I applied the one of the
  layout. I was the judge and did the clean-up and the review against `STYLE.md`, on Opus
  5.5. I gave the implementers the design of each part, so that the design stayed a
  decision of the largest model.

  1. **The stylesheet.** The reviewers found nothing. I checked the mixin, the `&`
     selectors and the order of the rules again. The automatic permission check blocked
     `npx sass`, so I did not compare the CSS with the output of the Sass compiler.
  2. **`layout.html` and `header.html`.** Both reviewers found that the port wrote
     `value=""` for an actor without an icon, and the original writes `value="None"`. In
     the review of #153, you decided that the port writes no `u-photo` then.
  3. **The four pages.** The reviewers found ten points, and I confirmed all of them. The
     largest: html/template percent-encodes an href, so the redirect link of an IndieAuth
     native app got other bytes. `RedirectPage.Link` now writes the link with
     `html.Render`, which only escapes HTML, as Jinja does. Four godocs were not true, and
     the tests did not show the bytes of the link.

- **PRs:** a stack of five, by component (ADR 0070): the route table (#151), the
  stylesheet (#152), `layout.html` and `header.html` (#153), the four pages (#154) and
  this report.

- **Tests:** the tests render each part and each page from the embedded files, and look
  for the fragments that the original writes. White space is not part of the contract.
  `go test` is not allowed in this session, so a probe program checked each expected
  fragment against the output of the port. CI runs the tests.

## Decisions

You reviewed these in #155:

- **ADR 0081, the route table in its own package** (#151). You approved it.
  `Server.urlFor` is gone. Starlette 0.19.1 does not quote a path parameter, and the port
  quotes it, as the rulebook says. The original only gives hex IDs, so the URLs are the
  same.
- **ADR 0082, the static files in `internal/static`** (#152). You approved it. A file that
  a build task of the original makes, as `css/main.css`, is in the repository in the port.
  The batch that ports the route `/static` adds the scripts, the images and the Twemoji
  images.
- **A `javascript:` URL on the redirect page** (#154, line comment). The original links
  it. You decided to fix it after parity. Its `BUG(port)` marker stays.
- **An empty custom footer** (#153). You asked me to remove the special test from the
  template. `Layout.CustomFooter` is now `template.HTML`, and an empty value means that
  there is no footer, as in the original.

## Plan of the next batches

The plan of batch 20 stays:

- **Batch 22, the macros:** `utils.html` (853 lines, 37 macros). This batch selects the
  form of each macro (ADR 0076, item 6). It is split into PRs by group of macros.
- **Batch 23, the public pages** and **batch 24, the admin pages.**
- Then `app/admin.py` and the other routes.

## Burndown and next

- **Done:** 9,361 of 16,471 lines of the original (57%). This batch adds 756 lines: the
  stylesheet (571) and six templates (185).
- **Next (batch 22):** `utils.html`, after your review of this stack.
- **Cost:** about $80 in 249 active minutes, with 11 subagents: $76.35 on Opus and $3.97
  on Sonnet (line `3-batch21` of `migration/cost-log.tsv`). I calculated it with
  `migration/scripts/session_cost.py`. The window starts at the gate of batch 20
  (2026-12-28 16:38 UTC), so it also includes the work between the two batches.
