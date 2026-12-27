# Translation, batch 12

Date: 2026-12-27. Prompt: `migration-kit/prompts/04-translation-kickoff.md`. Rulebook:
after #99, with the amendment of ADR 0070 in this PR.

## What ran

- **Scope.** The declaration of the second cycle of `internal/app` (rulebook §4). The
  owner reviews it at this gate, before the cycle starts. The cycle is `boxes` and
  `outgoing_activities`.
- **Declaration:**

  | Python                                      | Go                                                     | File                                  |
  | ------------------------------------------- | ------------------------------------------------------ | ------------------------------------- |
  | `outgoing_activities.new_outgoing_activity` | `NewOutgoingActivity` and `NewOutgoingActivityOptions` | `internal/app/outgoing_activities.go` |

  - The body panics with `TODO(port): declaration`. The agent of `outgoing_activities.go`
    writes the body and keeps the signature.
  - `app/boxes.py` calls the function 25 times. No caller uses the returned row, but the
    declaration keeps it, as a one-to-one translation.

- **Process change.** ADR 0070 tells how a large batch splits into PRs: one component and
  its tests in each PR, not the code in one PR and the tests in another. The owner asked
  for it in the session. Rulebook §4, item 4 of "Batches", cites it.
- **Pipeline:** I wrote the declaration and the ADR myself, on Opus, with no subagents.
- **Checks:** `go build ./...`, `go vet ./internal/app` and gofmt pass.

## Decisions for you

My recommendation comes first in each item. All four are decided in the review of #102.

1. **The three optional arguments of `new_outgoing_activity`.** The original has
   `outbox_object_id`, `inbox_object_id` and `webmention_target`, all `None` by default.
   **Recommendation:** the struct `NewOutgoingActivityOptions`, as rulebook §2 says for
   default and keyword arguments. A call reads
   `NewOutgoingActivity(ctx, s, rcp, NewOutgoingActivityOptions{OutboxObjectID: &id})`.
   The other choice is three pointer parameters, which makes most calls end with
   `&id, nil, nil`. **Accepted in the review.**
2. **The next batch is not `boxes`.** The report of batch 11 named the second cycle as
   next. But `migration/depmap/order.txt` puts five files before `boxes.py`, and
   `boxes.py` imports all of them:

   | Python file              | Lines | Go file                         |
   | ------------------------ | ----: | ------------------------------- |
   | `app/ldsig.py`           |    98 | `internal/app/ldsig.go`         |
   | `app/uploads.py`         |   125 | `internal/app/uploads.go`       |
   | `app/utils/facepile.py`  |   172 | `internal/app/facepile.go`      |
   | `app/utils/opengraph.py` |   182 | `internal/app/opengraph.go`     |
   | `app/customization.py`   |   155 | `internal/app/customization.go` |

   None of them imports `boxes` or `outgoing_activities`, so this declaration does not
   wait for them. **Recommendation:** batch 13 has the five files, as a stack of one PR
   for each file, with its tests (ADR 0070). Their Go code is more than the 700 lines at
   which rulebook §4 joins batches, but each PR stays small. The other choice is three
   batches under 700 lines each, with three gates. **Accepted in the review**, with one
   addition: when the translation of one file is a large PR, it splits into smaller PRs
   for the same file, by component. The owner can then review one PR while I address the
   comments on another.

3. **The components of `boxes.py` (batch 14).** It has 2761 lines and about 60 functions.
   The calls between its parts give this order, with no cycle:

   | PR  | Component         | Functions                                                                                                                                    | Python lines |
   | --- | ----------------- | -------------------------------------------------------------------------------------------------------------------------------------------- | -----------: |
   | 1   | Queries           | the `get_*` lookups, the counts, the recipients, `save_outbox_object`, `save_object_to_inbox`, `fetch_conversation_root`, `get_replies_tree` |    about 700 |
   | 2   | Send              | the `send_*` functions                                                                                                                       |    about 800 |
   | 3   | Received activity | the `_handle_*_activity` functions, `_process_note_object`, `_revert_side_effect_for_deleted_object`                                         |    about 950 |
   | 4   | Save to inbox     | `save_to_inbox`, `_prefetch_actor_outbox`, `_process_transient_object`                                                                       |    about 300 |

   Each PR calls only the PRs before it: "Received activity" calls three functions of
   "Send" (`_send_accept`, `_send_follow` and `_send_undo`). **Recommendation:** these
   four PRs, then `outgoing_activities.go` as batch 15. PR 3 can split into two at that
   batch if its Go code is too large. **Decided in the review:** translate `boxes.py`
   first, then split it into PRs by the components of the finished code. The table is a
   first guess, not a plan. ADR 0070 (#100) now says so.

4. **One Go file for `boxes.py`.** At about two Go lines for each Python line, `boxes.go`
   has about 5500 lines. **Recommendation:** keep one file until parity, as rulebook §4
   says ("A Python file … still becomes one Go file"), so that each Go function stays next
   to the place of its Python original. The other choice is one Go file for each component
   (`boxes_send.go` and others), which is easier to read but is a change of the layout,
   with its own ADR. **Accepted in the review:** one file for now.

## Burndown and next

- **Done:** 23 of 58 units (40%). Declarations are not units.
- **Next (batch 13):** `ldsig`, `uploads`, `facepile`, `opengraph` and `customization`, as
  decided in item 2. Then `boxes.py` as batch 14, split after the translation (item 3).
- **Cost:** $3.21 Opus, in 11 active minutes (line `3-batch12` of
  `migration/cost-log.tsv`). The phase starts at the line before it, so it also includes
  #99, the formatting of the Markdown files.
