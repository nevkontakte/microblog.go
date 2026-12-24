# Translation, batch 9

Date: 2026-12-24. Prompt: `migration-kit/prompts/04-translation-kickoff.md`. Rulebook:
after #83.

## What ran

- **Unit:** `app/actor.py` (455 lines of Python) to `internal/app/actor.go`, the fourth
  file of the first cycle of `internal/app` (rulebook §4).

  | Unit                    | Go lines | Test lines | `TODO(port)` | `BUG(port)` |
  | ----------------------- | -------: | ---------: | -----------: | ----------: |
  | `internal/app/actor.go` |     1053 |        893 |            5 |          17 |

- **Pipeline** (`migration/translation/prompts/README.md`), all nine steps:

  1. An implementer, two reviewers, a judge and a fixer, on Sonnet 5.6.
  2. A cleanup, a quality review and a second cleanup with its findings, on Opus 5.5.
  3. Unit tests, on Sonnet 5.6.
  4. My own review against `STYLE.md` and the original.

- **PRs:** a stack of three: the translation and the cleanup, the tests, and this report.
- **Checks:** `go vet ./internal/...`, `go build ./...` and gofmt pass at each commit. CI
  runs `go test`. No test ran before the PR, because `go test` is denied in the session.

## Reviews

- **Sonnet reviewers:** 6 findings. The judge confirmed 4. In 3 of them, `ActorHash`
  accepted a value for which `_actor_hash` raises an error: a truthy value that is not a
  string, a `url` that is missing when `id` is not a string, and an attachment that is not
  an object. The original then keeps the cached actor when a refresh fails. The fourth
  finding is a `BUG(port)` marker for a `type` that is a list. The judge did not confirm
  B1: a `preferredUsername` that is not a string. I put a question on that line for the
  owner (below).
- **Quality review (Opus):** 3 findings, all applied. Two comments, and one difference in
  a cancelled WebFinger lookup that does not matter, because the original calls a
  synchronous `httpx.get`.
- **My review:** 2 changes.
  - `ActorHash` returns an error for a saved actor without a handle. `Handle()` panics
    there, and the original raises an error, which `fetch_actor` catches.
  - A comment says that the port always tries HTTPS first. The original iterates over a
    set, so its order changes from one process to the next.
- **Inventory row 26** asked for a hand-written `urlparse`. The rulebook rule for
  `urlparse(u).hostname` (ADR 0030) decides this case, so the row now says so.

## Tests

- 18 test functions. They include the port of `tests/test_actor.py` and the test of
  `RemoteObjectFromRawObject` that batch 7 could not write.
- Each test that looks up a handle starts a `testserver.Proxy`, because `handleOf` sends
  its requests to ports 80 and 443. Each test that reads the database uses `testdb.Open`,
  with the full schema of the original (ADR 0061).
- 4 tests skip until the batch of `app/httpsig.py`, because each fetch signs its request.
  They skip through one helper, `setHTTPSig`.

## Owner review of #85

- **Errors of the getters.** The getters of an actor that read a required key return an
  error, as the getters of `ObjectData` do (rulebook §2, `KeyError`): `URL`,
  `PreferredUsername`, `DisplayName`, `InboxURL`, `OutboxURL`, `SharedInboxURL`,
  `PublicKeyAsPEM` and `PublicKeyID`. The original fails when it reads the value, and so
  does the port. A method of a Go template can return an error, so the templates can call
  these getters and fail with the same 500.
- **The ID of a remote actor.** `NewRemoteActor` reads the ID, so `APID` cannot fail. The
  original reads the ID first in `_handle` for each remote actor. Only the local actor has
  a given handle, and the server makes its ID.
- **`InitActor`** is now `InitLocalActor`.
- **`preferredUsername` that is not a string.** The port refuses it. A comment records the
  difference.
- **Two defects of the WebFinger lookup** stay until parity, with `BUG(port)` markers: the
  URLs are not checked (SSRF), and the subject is not verified. A `TODO(port)` asks to use
  `webfinger.Webfinger` after parity, which corrects both.
- **Tags and attachments that are not objects.** The `Tags` and `Attachments` of an actor
  and of an object skip such an item and log a warning (ADR 0060). One function,
  `objectItems`, reads these lists, and `ActorHash` uses `Attachments`. For a tag, the
  original fails with a 500 when `clean_html` reads the custom emoji.
- **Post-parity markers.** A `BUG(port)` for the insert of an actor whose ID is already
  saved (`boxes.py:929-931` can hit it). A `TODO(port)` to read a `url` that is a Link
  object or a list, and one to move the handle lookup into the package `webfinger`.

## Owner review of #86

- **Fixtures.** `testserver.NewProxy` replaces the fake proxy of `TestMain`. It sets the
  proxy variables for one test with `t.Setenv`. `httpclient.NewClient` now reads the
  variables when it makes a client, as httpx does. The package `testdb` replaces the table
  definitions of the tests (ADR 0061).
- **Fewer tests.** The tests of getters that only read a key, and the cases that take the
  same path as another case, are removed: 26 test functions and 1216 lines before, 18 and
  893 after. The fixtures have descriptive names in place of `toto`, the placeholder of
  the original.
- **Style.** STYLE.md rules 7.11 to 7.14 record the guidance of this review.

The test writer also found two other defects of the original. No marker records them:

- `fetch_actor` can return a deleted actor without an error, when the ID of the fetched
  object differs from the requested ID.
- `_actor_hash` does not include `type`, so a change of the type alone is never saved.

## Burndown and next

- **Done:** 21 of 58 units (36%).
- **Next (batch 10):** the next file of the cycle in rulebook §4, `app/httpsig.py`. Its
  batch removes the skip from the 4 fetch tests of this batch.
- **Cost:** $36.01 in 116 active minutes (line `3-batch09` of `migration/cost-log.tsv`):
  $32.58 Opus and $3.43 Sonnet. The phase starts at the gate of batch 8, so it also
  includes the review of #81 and #82: the `Duration` codec, the enum change, the new tests
  of the models and the stack rebuilds.
