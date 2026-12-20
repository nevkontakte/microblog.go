# Translation, batch 6

Date: 2026-12-20. Prompt: `migration-kit/prompts/04-translation-kickoff.md`. Rulebook:
after #73.

## What ran

- **Unit:** `app/activitypub.py` (408 lines of Python) to `internal/app/activitypub.go`,
  the first file of the first cycle of `internal/app` (rulebook §4).

  | Unit                          | Go lines | Test lines | `TODO(port)` | `BUG(port)` |
  | ----------------------------- | -------: | ---------: | -----------: | ----------: |
  | `internal/app/activitypub.go` |      841 |        688 |            5 |          11 |

  The batch-5 declarations in `actor.go`, `httpsig.go` and `source.go` did not change.

- **Pipeline** (`migration/translation/prompts/README.md`):

  1. An implementer, two reviewers, a judge and a fixer, on Sonnet 5.5. The file is not a
     protocol file of the model plan.
  2. A cleanup, a quality review and a second cleanup with its findings, on Opus 5.5.
  3. Unit tests, on Sonnet 5.5.
  4. My own review against `STYLE.md` and the original.

- **Commits:** the translation, the cleanup, the tests and this report. Each commit is
  separate, so that you can read the cleanup as its own diff.
- **Checks:** `go vet ./internal/...`, `go build ./...` and gofmt pass. CI runs `go test`.
  No test ran before the PR, because `go test` is denied in the session.

## Reviews

- **Fidelity review:** the reviewers sent 10 findings. The judge confirmed 8, which make 4
  changes:
  - `Fetch` and `Post` signed the request before it had a User-Agent.
    `httpclient.Client.Do` sets the User-Agent after `Auth.AuthFlow`, but the signed
    headers include `user-agent`. Each remote server would refuse each signature. Both
    functions now set the User-Agent before they sign.
  - `GetID`, `GetObject`, `UnwrapActivity` and `ParseCollection` read a nested object only
    as a `map[string]any`. An object that Go code builds holds a `RawObject` (rulebook
    §2), so `UnwrapActivity` failed on the output of `WrapObject`. They now accept both
    types.
  - Two `BUG(port)` markers in `ParseCollection` are now `TODO(port)`. Python raises no
    error at these lines.
  - The judge did not confirm 2 findings that asked for context on a bare `return err`.
    The inventory rows say that these errors pass unchanged in the translation. The
    cleanup added the context.
- **Quality review:** 3 findings, all on style. The second cleanup applied all 3. The
  reviewer found no change of behavior and no change outside the limits of the cleanup.
- **My review:** three error texts of the port said "an URL". They now say "a URL".
- **Your review of #74.** The changes are in the cleanup commit, and the new rules are in
  a commit of their own:
  - `BUG(port)` marks a defect of the original only. Where Python raises an exception and
    Go returns an error, the error is the translation, so 11 markers are gone. Rulebook §3
    now says this.
  - `ParseCollection` decides with the `ok` result of the assertion on `type`, not with a
    truthiness test. Rulebook §3 now says this. No other place in the port has this
    defect.
  - A value from the network whose type the spec prohibits gives an error (rulebook §3).
  - `asObject` replaces the four type switches on a nested object, and gives a
    `RawObject`. `itemList` and `pageItems` replace the four copies of the code that reads
    the items of a collection or a page.
  - `TODO(port)` markers for after parity: types in place of `RawObject` (an object of
    each kind, a collection, and an object or a reference to one), and a move of
    `guessMediaType` to a helper package.
  - The log line of `Fetch` prints `params` with `%v`. `Fetch` tests the JSON errors with
    `errors.As(err, new(...))`.
  - The tests of `Fetch` make a server in each subtest (`STYLE.md`, rule 7.10).

## Tests

- The tests cover the enums, the ID and actor functions, `WrapObject`,
  `WrapObjectIfNeeded`, `UnwrapActivity`, `ObjectVisibility`, `RemoveContext`, `Fetch`
  without a signature and `ParseCollection` with a payload.
- `Post`, `InitActivityPub`, a signed `Fetch` and a `ParseCollection` that fetches are not
  tested. They call `Auth.AuthFlow` or `Hashtagify`, and these declarations still panic.
  Their tests come with the batches of `httpsig.py` and `source.py`.

## Decisions

All decided in the review of #74:

1. **Valid JSON that is not an object:** `Fetch` fails at once. The marker is gone.
2. **The result of `ParseCollection`:** `[]any` until parity, then a collection type.
3. **A defect of the original, the type of the next pages:** a `BUG(port)` marker, for a
   correction after parity.
4. **Items that are not a list:** the spec allows one object or link in place of the list.
   `itemList` returns an error for now, with a `BUG(port)` marker, for a correction after
   parity.
5. **The User-Agent before the signature:** `Fetch` and `Post` keep their own line, with a
   comment that says why.
6. **A defect of the original, the public audience:** the spec also allows `as:Public` and
   `Public`. A `BUG(port)` marker, for a correction after parity.

`migration/post-parity/activitypub-types.md` records the types that replace `RawObject`
after parity, and the defects to correct with them.

## Burndown and next

- **Done:** 18 of 58 units (31%).
- **Next (batch 7):** the next file of the cycle in rulebook §4, `app/ap_object.py`.
- **For the batch of `models.go`:** the round-trip test of `ap_actor`, from the review of
  #73.
- **Cost:** $11.09 in 47 active minutes (line `3-batch06` of `migration/cost-log.tsv`):
  $8.32 Opus, $2.77 Sonnet.
