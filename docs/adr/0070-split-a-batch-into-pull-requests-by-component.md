# 70. Split a batch into pull requests by component

Date: 2026-12-27

## Status

Accepted

Amends [0036](0036-translate-in-batches-of-packages.md)

## Context

Item 5 of [ADR 0036](0036-translate-in-batches-of-packages.md) makes each batch one pull
request. Large batches were hard to review, so since batch 4 the port split each batch
into a stack of pull requests by step: the translation, then the tests, then the report.

A pull request of only tests is hard to review: the reviewer reads the tests apart from
the code that they check. The owner asked for a split by component of the code, with each
component and its tests in one pull request, also when the components are in one source
file.

The next batch, `app/boxes.py`, has 2761 lines and about 60 functions in parts that do not
depend much on each other. For example, the functions that send activities do not use the
functions that process received activities.

## Decision

1. A batch that is too large for one pull request is a stack of pull requests, one for
   each component. A component is a group of functions or types that do one task, for
   example the functions that send activities. Each pull request has the code of its
   component and its unit tests
   ([ADR 0047](0047-write-unit-tests-for-each-package-in-its-batch.md)).
2. The components can be parts of one source file. A Python file still becomes one Go file
   (rulebook §4). Each pull request adds its part to the Go file.
3. A pull request of only tests is the last choice. It is correct only when the code
   cannot be divided into components.
4. The orchestrator translates the batch first. Then it divides the result into pull
   requests, by the components that the finished code shows. It does not fix the
   components before the translation.
5. The report of the batch is the last pull request of the stack.
6. The owner's review of the whole stack is the gate of the batch. The owner merges the
   stack as one.

## Consequences

- Each pull request shows the code and the tests that check it together.
- The owner can review one pull request while the orchestrator addresses the comments on
  an earlier one.
- Each pull request must build. So the order of the stack follows the dependencies of the
  components, and two components that call each other go in one pull request.
- A change for a comment on an earlier pull request can change the later ones. The
  orchestrator rebases the stack after each change.
