# Translation, batch 15

Date: 2026-12-27. Prompt: `migration-kit/prompts/04-translation-kickoff.md`. Rulebook:
unchanged.

## What ran

- **Unit:** `app/outgoing_activities.py`, the second file of the second cycle. It becomes
  `internal/app/outgoing_activities.go`. With batch 14, the second cycle is complete.

  | File                     | Python lines | Go lines | Test lines | `TODO(port)` | `BUG(port)` |
  | ------------------------ | -----------: | -------: | ---------: | -----------: | ----------: |
  | `outgoing_activities.go` |          295 |      554 |        498 |            3 |           1 |
  | `ttlcache.go`            |            — |       89 |         86 |            0 |           0 |

  `ttlcache.go` is the port of `cachetools.TTLCache` (rulebook §1). The scan code of
  `OutgoingActivity` is in `models.go`, with that of the other models.

- **Pipeline** (`migration/translation/prompts/README.md`), all nine steps:
  1. The implementer, both reviewers, the fixer and the tests on Sonnet 5.6. The judge,
     the cleanup and the quality review on Opus 5.5. `outgoing_activities` is not on the
     protocol list of the model plan.
  2. My own review against `STYLE.md` and the original.
- **Tests:** the 7 tests of `tests/test_process_outgoing_activities.py`, and table tests
  of the retry plan, the LD signature of a public activity, the cache of signed payloads,
  and `TTLCache`. `testserver.Server` now keeps the body of each request, so that a test
  can read what an inbox got (rulebook §6: no local server in one package).
- **Batch 14 tests:** the 23 tests of `boxes.go` that queue a delivery no longer skip
  (STYLE 7.15). In their first run, `TestSaveToInboxMove` failed because of its own query:
  `ap_type` was ambiguous between `outbox` and `actor`. The test commit qualifies it as
  `outbox.ap_type`.
- **Checks:** `go vet ./...` and gofmt pass at each commit. CI runs `go test`. No test ran
  before the push: `go test` is denied in the loop.

## Reviews

- **Reviewers:** 3 findings, all from reviewer A. The judge confirmed all 3:
  - `parseRetryAfter` did not read a date with no zone, or with `UT` or `UTC`. The
    original reads these as UTC. A Python probe of `email.utils.parsedate_tz` confirmed
    it.
  - `parseRetryAfter` stopped the worker for a long value that is not an integer, such as
    `99999999999999999999x`. The original reads it as no date and retries with backoff.
  - The port of `TTLCache` was inside `ProcessNextOutgoingActivity`, with no test
    (rulebook §0 and §6). It is now `ttlcache.go`. A probe of `cachetools` 5.3 confirmed
    the expected values of its test.
- **Cleanup and quality review (Opus):** three functions return early. One finding: a
  `BUG(port)` comment moved next to the check that it explains.
- **My review:** the scan code of `OutgoingActivity` moved to `models.go` (STYLE 2.3). The
  error texts of `NewOutgoingActivity` keep the capital letter of the original, as other
  error texts copied from Python do.

## Decisions in the translation

- `NewOutgoingActivity` returns an error for wrong options. Three inventory rows say
  panic, but the declaration that the owner accepted in batch 12 returns an error.
- `ProcessNextOutgoingActivity` writes the row once, after the send. The original sets
  `tries` and `last_try` before the send, but SQLAlchemy writes them at the commit, after
  the send. One write after the send also keeps the SQLite write lock free during the HTTP
  request.
- A panic during the send is a failed send: the row gets the error and the stack, and a
  retry (rulebook §2, "A panic in a worker").

## Questions for the owner

1. **The name of `loop`.** `outgoing_activities.py` and `incoming_activities.py` both
   define `loop`, and both become functions of `internal/app`. The collision table of
   rulebook §4 has no row for them. **Proposal:** amend the table with
   `LoopOutgoingActivities` and `LoopIncomingActivities`. The code uses the first name
   now, with a `TODO(port)` until the rulebook decides.
2. **The judge's model.** The model plan has no row for the judge. It ran on Opus 5.5, the
   model of the reviewers of protocol files. **Proposal:** add the judge to the plan, on
   Opus 5.5.

## For later batches

- `InitOutgoingActivities` loads the key of the local actor, which the original loads at
  import. Nothing calls it yet. The `main` of `cmd/microblogpub` must call it after
  `config.Init`, as it calls `InitHTTPSig`.
- The other two `TODO(port)` lines mark global state of the original (`k` and
  `_LD_SIG_CACHE`), for a change after parity (STYLE 2.4).

## Burndown and next

- **Done:** 30 of 58 units (52%). The second cycle of `internal/app` is complete.
- **Next (batch 16):** `app/lookup.py`, the next file of `migration/depmap/order.txt`.
- **Cost:** $10.62 in 17 active minutes, $7.17 Opus and $3.45 Sonnet (line `3-batch15` of
  `migration/cost-log.tsv`). The review of batch 14 cost $21.96 in 81 active minutes (line
  `3-batch14-review`).
