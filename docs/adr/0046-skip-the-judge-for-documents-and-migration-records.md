# 46. Skip the judge for documents and migration records

Date: 2026-12-19

## Status

Accepted

## Context

The workflow `judge` runs `go vet`, the unit tests and the judge on each pull request. A
pull request is ready for review only after it passes, and `main` requires its check. A
run takes 6 to 10 minutes. The judge takes most of this time.

Many pull requests change only documents and migration records: ADRs, reports, the
rulebook, the cost log. The code and the judge read none of these files. For these pull
requests, the run tells nothing new, and it delays the review.

## Decision

A job `changes` lists the files that the pull request changes. The job `judge` runs only
if at least one file is outside these paths:

- Markdown files, anywhere
- `docs/`, `migration/` and `.claude/`
- the submodule `migration-kit`, `LICENSE` and `.prettierrc.json`

On a new push to a pull request, the result of the previous push stays valid when:

- the judge passed on the previous push, or was skipped there, and
- no file outside these paths changed since the previous push, in the pull request or in
  its base.

Then the job `judge` is skipped too. Otherwise, the job compares the pull request with its
base, as above.

A skipped job counts as passed for the required check `judge`. A push to `main` always
runs the job.

## Consequences

- A pull request with only documents and migration records is ready for review at once.
- A review fix that changes only documents does not run the judge again.
- A push cancels the run of the previous push. Then the judge did not pass on the previous
  push, so the new push runs it.
- A new path that the code or the judge reads must not be under the skipped paths. For
  example, a template or a fixture in `docs/` would not be tested. Then the list in
  `.github/workflows/judge.yml` must change.
- Scripts in `migration/scripts/` get no CI. No CI ran them before.
