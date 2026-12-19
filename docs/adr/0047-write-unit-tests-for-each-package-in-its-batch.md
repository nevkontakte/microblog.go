# 47. Write unit tests for each package in its batch

Date: 2026-12-19

## Status

Accepted

Amends [0036](0036-translate-in-batches-of-packages.md)

## Context

[0036](0036-translate-in-batches-of-packages.md) puts the test files in batches at the end
of the translation (item 6), because the ported tests of the original use
`internal/apptest`. [0037](0037-test-library-ports-against-probes-of-the-original.md) adds
probe tests only for the ports of libraries and for the helpers of rulebook §2.

So most packages have no test until the end. The judge finds a defect only when a scenario
sends the input that causes it. A review finds the code hard to judge without tests, and a
later change can break the code without a signal.

In the review of [#67](https://github.com/nevkontakte/microblog.go/pull/67), the owner
changed the test policy.

## Decision

This record replaces item 6 of 0036. The other items of 0036 stay.

1. Each package of a batch gets its unit tests in the same batch. The tests are written as
   for new code: they test the behavior of the Go package, and they aim for good coverage
   on their own. They do not wait for the ported tests of the original.
2. When the translation gets to the tests of the original (`tests/`), the translation
   agent decides for each test file: it adds to the unit tests of the package, or it
   becomes an integration test. The batch report records each decision and its reason, and
   the owner checks it in the review.
3. 0037 stays: a library port or a helper also gets its probe tests.
4. Agents still do not run `go test` in a loop. CI runs the tests.

## Consequences

- A batch is larger, because each package has a test file.
- A defect shows in CI in its own batch, also when no judge scenario covers it.
- The agents cannot run the tests that they write. A test that fails shows only in CI.
- Some ported tests of the original will cover the same behavior as a unit test. The owner
  removes the duplicates when the original's tests are ported.
