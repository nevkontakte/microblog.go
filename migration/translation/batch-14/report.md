# Translation, batch 14

Date: 2026-12-27. Prompt: `migration-kit/prompts/04-translation-kickoff.md`. Rulebook:
after this stack.

## What ran

- **Unit:** `app/boxes.py`, the first file of the second cycle (batch 12 report, item 3).
  It becomes one Go file, `internal/app/boxes.go`, as the batch 12 review decided.

  | PR  | Component                                   | Python lines | Go lines | Test lines | `BUG(port)` |
  | --- | ------------------------------------------- | -----------: | -------: | ---------: | ----------: |
  | 1   | Queries                                     |    about 610 |     1209 |        945 |           5 |
  | 2   | Follows, blocks, likes, announces and undos |    about 430 |      799 |        716 |          16 |
  | 3   | Posts                                       |    about 430 |      772 |        466 |          10 |
  | 4   | Received activities                         |   about 1250 |     1954 |        985 |           3 |

  The file has no `TODO(port)`. The queries PR also adds 138 lines to `models.go`: the
  scan functions of `InboxObject` and `OutboxObject` (rulebook §2, "Row structs").

- **Pipeline** (`migration/translation/prompts/README.md`), all nine steps, with one
  change for the size of the file:
  1. One implementer wrote the signatures, the doc comments and the types of all 61
     functions, with stub bodies. Then three implementers wrote the bodies, one third of
     the file each, at the same time. Many functions call functions that come later in the
     file, so the signatures came first.
  2. Each third had its own two reviewers, its own cleanup and its own quality review. One
     judge, one fixer, one second cleanup and one test writer worked on the whole file.
  3. Implementers, reviewer B, the fixer and the tests on Sonnet 5.6. Reviewer A, the
     judge, the cleanups and the quality review on Opus 5.5. `boxes` is on the protocol
     list of the model plan.
  4. My own review against `STYLE.md` and the original.
- **PRs:** a stack of five
  ([ADR 0070](../../../docs/adr/0070-split-a-batch-into-pull-requests-by-component.md)):
  the four components of the table, in the order of their dependencies, and this report.
  Each component has its translation, cleanup and test commits. The functions keep the
  order of the original, so each PR adds its functions between those of the earlier PRs.
- **Checks:** `go vet ./...` and gofmt pass at each commit. CI runs `go test`. No test ran
  before the push: `go test` is denied in the loop.

## Reviews

- **Reviewers:** 51 findings (A: 21, B: 30). The judge split the rows that held several
  sites, merged the duplicates and confirmed 23: 18 about error texts, 3 about behavior
  and 2 about the rulebook. The fixes that changed behavior:
  - `GetRepliesTree` returns an error for a reply cycle. A cycle in remote data made the
    recursion overflow the Go stack, which stops the whole process. Python gives one 500
    response for the request.
  - `RevertSideEffectForDeletedObject` and `prefetchActorOutbox` test whether `inReplyTo`
    is true, as the original does, and do not fail for an empty list or object.
  - An Update whose object ID is not a string returns an error (rulebook §3).
  - `processNoteObject` reads the tags with `Tags()`, which skips the tags that are not
    objects (ADR 0060).
- **Quality review (Opus):** 28 findings, 26 applied. The main change: 17 panics became
  errors, because each of those functions already returns an error (STYLE 1.2). The
  original raises an exception at each of those places. `AllocateOutboxID` uses the `uuid`
  package of the Go 1.27 standard library.
- **My review:** no other change to the code. I split one test table, `TestSendErrors`,
  into two tests, so that each send PR has the tests of its errors.

## Questions for the owner

1. **`PollDurationInMinutes`.** `SendCreateOptions.PollDurationInMinutes` was an `*int` of
   minutes. STYLE 6.1 asks for a `time.Duration`. **Decided in the review of #114:** it is
   now `PollDuration time.Duration`. Zero means none, as in the original. It is not an end
   time (`time.Time`), because `SendCreate` adds the duration to the time of the post, and
   the admin form gives a duration.
2. **A helper for the relations of an inbox object.** `GetInboxObjectByAPID` and
   `GetInboxDeleteForActivityObjectAPID` load the same three relations with the same 25
   lines. The original repeats one `joinedload` line, so the cleanup limits keep the
   repetition. **Decided in the review of #116:** do it now. `loadInboxObjectRelations` in
   `models.go`, next to `loadOutboxObjectAttachments`, now loads the three relations for
   both functions.
3. **Two defects of the original that have no inventory row.** The port keeps both, with
   `BUG(port)`. Rulebook §2 asks the owner about each:
   - `SendCreate` recounts the replies of a local replied object without the Webmention
     replies. The other places that count them include them. **Decided in the review of
     #114:** keep it until after parity.
   - `handleMoveActivity` tests a single `alsoKnownAs` string as a substring, so an old ID
     that is only a part of the alias passes. **Decided in the review of #115:** keep it
     until after parity.

## Known differences

- The reply cycle of `GetRepliesTree` gives an error, not a crash (above).
- An `Undo` of the only Like leaves `likes_count` at -1, as in the original (`BUG(port)`;
  the judge scenario `like__and_undo` records it).
- A few queries use an inner join where SQLAlchemy uses an outer join. Each foreign key
  there is `NOT NULL`, and the original never deletes the rows that they point to, so the
  results are the same.

## For later batches

- `NewOutgoingActivity` still panics: the next batch translates `outgoing_activities.py`.
  The tests of the paths that call it are in this batch, as the owner asked in the review
  of #113 (STYLE 7.15): 12 in PR 2, 6 in PR 3 and 5 in PR 4. Each starts with
  `t.Skip("TODO(port): runs when NewOutgoingActivity is translated (batch 15)")`. They
  never ran. The next batch removes the `t.Skip` lines and fixes the tests that fail.
- `SendMove` has no test. It writes `data/moved_to.dat` through `config.SetMovedTo`, to a
  path that only `config.Init` sets, in a package variable. A test would have to run
  `config.Init` in a temporary directory and restore 22 package variables of `config`, and
  it cannot restore that path (STYLE 7.11). The test can come after parity, when the
  configuration is a dependency (`migration/post-parity/config-as-dependency.md`).
- An inbox object that a handler reads must have `ActorRelation` loaded. The lookups of
  `boxes.go` load it. A new caller that makes an inbox object must set it.

## Burndown and next

- **Done:** 29 of 58 units (50%).
- **Next (batch 15):** `outgoing_activities.py`, which ends the second cycle.
- **Cost:** $36.08 in 54 active minutes, $25.06 Opus and $11.02 Sonnet (line `3-batch14`
  of `migration/cost-log.tsv`).
