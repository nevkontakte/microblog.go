# Translation, batch 7

Date: 2026-12-20. Prompt: `migration-kit/prompts/04-translation-kickoff.md`. Rulebook:
after #74.

## What ran

- **Unit:** `app/ap_object.py` (349 lines of Python) to `internal/app/ap_object.go`, the
  second file of the first cycle of `internal/app` (rulebook §4).

  | Unit                        | Go lines | Test lines | `TODO(port)` | `BUG(port)` |
  | --------------------------- | -------: | ---------: | -----------: | ----------: |
  | `internal/app/ap_object.go` |      952 |        969 |            0 |           8 |

  The file also has 1 `PERF(port)` marker: Python caches each `cached_property`, and the
  port computes the value again at each call.

- **Design:** ADR 0058. The interface `BaseObject` has a method for each property of the
  base class `Object`. The embedded type `ObjectData` has the properties that only read
  the object. `RemoteObject` embeds it now, and the models embed it in a later batch. This
  is the same design as ADR 0057 for the actors.
- **Pipeline** (`migration/translation/prompts/README.md`):

  1. An implementer, two reviewers, a judge and a fixer, on Sonnet 5.5.
  2. A cleanup, a quality review and a second cleanup with its findings, on Opus 5.5.
  3. Unit tests, on Sonnet 5.5.
  4. My own review against `STYLE.md` and the original.

- **PRs:** a stack of four, each a part of the file with its translation, cleanup and test
  commits:
  1. ADR 0058, the interface, and the base properties (type, ID, dates, text, replies,
     polls).
  2. The media properties: inlined images, attachments, URL, and the type `Attachment`.
  3. `RemoteObject`.
  4. This report.
- **Checks:** `go vet ./internal/...`, `go build ./...` and gofmt pass at each commit. CI
  runs `go test`. No test ran before the PR, because `go test` is denied in the session.

## Reviews

- **Fidelity review:** the reviewers sent 12 findings. The judge confirmed 9, which make 6
  changes:
  - `Sensitive` returned an error for `"sensitive": null`. Python reads it as false, so a
    page with such an object gave a 500. It now returns false.
  - `Mimetype` cut the parameters of each media type. Python keeps them. Only the type
    that Go guesses from the extension gets the cut, because Go adds `; charset=utf-8` and
    Python adds nothing.
  - The HTML parser ran with scripting enabled, so it did not find an image inside
    `<noscript>`. html5lib runs with scripting disabled. The port now does the same.
  - `PollItems` has a `BUG(port)` marker: the spec allows a link as a poll item. The
    voters count reads `votersCount` before it converts the items, in the order of the
    original.
  - The godoc of `ObjectData` listed `IsFromDB` as a method that it does not have.
  - `URL` returned the error of `APID` with no context.
- **Not confirmed:** `ParseAttachment` does not convert types as pydantic does (for
  example the string `"640"` for a width). The judge applied rulebook §3: a value whose
  type the spec prohibits gives an error. ADR 0040 made the same choice for the
  configuration.
- **Quality review:** 6 findings, all on style. The second cleanup applied all 6. One is a
  helper, `optionalString`, for the read of an optional `mediaType` with a type check. Go
  needs the type assertion, and the original has only `.get`, so the helper is within the
  limits of the cleanup. The reviewer found no change of behavior.
- **My review:**
  - One error text now says "parse the content of the object as HTML".
  - The `BUG(port)` comment on a `url` item without `mediaType` now says why it is a
    defect: the spec makes `mediaType` optional.
  - The tests use `new(value)` (Go 1.26) in place of a `ptr` helper (`STYLE.md`, rule
    5.1). `internal/config` and `internal/database` still have their own `ptr` helper.

## Differences from the inventory rows

- Rows 142, 143, 145 and 147 give `Summary`, `Name`, `InReplyTo` and `PollItems` no error
  result. The port returns an error when the value has a type that the spec prohibits
  (rulebook §3, from the review of #74). `APType` and `APID` also return an error. The
  models return their columns with a nil error. In the review of #75 you agreed, and the
  four rows now say so.
- Row 153 gives the error text `Invalid actor %s`. The cleanup gave it the context of
  `STYLE.md`, rule 1.3.

## Tests

- The tests cover each property of `ObjectData`, `Attachment.Mimetype`, `NewRemoteObject`
  and the methods of `RemoteObject`.
- `RemoteObjectFromRawObject`, and `IsInReplyToFromInbox` for a reply to a remote object,
  are not tested. They read `LocalActor`, and the declarations of `actor.go` still panic.
  Their tests come with the batch of `actor.py`.

## Decisions

1. **`inReplyTo` that is not a string** (decided in #75). The spec allows an object or a
   link. The original fails later, at `startswith`. The port fails at the call. A
   `BUG(port)` marker replaces the `TODO(port)`, for a correction after parity, as for the
   other properties that the spec allows to be a link. Row 145 now says so.
2. **An actor that does not match** (decided in #77). Row 155 asked for a panic.
   `RemoteObjectFromRawObject` now returns an error: the object comes from the network, so
   a mismatch is invalid input. `STYLE.md`, rule 1.2, now gives your guidance on errors
   and panics. Row 155 now says so.

3. **A poll vote** (decided in #75). `IsLocalReply` hides a reply without content as a
   vote, and the vote handler tests the `name`. A `BUG(port)` marker and
   `migration/post-parity/poll-votes.md` plan the test of Mastodon after parity.

## Burndown and next

- **Done:** 19 of 58 units (33%).
- **Next (batch 8):** the next file of the cycle in rulebook §4, `app/models.py`, with the
  round-trip test of `ap_actor` from the review of #73.
- **Cost:** $17.65 in 75 active minutes (line `3-batch07` of `migration/cost-log.tsv`):
  $14.94 Opus, $2.72 Sonnet.
