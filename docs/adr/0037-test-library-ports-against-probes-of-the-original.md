# 37. Test library ports against probes of the original

Date: 2026-12-03

## Status

Accepted

## Context

The translation ports the original's tests (`tests/`), one to one, and the judge compares
the port with the original over the wire ([0013](0013-run-the-judge-as-a-program.md)).

Some Go code has no Python test, because the original uses a library at that place: the
port of httpx (`internal/httpclient`), and the helpers that rulebook §2 names, such as
`text.PyLower` for Python's `str.lower`. In batch 1, these were checked with probes
against the original's Python, but the probes were not kept. So nothing finds a later
regression, and the judge finds one only when a scenario sends the input that triggers it.

`go test` is denied inside the loops (`.claude/settings.json`), so that agents do not
spend time on long test runs. In the review of
[#47](https://github.com/nevkontakte/microblog.go/pull/47), the owner approved tests for
this code, run by CI.

## Decision

- Each port of a library that rulebook §1 names, and each helper that §2 names, gets a
  table test in its package.
- The expected values come from a probe of the original's Python 3.11 environment. A
  comment in the test gives the Python expression of the probe. The cases include the
  inputs where Python and Go's standard library differ.
- CI runs `go test ./internal/...`. Agents still do not run `go test`. The reviewers read
  the tests as code.

## Consequences

- A change that breaks a ported Python behavior fails in CI, also when no judge scenario
  covers it.
- The agents cannot run the tests that they write. A test that fails shows only in CI, and
  the next agent or the owner corrects it.
- Each library port or helper costs one more file of review.
