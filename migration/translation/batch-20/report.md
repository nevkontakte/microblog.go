# Translation, batch 20

Date: 2026-12-28. Prompt: `migration-kit/prompts/04-translation-kickoff.md`. Rulebook:
after #136 (ADR 0076).

## What ran

- **Unit:** `app/templates.py`, and the part of html2text that it uses and that rulebook
  §1 says to write by hand. The library port is its own package (ADR 0078):

  | File                     | Python lines | Go lines | Test lines | `TODO(port)` | `BUG(port)` |
  | ------------------------ | -----------: | -------: | ---------: | -----------: | ----------: |
  | `html2text/html2text.go` |            — |      541 |        120 |            0 |           0 |
  | `templates/templates.go` |          439 |      731 |        641 |            2 |           4 |

  The batch also ported `emoji.replace_emoji` to `internal/unicodeemoji`, with a table of
  4,710 lines. Your review of #138 removed it (ADR 0079).

- **Libraries:**

  - **html2text.** You chose in the session to port only the subset that
    `app/templates.py` reaches: links and images ignored, all other options at their
    defaults. After your review, the port follows ADR 0077: it gives the text of the
    original for the HTML of our Markdown renderer, which is the only input of the
    templates, and it is simple Go for other HTML. It parses with the HTML parser of
    `golang.org/x/net/html`. I rendered 5,000 random Markdown posts with the renderer of
    the application. Without character references and hyphenated words, all 5,000 gave the
    same text as html2text 2020.1.16. With them, the differences are the two that the
    package comment names: the original splits a text at each reference, and it can wrap
    after the hyphen of a word.
  - **emoji.** Not used. A Unicode emoji stays a character, also in local content (ADR
    0079).
  - **bleach** becomes bluemonday (rulebook §1). Before the policy runs, the templates
    parse the HTML and render it again, as bleach does, so that each element is closed.
    bluemonday checks the URLs. You accepted the other differences in the review of #144,
    so the port by hand in `internal/bleach` is gone. The other output is the same
    document in another form: `<br/>`, another order of attributes, and quotes in text as
    references.
  - **humanize.** `naturaltime` becomes `humanize.RelTime` of go-humanize. Its words are
    different ("1 minute ago", weeks, no months after one year). You accepted this in the
    review of #145, so the port by hand in `internal/humanize` is gone.

- **Design (ADR 0076).** The filters are functions that `Funcs` registers under their
  Jinja names, with `safe`. The globals and the shared context of `render_template` are
  the fields of `Layout`, the data type that each page embeds. `render_template` becomes
  `NewLayout` and `Templates.RenderTemplate`. `visibility_enum` and `actor_types` are not
  fields: the two page types that read them do these tests as methods.

- **Pipeline** (`migration/translation/prompts/README.md`), all nine steps, for each of
  the three files:

  1. The implementers, the reviewers, the fixers and the tests on Sonnet 5.6. The judges,
     the cleanups and the quality reviews on Opus 5.5, except one judge (deviation D5).
  2. The reviewers gave 4 findings on emoji, 12 on html2text and 13 on `templates.go`. The
     judges confirmed 2, 8 and 8. Each judge marked the missing test file as cross-file.
     The test step wrote those files.
  3. Each quality review gave few findings: 2 on html2text, none on emoji and 1 on
     `templates.go`. The last one found that the URL check did not port `_checknetloc` of
     bleach. That check is gone now, because bluemonday checks the URLs.
  4. My own review against `STYLE.md`. I wrapped the lines over 100 columns. I removed two
     test cases that took the same path as another (rule 7.13). I moved the table of
     `naturaltime` to a white-box test with a fixed time, because some cases depended on
     how long the test takes (rule 7.7).

