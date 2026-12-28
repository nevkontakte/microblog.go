# Translation, batch 16

Date: 2026-12-28. Prompt: `migration-kit/prompts/04-translation-kickoff.md`. Rulebook:
unchanged.

## What ran

- **Units:** the next three files of `migration/depmap/order.txt`. Each one is its own
  package. They are one batch because their Go code is shorter than 700 lines (rulebook
  §4, "Batches", rule 2).

  | File              | Python lines | Go lines | Test lines | `TODO(port)` | `BUG(port)` |
  | ----------------- | -----------: | -------: | ---------: | -----------: | ----------: |
  | `pagination.go`   |           12 |       59 |        119 |            0 |           1 |
  | `microformats.go` |           34 |       73 |        207 |            0 |           0 |
  | `mf2py.go`        |            — |      275 |        188 |            2 |           0 |
  | `lookup.go`       |           46 |      132 |        398 |            0 |           2 |

- **Pipeline** (`migration/translation/prompts/README.md`), all nine steps:
  1. The implementers, both reviewers, the fixer and the tests on Sonnet 5.6. The judge,
     the cleanup and the quality review on Opus 5.5. No file is on the protocol list of
     the model plan.
  2. My own review against `STYLE.md` and the original.
- **PRs:** a stack of four
  ([ADR 0070](../../../docs/adr/0070-split-a-batch-into-pull-requests-by-component.md)):
  `pagination`, `microformats`, `lookup`, and this report. Each package has its
  translation, cleanup and test commits. The `microformats` PR also makes
  `willnorris.com/go/microformats` a direct dependency in `go.mod`. The `lookup` PR
  exports `MentionRegex` from `internal/app` (see below).
- **Tests:** table tests of each package. The expected values that depend on Python come
  from probes of the original's Python environment: `dateutil` for the cursors, and
  `mf2py` 1.1.3 and `httpx` 0.23.0 for the microformats and the alternates. The tests of
  `microformats` and `lookup` get their documents from `internal/testserver`. The tests do
  not compare the parts of the parser output that are an open question (see below).
- **Checks:** `go vet ./...` and gofmt pass at each commit. CI runs `go test`. No test ran
  before the push: `go test` is denied in the loop.

## Reviews

- **Reviewers:** 17 findings from reviewer A and 11 from reviewer B. Many of them are the
  same finding. The judge confirmed 10 merged findings, and the fixer applied them:
  - `FetchAndParse` and `Lookup` parsed the HTML with scripting on. Then the content of a
    `<noscript>` element is text, but html5lib, the parser of `mf2py`, parses it as
    elements. Both now parse with scripting off.
  - `Lookup` did not check the error of the HTML parser. For a page with more than 512
    nested elements, `microformats.Parse` returns nil, and `Lookup` panicked. It now
    parses the document itself and returns the error.
  - `DecodeCursor` accepted an hour with one digit. It now accepts only the form that
    `EncodeCursor` writes, as the inventory row asks.
  - `lookup.go` had a copy of the mention regular expression of `source.go`. The rulebook
    (§4, "Names") exports a name that another package uses, so `internal/app` now exports
    `MentionRegex`, and `lookup.go` uses it.
  - Three error texts did not name the operation or its subject, or had the same text as
    another call (STYLE 1.3). A `BUG(port)` marker was missing for the `IndexError` of an
    empty `type` list. The status line of `lookup.go` had literal brackets. The example of
    a `TODO(port)` was wrong.
  - The differences of the parser output became one `TODO(port)` list in
    `microformats.go`. The compatibility layer (next section) replaced it.
- **Not confirmed:** six findings ask the port to make the parser output equal to that of
  `mf2py`. The judge did not confirm them because they need a decision of the owner. They
  are the subject of the next section.
- **Cleanup and quality review (Opus):** `FetchAndParse` no longer logs the error that it
  returns (STYLE 1.4). Its error for a 404 or a 410 names the status. A condition with
  `||` and `&&` has parentheses.
- **My review:** no other change.

## The output of `mf2py`

