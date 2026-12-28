# 36. Translate in batches of packages

Date: 2026-11-29

## Status

Accepted

Amended by [0047](0047-write-unit-tests-for-each-package-in-its-batch.md)

Amended by [0070](0070-split-a-batch-into-pull-requests-by-component.md)

Amended by [0074](0074-declare-the-core-of-the-http-server-before-the-route-files.md)

## Context

[0032](0032-translate-in-strict-dependency-order.md) set a strict order and "one file at a
time". It defined no batch size, and the rulebook then defined a batch as one line of
`migration/depmap/order.txt`. That gives 41 batch gates, and most of them hold one file.

In the review of [#45](https://github.com/nevkontakte/microblog.go/pull/45), the owner
asked for a balance: quality first, then a review effort without PRs of 1,000 lines or
more, and without 55 small PRs (`migration/stress-test/amendments-round2.md`, T10). Two
packages are large: `internal/app` (18 files, about 13,000 Go lines) and `internal/web` (7
files, about 7,600). Five Python files give more than 1,000 Go lines each.

## Decision

1. Packages are translated in import order. Inside a package, files are translated in
   import order, with the fixed order of the two cycles of 0032.
2. A batch holds the files of one package. A large package splits into batches of
   consecutive files, in that order. A prefix of a package in import order compiles,
   because each file uses only the files before it, and the declared names of 0032 fill
   the gaps in a cycle.
3. Two batches that follow each other can join when their Go code together stays under 700
   lines. A file never splits, so a large file is a batch by itself.
4. Inside a batch, at most 3 subagents run at a time, and fewer when the imports allow
   fewer. A file starts only when all the files that it imports exist.
5. Each batch is one PR. The owner's review of it is the batch gate. The next batch starts
   after the owner merges the PR.
6. The test files are batches at the end, because they use `internal/apptest`.

This decision replaces the "one file at a time" of 0032. The other parts of 0032 stay: the
import order, the declared names of the cycles, and the procedure for a declared signature
that must change.

## Consequences

- The translation has about 30 batches and 30 PRs.
- Five files are larger than the limit, so their PRs are larger.
- A batch waits for the merge of the batch before it, so a review comment can change an
  API before any later file uses it.
