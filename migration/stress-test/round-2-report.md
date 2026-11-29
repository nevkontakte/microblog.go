# Stress test, round 2

Date: 2026-11-29. Prompt: `migration-kit/prompts/03-stress-test.md`, re-round. The
rulebook is `migration/RULEBOOK.md` after #44 (amendments S1 to S9 and the STE rewrite).

## What ran

- **Files:** `app/indieauth.py`, `app/activitypub.py` and `app/httpsig.py`. They are the
  top three by a score that favors the sections that S1 to S9 changed
  (`selection-round2.md`). They have 1,313 lines.
- **Models,** each passed explicitly, as the model plan sets them:
  - Sonnet 5.5 for the translators, the pilot implementers and the fixers
  - Opus 5.5 for the reviewers, the judge and the inspector of `app/indieauth.py` and
    `app/httpsig.py`, the protocol files
  - Sonnet 5.5 for those roles on `app/activitypub.py`.
- **Translator A** translated the three files in one context, in the order of cycle 1.
  **Translator B** worked in a directory that held only the three Python files.
- **The pilot** ran the production pipeline on each file. Its prompts are in `prompts/`.
  The implementer and translator A now read the real Go code of the files that a file
  imports, where it exists (S1).
- **Parallel work:** at most three agents at a time. The usage limit stopped two agents
  once. They continued from their saved work after the reset.
- **Deviation D1 again:** the permission check refuses `git worktree add`, so A and the
  pilot worked in `git archive` copies of `main`. D1 in the deviation log covers this.

## The bakeoff

| File                 |   Rows | Rulebook right | Both defensible | Both wrong | Native right |
| -------------------- | -----: | -------------: | --------------: | ---------: | -----------: |
| `app/indieauth.py`   |     22 |             16 |               4 |          2 |            0 |
| `app/activitypub.py` |     18 |             10 |               6 |          0 |            2 |
| `app/httpsig.py`     |     22 |             15 |               2 |          3 |            2 |
| **Total**            | **62** |         **41** |          **12** |      **5** |        **4** |

The rows where the rulebook lost:

- **Native right:**
  - `RawObject.Truthy` on an alias (`activitypub` D01, T1). I introduced this defect in
    #44.
  - `mimetypes.guess_type` (`activitypub` D17, T9).
  - The home of `ServerError` (`httpsig` D13, T2).
  - `enforce_httpsig` as middleware that gives a value (`httpsig` D22, T3).
- **Both wrong:** the Python parsers of remote input (`indieauth` D08 and D19, `httpsig`
  D05, D06 and D17, all T5).

## The pilot: adherence

| File                 | Implementer       | Review findings | Confirmed rows | Adherence rows |       Applied |
| -------------------- | ----------------- | --------------: | -------------: | -------------: | ------------: |
| `app/indieauth.py`   | 951 lines, 6 TODO |              32 |             18 |              4 | 15 (reported) |
| `app/activitypub.py` | 836 lines, 7 TODO |               7 |              5 |              2 |        4 of 5 |
| `app/httpsig.py`     | 691 lines, 6 TODO |              21 |             10 |              2 |      10 of 10 |

The fixer of `app/indieauth.py` reported 15 rows applied and none skipped, but the file of
confirmed findings has 18 rows. I checked two rows by hand, and both are applied. I could
not find the cause of the difference. The fan-out prompt for the fixer must make it list
each row ID that it applied. The fixer of `app/activitypub.py` could not apply one row,
because it needs a change in `internal/httpclient`.

The adherence findings fall into three patterns:

1. **A rule that does not fit the case.** The implementer followed the intent and did not
   mark the deviation: `Validate(body)` for a model that converts its input (T7), and
   `enforce_httpsig` as a function (T3).
2. **Code in the wrong package.** The httpx text decoding in `activitypub.go`, and a long
   inline closure that avoids "a new function" (T4).
3. **Names and signatures against a row:** `basicAuth` instead of `BasicAuth` (§4), `ctx`
   for `CheckURL` (T6), `datetime.Now()` for `utcnow()` (T9).

The four adherence patterns of round 1 did not come back in the same form:

- **New helper functions:** the implementers added no general helpers. The only new code
  is library ports, and some of them are in the wrong package (pattern 2).
- **`%v` in log text:** no finding. S3 allows it.
- **Cross-file names that do not match:** this pattern could not occur, because the pilot
  implementers ran before any other Go file existed.
- **Long `TODO(port)` lists:** the implementers wrote 6 or 7 `TODO(port)` markers per
  file. Most are guesses at APIs that do not exist yet. In the translation, S1 gives them
  the real code.

## Round over round