`willnorris.com/go/microformats`, the Go library that rulebook §1 names for `mf2py`, gives
an output that is different from that of `mf2py` 1.1.3. The two parsers follow different
versions of the microformats2 spec, and `mf2py` adds output that the spec does not have.
The application reads some of these parts, and stores the output in the database
(`webmention.source_microformats`).

In the review of #127, the owner chose a compatibility layer, and asked to give the parser
the base URL of the page.
[ADR 0073](../../../docs/adr/0073-reproduce-the-output-of-mf2py-on-the-go-microformats-parser.md)
records the decision and the cause of each difference:

- `microformats.Parse` (`mf2py.go`) changes the output of the library to the form of
  `mf2py` 1.1.3: a photo with an alt text is a string, each full `dt-*` date and time is
  normalized, and the result has `alternates`. A table test compares it with probes of
  `mf2py` 1.1.3. I wrote the layer in the review, so it did not go through the reviewers
  of the pipeline.
- `FetchAndParse` gives the parser the URL after the redirects. Then each URL is absolute.
  The original resolves relative URLs later with `make_abs`, which is wrong for a page in
  a directory, for `../`, for a protocol-relative URL and for `<base href>`.
- `lookup.go` reads `alternates` from `microformats.Parse`, as the original reads it from
  `mf2py`. This removes its `TODO(port)` about `<area>` elements.
- After parity, the port removes the layer and uses the output of the library, which
  follows the current spec, as the owner asked in the review of #127. A `TODO(port)` on
  `Parse` marks this. The rows that have the `mf2py` form then need a one-time conversion,
  or readers that accept both forms.
- A correction: the first version of this report said that `/photo.jpg` makes a wrong URL
  in `make_abs`. It does not: `make_abs` gives the same URL for `photo.jpg` and
  `/photo.jpg`.

**Rulebook and inventory amendment (queued):** rows 535, 600, 601, 604 and 645 of
`migration/inventory.tsv` expect the photo of an h-card as a dict. With ADR 0073 it is a
string. The rulebook row of `mf2py` in §1 can cite ADR 0073. Both amendments are for the
owner, between batches (kit rule 1).

## Decisions in the translation

- `FetchAndParse` returns the parser output as `map[string]any`, the JSON form of the
  output, because the original stores that form in the database.
- The HTML parser of Go has a limit of 512 nested elements. `mf2py` parses deeper pages,
  and fails only at about 1500 levels. A page between these two limits gives an error in
  the port.
- `DecodeCursor` is stricter than `dateutil.isoparse` of the original. It refuses a cursor
  with a zone, a comma before the fraction, 7 fraction digits, a date with no time, or a
  space in place of `T`. All cursors come from `EncodeCursor`, so only a cursor that a
  person writes by hand gets a different result. `DecodeCursor` accepts the year 0, which
  Python refuses. A bad cursor gives a 500 in both versions (`BUG(port)`).
- `Lookup` returns two results, an actor and an object, of which one is nil. The original
  returns `Actor | RemoteObject`, and the rulebook has no translation for a union. The
  owner chose two results in the review of #128. A rule for unions in rulebook §2 is a
  candidate amendment, between batches.
- `Lookup` does not use its database session, as in the original. The parameter stays for
  the one-to-one translation (ADR 0009).

## For later batches

- Three error texts in `internal/app` start with a capital letter and name no operation:
  `activitypub.go` lines 743 and 764, and `boxes.go` line 3000. The cleanup found them,
  but they are outside this batch.
- `migration/scripts/session_cost.py` counts a subagent in the phase of the first
  timestamp in its transcript. A subagent transcript now starts with a copy of the first
  events of the session, so the script puts all subagents of this session in an early
  phase. The subagent counts of lines `3-batch15-review` and `3-batch16` come from the
  creation times of the transcript files.

## Burndown and next

- **Done:** 33 of 58 units (57%).
- **Next (batch 17):** `app/webmentions.py`, the next file of
  `migration/depmap/order.txt`. It uses the output of `FetchAndParse`.
- **Cost:** $12.47 in 14 active minutes, $8.57 Opus and $3.90 Sonnet (line `3-batch16` of
  `migration/cost-log.tsv`). The review of batch 15 (the split into six PRs and the review
  changes) cost $9.93 in 36 active minutes (line `3-batch15-review`).