- **PRs:** a stack of six, by component
  ([ADR 0070](../../../docs/adr/0070-split-a-batch-into-pull-requests-by-component.md)).
  You asked for parts of 500 to 700 lines, so `templates.go` and its library port are
  three PRs:

  1. html2text (#137).
  2. The emoji decision, ADR 0079 (#143). The port of emoji (#138) is closed.
  3. The layout and the filters of `templates.go` (#146). The ports of bleach (#144) and
     humanize (#145) are closed.
  4. The HTML filters of `templates.go` (#139).
  5. This report (#140).
  6. The templates and the stylesheet in the manifest (#148).

- **Tests:** the expected values of html2text come from runs of html2text 2020.1.16, and
  those of the HTML filters from bleach 5.0.1. A comment names each case where bluemonday
  gives a different document. The tests of `templates.go` call each function through a
  template, as a page does. So they also check the types of the arguments. The review
  found two functions that a page could not call: `clean_html` with a string, and
  `pluralize` with an `int64` count. CI runs the tests.

## Decisions

You decided these in the review of #137:

- **html2text stays a port of 2020.1.16.** You compared it with `jaytaylor/html2text` and
  `JohannesKaufmann/html-to-markdown`. The first breaks mentions and hashtags. The second
  leaves `&lt;` and `&gt;` in the text. html2text 2025.4.15 differs from 2020.1.16 only in
  white space.
- **No shared state.** The original uses one converter for all pages, so one post can
  change the text of other pages. The port starts clean on each call.
- **html2text for the HTML of the renderer** (ADR 0077). The port gives the text of the
  original for the HTML of our Markdown renderer, and it is simple Go for other HTML. It
  went from 912 to 539 lines. You decide such a case for each port, in its review.

- **A notice in each port** (ADR 0078). Each port of a library is its own package, with a
  `NOTICE` file that keeps the copyright and the license text of the original. Each port
  is AGPL-3.0, except `internal/html2text`, which stays GPL-3.0 as html2text is. One fixed
  sentence states that we changed the code, so no log of changes is necessary.

You decided this in the review of #138:

- **Unicode emoji stay characters** (ADR 0079). The original replaces each Unicode emoji
  of local content with a Twemoji image. The port does not. An owner who wants one look
  can use an emoji font. This removes the emoji table, its notices and the download of
  Twemoji. The judge scenario `emoji_note_with_emoji` now checks for the emoji, which the
  page of the original also contains, in the `alt` of the image.

You decided these in the reviews of #139, #144, #145 and #146:

- **bluemonday checks the URLs.** It also removes the content of a script, and it refuses
  each URL that `url.Parse` refuses. bleach keeps both. The parse of the HTML stays, so
  that an unclosed element of a post cannot change the rest of the page.
- **go-humanize for `timeago`.** Its words are different from those of `naturaltime`.
- **The dates of an Event** (a `TODO(port)` of the inventory). The port reads the
  `xsd:dateTime` form of ActivityStreams, and also a date only.
- **The port fixes the XSS of custom emoji now** (ADR 0080). The original puts the name of
  a custom emoji of a remote server into the page without escapes. The port replaces a
  name only in text, and `html.Render` escapes the image.
- **The class `chroma` on `pre`.** The original does not allow it. Chroma puts it there
  (ADR 0043), so without it highlighted code loses its CSS.
- **One policy for local and remote content, after parity.** A `TODO(port)` records it.
  The attributes that only a local note keeps give no real benefit.

Known differences that need no decision: a request with two `session` cookies uses the
last one, as Starlette does. A page is sent chunked, with no `Content-Length`. The
rulebook asks for `Content-Length` on static files only.

## Deviation

- **D5.** The model plan sets the review judge on Opus. The first judge of `templates.go`
  ran on Sonnet. A second judge on Opus then ruled on the same findings, in a separate
  context. It gave the same verdicts: 8 confirmed and 1 not confirmed. The code needed no
  change. The entry is in the deviation log of the rulebook.

## Plan of the next batches

The templates of the original are 1,767 lines in 24 files. `utils.html` alone has 853
lines and 37 macros. I propose four batches:

- **Batch 21, the frame:** `layout.html`, `header.html` and the four smallest pages that
  need only them: `error.html`, `redirect.html`, `redirect_to_remote_instance.html` and
  `login.html` (about 190 lines). It shows the design of ADR 0076 from end to end: the
  embedded files, the data types, `RenderTemplate`.
- **Batch 22, the macros:** `utils.html`. This batch selects the form of each macro: a
  `{{define}}` or a function that returns `template.HTML` (ADR 0076, item 6). It can be
  split into PRs by group of macros.
- **Batch 23, the public pages:** `index.html`, `object.html`, `articles.html`,
  `custom_page.html`, `followers.html`, `following.html`, `remote_follow.html`,
  `remote_interact.html`, `lookup.html` and `indieauth_flow.html` (about 360 lines).
- **Batch 24, the admin pages:** the eight `admin_*.html` files and `notifications.html`
  (about 420 lines).
- Then `app/admin.py` and the other routes.

The plan of the batches does not yet include the stylesheet. ADR 0011 makes the 571 lines
of `app/scss/main.scss` into plain CSS during the template work. I propose to do this in
batch 21, because `layout.html` loads it.

## Burndown and next

- **Done:** 8,605 of 16,471 lines of the original (52%). From this batch on, the reports
  count lines, as you asked in the review of #140. The total includes the 24 templates
  (1,767 lines) and `app/scss/main.scss` (571 lines), which #148 adds to the manifest. The
  count of units was 40 of 58 (69%). That count was too high, because the manifest listed
  only Python modules, and the 18 units that remain are the largest.
- **Next (batch 21):** the frame of the templates, after your review of this stack.
- **Cost:** $25.89 in 53 active minutes, with 19 subagents: $17.88 on Opus and $8.01 on
  Sonnet (line `3-batch20` of `migration/cost-log.tsv`).
