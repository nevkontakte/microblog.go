# Stress test, round 1

Date: 2026-11-29. Prompt: `migration-kit/prompts/03-stress-test.md`. The rulebook is
`migration/RULEBOOK.md` with amendments 1 to 21 (#42).

## What ran

- **Settings:** `.claude/settings.json` has deny rules for history rewrites, `go test`,
  `make` and edits to `reference/`, so the check passed.
- **Files:** `app/boxes.py`, `app/admin.py` and `app/main.py`, the top three by inventory
  rows and rulebook sections (`selection.md`). 5,771 lines, 41% of the 14,133 lines in the
  manifest.
- **Models,** as the plan sets them, each passed explicitly:
  - Sonnet 5.5 for the translators, the pilot implementers and the fixers.
  - Opus 5.5 for the reviewers, the judge and the diff inspector of `boxes.py`, a protocol
    file.
  - Sonnet 5.5 for those roles on `admin.py` and `main.py`.
- **Translator A** followed the rulebook to the letter in a copy of the repository.
  **Translator B** ported the three Python files natively, in a directory holding only
  them.
- **The pilot** ran the production pipeline on each file: an implementer, two reviewers, a
  judge and a fixer. Its prompts are in `prompts/`, for the fan-out to reuse.
- **Deviation:** the prompt asks for a git worktree for A, but the permission check
  refused `git worktree add`. A and the pilot each worked in a `git archive` copy of
  `main` in the scratchpad instead, with no branch.
- **Interruptions:** the usage limit stopped the run twice. The agents resumed from their
  saved work each time.

## The bakeoff

The diff inspectors compared A with B, file by file. The verdicts:

| File       |   Rows | Rulebook right | Both defensible | Both wrong | Native right |
| ---------- | -----: | -------------: | --------------: | ---------: | -----------: |
| `boxes.py` |     27 |             17 |               8 |          1 |            1 |
| `admin.py` |     25 |             20 |               4 |          1 |            0 |
| `main.py`  |     35 |             25 |               6 |          3 |            1 |
| **Total**  | **87** |         **62** |          **18** |      **5** |        **2** |

The rulebook holds up where it speaks: 62 of the 87 differences favor it. The 7 rows where
it lost are where it is silent:

- **Native right:**
  - comparisons with values of another type (`boxes` D19);
  - static files (`main` D11).
- **Both wrong:**
  - Python's repr in logs (`boxes` D22);
  - the HTML error page (`admin` d20);
  - routing misses (`main` D03);
  - ProxyHeaders (`main` D15);
  - lenient base64 (`main` D30).

A flagged 49 places where the rulebook is silent: 14 in `boxes.go` and in `admin.go`, and
21 in `main.go`. Most are cross-file APIs.

## The pilot: adherence

| File       | Implementer                  | Review findings | Confirmed | Adherence confirmed | Applied |
| ---------- | ---------------------------- | --------------: | --------: | ------------------: | ------: |
| `boxes.py` | 3,999 lines, 6 TODO, 30 BUG  |              30 |   16 rows |                   7 |      17 |
| `admin.py` | 1,708 lines, 2 TODO, 19 BUG  |              11 |    6 rows |                   4 |       6 |
| `main.py`  | 2,893 lines, 12 TODO, 13 BUG |              40 |   23 rows |                   5 |      24 |

The pilot didn't fully obey the rulebook. Its adherence findings, which prompt 03 counts
as pilot failures, fall into four patterns:

1. **New helper functions,** against the one-to-one rule. `boxes.go` split four blocks out
   into new functions, and `main.go` renamed one function and reordered its parameters.
   The rule exists, but it reads as advice (queued as S2).
2. **Go's `%v` in log text,** where the original prints Python's repr. This happened in
   all three files. The rulebook says "same message text" and gives no tool (S3).
3. **Cross-file names that don't match.** `WMReply` and `WmReply` don't build together,
   and `LocalActor.APID` is a field in one file and a method in another. The rulebook has
   no API sheet (S1).
4. **Long `TODO(port)` lists of guessed APIs,** against §6's plain-English rule. S1
   removes the cause.

One more departure came from my own prompt. It asked for a status trailer that contradicts
§6's, so all three implementers wrote both. The prompt is fixed.

Two behavior findings show what the pipeline catches:

- `main.go` registered `GET /auth` and `POST /admin/indieauth` without the admin session
  check.
- `admin.go` read the first of two session cookies, where Starlette reads the last.

The fixers can't apply a fix that belongs in another file. Each left a `TODO(port)`
instead: three times in `main.go`, once in `admin.go`.

## The queue

`amendments.md` lists every proposed change with its evidence:

- **Rulebook,** after your second review: S1 to S8 are approved or decided. The rulebook
  PR adds ADRs for three tolerated differences: the log text (S3), the standard-library
  parsers (S4) and the resized images of the proxy (S8). S9 is decided: the shared form
  helpers go in `internal/form`.
- **Inventory:** six fixes:
  - **Rows 434, 438 and 446** of `app/main.py` contradict ADRs 0025 and 0027. I missed
    them in #42.
  - **`app/admin.py` L906** conflicts with the rulebook.
  - **Name spellings** of some same-package names and the `FetchErrorTypeEnum` constants.
  - **Two rows** are still to add.
- **Process:**
  - The trailer, fixed.
  - A routing queue for cross-file findings in the fan-out.

## Workspaces

Deleted at the end of the round, as prompt 03 asks:

- A's copy, `scratchpad/stress-a`;
- B's directory, `scratchpad/stress-b`;
- the pilot's copy, `scratchpad/stress-pilot`.

No `stress/*` branch exists. Kept in the repository:

- the diff inspections (`diff-*.tsv`);
- the pilot's reviews, verdicts and confirmed findings (`pilot/`);
- the prompts and the selection.

## Next

You apply the queued changes, or decide them. Then re-paste prompt 03, and round 2 runs on
fresh files, weighted toward the changed sections. It stops early if a section is amended
twice.

### Estimate for the translation fan-out

From the pilot's timings:

| File       | Lines | Implementer |   Reviewers | Judge | Fixer | Agent minutes |
| ---------- | ----: | ----------: | ----------: | ----: | ----: | ------------: |
| `boxes.py` | 2,761 |        12.5 |   7.0 + 7.4 |   3.8 |   4.0 |            35 |
| `admin.py` | 1,282 |     about 8 |   7.4 + 8.4 |   2.2 |   0.7 |            27 |
| `main.py`  | 1,728 |     about 9 | 12.2 + 10.0 |   3.2 |   4.4 |            39 |

That is about 17 agent minutes per 1,000 source lines.

- **Agent time:** the manifest's 55 units, 14,133 lines, need about 240 agent minutes.
- **Wall clock:** not a goal (S1). The translation does one file at a time, in the order
  of `migration/depmap/order.txt`, so that parallel work does not use the token quota.
  Expect 4 to 6 hours of agent work, plus each wait for a limit reset. This round waited
  twice.
- **Cost:** about 2.5 times this round's translation share, roughly 500 to 700M tokens
  ($200 to $250).
- **Your attention:**
  - about 30 to 45 minutes at the fan-out's gate;
  - short answers to the `TODO(port)` questions that reach you;
  - the batch-end lists of changes that cross files (S1, and the process changes).

### Cost of this round

`migration/cost-log.tsv`, line `2-stress-round1`:

| Measure        | Value                                  |
| -------------- | -------------------------------------- |
| Active minutes | 173                                    |
| Tokens         | 290,714,494                            |
| Subagents      | 25                                     |
| Cost           | about $105: Opus $75.52, Sonnet $29.93 |

The phase starts after the inventory gate, so it also includes the reviews of #40 and the
amendments PR (#42).
