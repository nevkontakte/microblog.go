# 49. Clean up each batch after the translation

Date: 2026-12-19

## Status

Accepted

## Context

[0009](0009-translate-one-to-one-before-refactoring.md) translates one to one: the same
functions, the same names and the same control flow. It also says that function bodies are
plain Go ([0012](0012-write-code-for-human-readers.md)). Rulebook §0 makes this stricter:
a translation adds no function, and it repeats each block that the original repeats.

The two goals pull in different directions. In batch 4 the agents chose fidelity each
time, and the reviewers graded fidelity first. The result was correct, but the owner found
the control flow convoluted, the error handling strange and the godocs unclear (review of
[#65](https://github.com/nevkontakte/microblog.go/pull/65) and
[#66](https://github.com/nevkontakte/microblog.go/pull/66)).

Fidelity is still the right priority while an agent translates. A cleanup that runs during
the translation makes each difference ambiguous: a defect, or a change on purpose. A
cleanup that runs on a translation that the reviewers checked does not have this problem.

## Decision

Each batch has two passes.

1. **The translation pass** stays as before. The implementer translates one to one, and
   the reviewers check fidelity against the original and the rulebook.
2. **The cleanup pass** runs on the reviewed translation, before the unit tests are
   written. It makes the code follow the Go style guide (`STYLE.md`), within three limits:
   - It does not change an API signature unless the owner asks for the change explicitly.
   - It extracts a helper only when the translation causes the need, not when the original
     repeats code.
   - It changes the control flow only to an equivalent idiomatic Go form. It never changes
     the order of execution or the logic of a function.
3. A quality reviewer checks the cleanup against the style guide and the three limits. A
   cleanup that changes behavior is a finding.
4. The cleanup of each package is its own commit, after the commit of the translation. So
   a reviewer can read the translation against the original, and the cleanup against the
   translation.
5. The cleanup pass and the quality review use the largest model. This changes the model
   plan of the feasibility gate (`migration/00-feasibility-report.md`). The implementers,
   the fidelity reviewers and the fixers keep their models.

The order of a batch is: translation, fidelity review, fixes, cleanup, quality review,
unit tests, then the orchestrator's own review before the PR.

## Consequences

- Each batch costs more: one more pass and one more review, on the largest model.
- The code that the owner reviews reads as Go, and a reviewer can still map each function
  to its Python original.
- Rulebook §0 keeps its rules for the translation pass, and it states the three limits of
  the cleanup pass. `STYLE.md` contains only style. The cleanup pass is the only place
  where a helper that the original does not have can appear.
- A change that the limits do not allow, for example a new signature or the removal of
  repeated code, goes to the owner as a proposal. It waits for parity
  (`migration-kit/prompts/06-post-parity.md`) unless the owner asks for it earlier.