| Measure                        |      Round 1 |      Round 2 |
| ------------------------------ | -----------: | -----------: |
| Lines                          |        5,771 |        1,313 |
| Bakeoff rows                   |           87 |           62 |
| Rulebook right                 |     62 (71%) |     41 (66%) |
| Native right                   |            2 |            4 |
| Both wrong                     |            5 |            5 |
| Adherence rows                 |           16 |            8 |
| Adherence rows per 1,000 lines |          2.8 |          6.1 |
| Queued rule changes            | 9 (S1 to S9) | 9 (T1 to T9) |

- **The amendments of round 1 held.** No row of round 2 indicts S2, S3, S5, S6, S7 or S8.
- **Two defects came from round 1's amendments:**
  - T1: S4 put a method on an alias.
  - T2: §4 put `ServerError` in a package that `internal/app` cannot import.
- **The other new rows come from the new files,** which use parts of the rulebook that
  round 1 did not reach: middleware with a value, parsers of remote input, models that
  convert.
- **More adherence rows per line.** The new files are dense in HTTP and parsing code,
  where the rules are long. The patterns are about the fit of a rule, not about agents
  that ignore rules.
- **The stop rule:** T1 amends S4 a second time. A third change to the same rule needs
  your decision, not a third wording. No other section was amended twice.

## The queue

[`amendments-round2.md`](amendments-round2.md), in this PR, lists every proposed change
with its evidence:

- **Fixes,** which need only your approval:
  - T1: `Truthy` becomes a function
  - T6: `ctx` for functions that do I/O
  - T7: `Parse<Model>` for models that convert
  - T9: six small rules.
- **Decisions:**
  - T2: the home of `ServerError`
  - T3: middleware that gives a value
  - T4: where library ports live
  - T5: Python's parsers of remote input
  - T8: the order of JSON keys.
- **Inventory:** three pairs of conflicting rows, one row that points to no row, and eight
  missing rows.
- **Changes that cross files:** five items, which the translation applies at the end of
  the batch.

## Workspaces

Deleted at the end of the round, as prompt 03 asks:

- A's copy, `scratchpad/stress2-a`
- B's directory, `scratchpad/stress2-b`
- the pilot's copy, `scratchpad/stress2-pilot`.

No `stress/*` branch exists. Kept in the repository: the diff inspections (`diff-*.tsv`),
the reviews and confirmed findings of the pilot (`pilot/`), the prompts and the selection.

## Next

You decide the queue. If you approve all the changes and decide the open items, I
recommend the translation next, without round 3:

- The fixes are small.
- The decisions concern the parts of the rulebook that the new files reached.
- No rule except S4 needed a second change.

If you change T2, T3 or T5 into new designs, a short round 3 on two files is safer.

### Estimate for the translation

From the pilot's timings in this round. One file at a time, and the two reviewers of a
file in parallel:

| File                 | Lines | Implementer |     Reviewers | Judge | Fixer | Wall minutes | Agent minutes |
| -------------------- | ----: | ----------: | ------------: | ----: | ----: | -----------: | ------------: |
| `app/indieauth.py`   |   552 |         3.4 |     5.1 + 4.3 |   3.9 |   3.7 |           16 |            20 |
| `app/activitypub.py` |   408 |         4.9 |     2.7 + 2.2 |   0.8 |   0.3 |            9 |            11 |
| `app/httpsig.py`     |   353 |         3.7 | 4.4 + about 5 |   4.0 |   1.1 |           14 |            18 |

That is about 30 minutes of wall clock and 38 agent minutes per 1,000 lines. Round 1 gave
17 agent minutes per 1,000 lines, on longer files with less dense code.

- **Wall clock:** the manifest has 14,133 lines. One file at a time, that is 7 to 8 hours
  of agent work, plus each wait for a limit reset. This round waited once.
- **Cost:** about $250 to $350. The pilot agents of this round cost about $30 for 1,313
  lines. The orchestration adds to that.
- **Your attention:**
  - the batch gates. A batch gate is a stop between two batches of the translation. At the
    stop, you answer the `TODO(port)` questions of the batch and approve or refuse the
    changes that cross files. Then the next batch starts. The rulebook defines a batch as
    one line of `migration/depmap/order.txt`, which gives 41 gates of 2 to 10 minutes
    each. Most of these lines hold one file. The number of gates is open for your decision
    (see the PR)
  - the review of the 7 declared names before the two cycles
  - about 30 minutes at the final gate of the translation.

### Cost of this round

`migration/cost-log.tsv`, line `2-stress-round2`:

| Measure        | Value                                |
| -------------- | ------------------------------------ |
| Active minutes | 133                                  |
| Tokens         | 110,548,460                          |
| Subagents      | 20                                   |
| Cost           | about $48: Opus $40.05, Sonnet $7.95 |

The phase starts at the gate of round 1. So it also includes the reviews of #43 and #44,
and the rewrite of the rulebook.
