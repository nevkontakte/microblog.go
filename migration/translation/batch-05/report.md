# Translation, batch 5

Date: 2026-12-20. Prompt: `migration-kit/prompts/04-translation-kickoff.md`. Rulebook:
after #70.

## What ran

- **Scope.** The declarations of the first cycle of `internal/app` (rulebook §4). The
  owner reviews them at this gate, before the cycle starts. The cycle is `activitypub`,
  `ap_object`, `models`, `actor`, `httpsig` and `source`.
- **Declarations:**

  | Python                  | Go                                             | File                          |
  | ----------------------- | ---------------------------------------------- | ----------------------------- |
  | `actor.Actor`           | `BaseActor` (interface) and `ActorObject`      | `internal/app/actor.go`       |
  | `actor.RemoteActor`     | `RemoteActor`, `NewRemoteActor`                | `internal/app/actor.go`       |
  | `actor.LOCAL_ACTOR`     | `LocalActor`, set by `InitActor`               | `internal/app/actor.go`       |
  | `httpsig.auth`          | `Auth` (`*HTTPXSigAuth`), set by `InitHTTPSig` | `internal/app/httpsig.go`     |
  | `source.hashtagify`     | `Hashtagify`                                   | `internal/app/source.go`      |
  | `source.dedup_tags`     | `DedupTags`                                    | `internal/app/source.go`      |
  | `activitypub.RawObject` | `RawObject`                                    | `internal/app/activitypub.go` |

  - Each body panics with `TODO(port): declaration`. The agent of the file that owns a
    declaration writes the body and keeps the signature.
  - The declarations are 211 lines. Most of them are the 25 methods of `BaseActor`, each
    with its godoc.
  - `outgoing_activities.new_outgoing_activity` is a declaration of the second cycle. It
    comes before that cycle.

- **Pipeline:** I wrote the declarations myself, on Opus, with no subagents. The batch has
  no fan-out (report of batch 4, "Estimate for batch 5").
- **Checks:** `go build ./...`, `go vet ./internal/app` and gofmt pass. The package has no
  tests yet.

## Decisions for you

My recommendation comes first in each item. All seven are decided in the review of #73.
Items 1 and 2 are in ADR 0057, which is in this PR.

1. **How the two actor types share the properties of the base class.** In Python, the
   model `Actor` and `RemoteActor` inherit about 20 properties from `Actor`, and each
   property reads the ActivityPub object. A Go interface has no method bodies.
   **Recommendation:** the type `ActorObject` (`type ActorObject RawObject`) has these
   methods, and both types embed it. The model embeds it as its `ap_actor` column. The
   other choice is a method on each type that calls a shared function: about 40 lines that
   only forward a call. **Accepted in the review.**
2. **Three fields of the model `Actor` collide with methods of `BaseActor`.** A Go struct
   cannot have a field and a method with the same name. The columns `ap_id`, `ap_type` and
   `handle` would be the fields `APID`, `APType` and `Handle`, and `BaseActor` has the
   methods `APID()`, `APType()` and `Handle()`. **Recommendation:** the fields get the
   suffix `Column` (`APIDColumn`, `APTypeColumn`, `HandleColumn`). The collision table of
   rulebook §4 now lists them, and row 478 of the inventory uses `HandleColumn`. The other
   choice is a prefix on the methods (`GetAPID()`), which is not idiomatic Go and affects
   all the callers. **Decided in the review:** the suffix `Column`, with a `TODO(port)` on
   `BaseActor` to revisit the split of the model and the logic of an actor after parity.
3. **`RawObject` comes before its file.** Rulebook §4 puts `RawObject` in
   `activitypub.go`, the first file of the cycle. The declarations of `actor.go`,
   `httpsig.go` and `source.go` use it, so `activitypub.go` now has only `RawObject`, with
   a `TODO(port)`. The translation of `app/activitypub.py` adds the rest. **Accepted in
   the review.**
4. **`NewRemoteActor` takes a `context.Context`.** Without a handle, it looks up the
   handle with WebFinger, which is network I/O (rulebook §2, "Async", and ADR 0056). Rows
   40 and 41 of the inventory did not have the context. They have it now. **Accepted in
   the review.**
5. **The types of the tags.** Python types the tags of `hashtagify` and `dedup_tags` as
   `list[dict[str, str]]`, but an emoji tag has a nested `icon` object. The declarations
   use `[]RawObject`. A caller that puts the tags in a `RawObject` converts them to
   `[]any` (rulebook §2, "A `RawObject` that Go code builds"). **Accepted in the review,**
   for now.
6. **Methods that return an error.** `IconURL`, `IconMediaType` and `ImageURL` return an
   error when the icon or the image is not a JSON object, as rows 35 to 37 of the
   inventory say. `ProxiedIconURL` and `ResizedIconURL` call `IconURL`, so they return its
   error too. The other methods return a string, and their agent decides what a malformed
   object gives (a `TODO(port)` if the signature must change). **Accepted in the review.**
7. **Module state.** `LocalActor` and `Auth` are package variables that the original
   computes at import time. `InitActor` and `InitHTTPSig` set them (rulebook §2, "Module
   state"). Each has a `TODO(port)` for a change after parity (STYLE 2.4). **Accepted in
   the review.**

## Burndown and next

- **Done:** 17 of 58 units (29%). Declarations are not units.
- **Next (batch 6):** `app/activitypub.py` to `internal/app/activitypub.go`, the first
  file of the cycle.
- **For the batch of `models.go`:** a test that reads the `ap_actor` of a row that the
  original wrote into the model `Actor`, writes it back, and compares the JSON (review of
  #73, the thread on `ActorObject`).
- **Cost:** $6.74 Opus, in 24 active minutes (line `3-batch05` of
  `migration/cost-log.tsv`). The phase starts at the line before it, so it also includes
  the last review rounds of batch 4, after 18:52.
