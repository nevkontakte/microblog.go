# 32. Translate in strict dependency order

Date: 2026-11-29

## Status

Superseded by [0036](0036-translate-in-batches-of-packages.md)

## Context

The kit's fan-out (`migration-kit/prompts/04-translation-kickoff.md`) translates the files
of a batch in parallel. In the pilot of the stress test, each agent had to guess the Go
API of files that did not exist yet. The guesses did not agree. For example, `main.go`
used the field `WMReply` and `boxes.go` declared `WmReply`
(`migration/stress-test/amendments.md`, S1). A table of all the shared APIs, written in
advance, was proposed.

The owner rejected the table in the review of
[#43](https://github.com/nevkontakte/microblog.go/pull/43) and set these rules:

- A package that is not in an import cycle is translated after all the packages that it
  imports. So its agent reads their real Go code.
- For files in an import cycle, only the minimum set of APIs that breaks the cycle is
  declared in advance.
- Quality and accuracy are the goal. Parallel work is not: it uses the token quota before
  it gives useful results.

The Go packages have no import cycles (`migration/depmap/package_cycles.txt`). After the
edges that `migration/depmap/dropped.tsv` drops, two cycles of Python files remain, both
inside `internal/app`. A search of all the orders of each cycle found the order that needs
the fewest names in advance:

| Cycle | Order                                                              | Names declared in advance                                                                                         |
| ----- | ------------------------------------------------------------------ | ----------------------------------------------------------------------------------------------------------------- |
| 1     | `activitypub`, `ap_object`, `models`, `actor`, `httpsig`, `source` | `actor.Actor`, `actor.LOCAL_ACTOR`, `actor.RemoteActor`, `httpsig.auth`, `source.dedup_tags`, `source.hashtagify` |
| 2     | `boxes`, `outgoing_activities`                                     | `outgoing_activities.new_outgoing_activity`                                                                       |

## Decision

- The translation does one file at a time, in the order of `migration/depmap/order.txt`.
  Inside a cycle, it uses the order of the table.
- Before a cycle starts, the 7 names are declared in the Go files that own them. Each
  declaration has the signature of a one-to-one translation, the members that the earlier
  files of the cycle use, and a body that panics with `TODO(port)`. The owner reviews the
  declarations at the gate before the cycle.
- The agent of the owner file keeps the signatures and writes the bodies. If a signature
  must change, the agent writes a `TODO(port)` and reports it. At the end of the batch,
  the owner approves or rejects the change. Then each affected caller is corrected in its
  own file.
- No table of the other shared APIs is written in advance.

## Consequences

- Each agent reads real code for every API outside its cycle, so the names agree.
- An agent still edits only its own file. A change that crosses files goes through the
  owner.
- The translation takes more wall-clock time than a parallel fan-out. Time is not a goal.
- The panic bodies do not run: nothing runs the package before all the files of a cycle
  exist.
