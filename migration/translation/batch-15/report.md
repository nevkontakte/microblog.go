# Translation, batch 15

Date: 2026-12-27. Prompt: `migration-kit/prompts/04-translation-kickoff.md`. Rulebook:
unchanged.

## What ran

- **Unit:** `app/outgoing_activities.py`, the second file of the second cycle. It becomes
  `internal/app/outgoing_activities.go`. With batch 14, the second cycle is complete.

  | File                     | Python lines | Go lines | Test lines | `TODO(port)` | `BUG(port)` |
  | ------------------------ | -----------: | -------: | ---------: | -----------: | ----------: |
  | `outgoing_activities.go` |          295 |      554 |        498 |            2 |           0 |
  | `ttlcache.go`            |            — |       89 |         86 |            0 |           0 |

  `ttlcache.go` is the port of `cachetools.TTLCache` (rulebook §1). The scan code of
  `OutgoingActivity` is in `models.go`, with that of the other models.

- **Pipeline** (`migration/translation/prompts/README.md`), all nine steps:
  1. The implementer, both reviewers, the fixer and the tests on Sonnet 5.6. The judge,
     the cleanup and the quality review on Opus 5.5. `outgoing_activities` is not on the
     protocol list of the model plan.
  2. My own review against `STYLE.md` and the original.
- **PRs:** a stack of six
  ([ADR 0070](../../../docs/adr/0070-split-a-batch-into-pull-requests-by-component.md)),
  as the owner asked in the review of #118: `TTLCache`, the queue (`NewOutgoingActivity`),
  the retry plan, the delivery, the worker, and this report. Each component has its
  translation, cleanup and test commits. The functions keep the order of the original.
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
- `outgoing_activities.py` and `incoming_activities.py` both define `loop`, and both go to
  `internal/app`. The rulebook now names them `LoopOutgoingActivities` and
  `LoopIncomingActivities` in its collision table (§4), as the owner agreed in the review
  of #124. The first commit of #123 makes this amendment.
- The review judge (step 3 of the pipeline, `judge.md`) runs on Opus 5.5 for all files.
  The model plan had no row for it: until batch 14 it ran on the model of the reviewers.
  The owner chose Opus 5.5 in the review of #124, and the model plan
  (`migration/00-feasibility-report.md`) now has the row.
- `parseRetryAfter` clips a wait longer than 3 days to 3 days, as the owner asked in the
  review of #121. The original adds any wait, and a time after the year 9999 stops its
  worker. This removes the `BUG(port)` of the file.

## For later batches

- `InitOutgoingActivities` loads the key of the local actor, which the original loads at
  import. Nothing calls it yet. The `main` of `cmd/microblogpub` must call it after
  `config.Init`, as it calls `InitHTTPSig`.
- The worker PR has no test. `isLocalActorUpdated` writes `data/local_actor_hash.dat`
  under `config.RootDir`, a package variable that only `config.Init` sets. This is the
  reason why `SendMove` has no test (batch 14 report), and the test can come at the same
  time, after parity.
- The two `TODO(port)` lines mark global state of the original (`k` and `_LD_SIG_CACHE`),
  for a change after parity (STYLE 2.4).

## Burndown and next

- **Done:** 30 of 58 units (52%). The second cycle of `internal/app` is complete.
- **Next (batch 16):** `app/lookup.py`, the next file of `migration/depmap/order.txt`.
- **Cost:** $10.62 in 17 active minutes, $7.17 Opus and $3.45 Sonnet (line `3-batch15` of
  `migration/cost-log.tsv`). The review of batch 14 cost $21.96 in 81 active minutes (line
  `3-batch14-review`).
