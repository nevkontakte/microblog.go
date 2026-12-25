# Translation, batch 11

Date: 2026-12-25. Prompt: `migration-kit/prompts/04-translation-kickoff.md`. Rulebook:
after #89.

## What ran

- **Unit:** `app/source.py` (218 lines of Python) to `internal/app/source.go`, the last
  file of the first cycle of `internal/app` (rulebook §4). The original has no tests for
  this file.

  | Unit                     | Go lines | Test lines | `TODO(port)` | `BUG(port)` |
  | ------------------------ | -------: | ---------: | -----------: | ----------: |
  | `internal/app/source.go` |      467 |        396 |            0 |           0 |

- **Pipeline** (`migration/translation/prompts/README.md`), all nine steps:
  1. An implementer, two reviewers, the judge and a fixer on Sonnet 5.6, as the model plan
     asks for `source`.
  2. A cleanup, a quality review and a second cleanup with its findings, on Opus 5.5.
  3. Unit tests, on Sonnet 5.6.
  4. My own review against `STYLE.md` and the original.
- **PRs:** a stack of three: the translation and the cleanup (#93), the tests (#94), and
  this report.
- **Checks:** `go vet ./...`, `go build ./...` and gofmt pass at each commit. CI runs
  `go test`.

## Design

- The tokens of mistletoe's `CustomRenderer` are a goldmark extension on the converter of
  `internal/markdown`. The new `markdown.New` gives that converter with more extensions.
- goldmark's Linkify extension finds the URLs with the pattern of `_URL_REGEX`
  ([ADR 0063](../../../docs/adr/0063-find-urls-with-the-linkify-extension-of-goldmark.md)).
  The first version read the pattern by hand and copied the precedence of mistletoe in
  about 300 lines. The owner found that too complex in the review of #93.
- Mentions and hashtags have one small inline parser each. As Linkify, they find no token
  in the text of a link or of an image.

## Reviews

- **Sonnet reviewers:** 12 findings. The judge merged 3 duplicates, confirmed 7 and
  rejected 2. Three of them changed the HTML:
  - A URL no longer takes the closing `_` or `~~` of emphasis, as in
    `~~see http://a.com~~`.
  - When a hashtag or a mention replaces a URL, the tokens wholly inside the URL stay
    text.
  - A `<...>` autolink in the alternative text of an image keeps its text.
- The other four: a `TODO(port)` with a false example, a `TODO(port)` that the rulebook
  decides (the failure for a token in alternative text is now a `BUG(port)`), the render
  methods are exported as in the original, and an error context that repeated the text of
  its cause.
- **Quality review (Opus):** 7 findings. 4 applied (comments and godocs). Not applied: a
  signature change, a change that does not compile, and a change outside the file.
- **My review:** no change. Four questions for the owner were on the lines of #93.
- **Owner review of #93:**

  - Linkify replaces the URL matcher, the delimiter logic and the step for alternative
    text (ADR 0063). So `Hashtagify` cannot fail, and keeps its declared signature.
  - The port keeps the escaping of the URL and the handle of a mentioned actor.
  - The port changes five details of the output, one ADR each:

    - It escapes the code of a code block (ADR 0064).
    - Autolinks use goldmark's renderer, so an email autolink gets `mailto:` (ADR 0065).
    - The final dot after a mention stays text (ADR 0066).
    - `Markdownify` returns the mentioned actors sorted by ID (ADR 0067).
    - `Hashtagify` calls `Markdownify` (ADR 0068).

    The three `BUG(port)` markers for the defects are gone.

  - The actor query gets one helper in a separate PR of this batch.

## Known differences

- ADR 0063 lists the differences of Linkify from mistletoe. All occur in uncommon input,
  for example a URL that ends with `_`. ADRs 0064 to 0068 record the five details that the
  port changes.
- The other differences are those of ADR 0041, for example strikethrough that follows
  goldmark's flanking rules.

## Burndown and next

- **Done:** 23 of 58 units (40%). The first cycle of `internal/app` is complete.
- **Next (batch 12):** the second cycle, `boxes` and `outgoing_activities`. Rulebook §4
  asks for a declaration of `outgoing_activities.new_outgoing_activity` before the cycle,
  and the owner reviews it at that gate.
- **Cost:** $63.99 in 182 active minutes, in two lines of `migration/cost-log.tsv`:
  - `3-batch11`, the translation up to the gate: $22.49 in 76 minutes, $18.27 Opus and
    $4.22 Sonnet.
  - `3-batch11-review`, the review of #93 to #97: $41.50 in 106 minutes, all Opus. It
    includes Linkify, the five changed details and the actor helper.
