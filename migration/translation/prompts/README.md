# Prompts of a translation batch

The orchestrator runs these prompts for each batch, in this order
([0049](../../../docs/adr/0049-clean-up-each-batch-after-the-translation.md)):

| Step | Prompt                                     | Model         |
| ---- | ------------------------------------------ | ------------- |
| 1    | [implementer.md](implementer.md), per file | model plan    |
| 2    | [reviewer.md](reviewer.md), two reviewers  | model plan    |
| 3    | [judge.md](judge.md)                       | model plan    |
| 4    | [fixer.md](fixer.md)                       | model plan    |
| 5    | [cleanup.md](cleanup.md)                   | largest model |
| 6    | [quality-reviewer.md](quality-reviewer.md) | largest model |
| 7    | [cleanup.md](cleanup.md) with `FINDINGS`   | largest model |
| 8    | unit tests of each package                 | model plan    |
| 9    | the orchestrator's own review              | —             |

- Steps 1 to 4 check fidelity, and the error rules of `STYLE.md` (section 1). Steps 5 to 7
  check all of `STYLE.md`.
- The "model plan" is in `migration/00-feasibility-report.md`, section "Model plan".
- The orchestrator commits the translation of each package before step 5, and the cleanup
  after step 7, as two commits.
- In step 9, the orchestrator reads each file against `STYLE.md` as the owner does. It
  does not open a PR before each finding is fixed or reported.

## Burndown

At each batch gate, the report gives the burndown in lines of the original, as the owner
asked in the review of #140. The units of the manifest have very different sizes, so a
count of units does not show the progress.

- The total is the sum of the lines (`wc -l`) of all sources in `migration/manifest.tsv`.
  A row with the source `-` has no lines in the original.
- A source is done when its target file contains its translation. A file with only
  declarations is not done.
