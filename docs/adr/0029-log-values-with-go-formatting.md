# 29. Log values with Go formatting

Date: 2026-11-29

## Status

Accepted

## Context

The original writes its log lines with f-strings. An f-string writes the Python `repr` of
a value that is not a string: a list is `['https://a', 'https://b']`, `None` is `None`, a
set is `{'u'}`. Go's `%v` writes the same list as `[https://a https://b]`.

In the pilot of the stress test, all three translated files used `%v`
(`migration/stress-test/amendments.md`, S3). A helper that copies Python's `repr` was
proposed. The owner rejected it in the review of
[#43](https://github.com/nevkontakte/microblog.go/pull/43): no program reads these logs,
so exact `repr` text is not necessary. The semantic payload must stay the same.

The rulebook allows a tolerated difference only with the owner's approval and an ADR
(`migration/RULEBOOK.md` §0).

## Decision

- A log message formats a value that is not a string with Go's `%v`, in place of Python's
  `repr`.
- The message shows the same information as the original:
  - every item of a list, a set or a map, and every field of a struct
  - the difference between `None` and an empty string
  - the content of a pointer, not its address.
- `%q` formats a string, or a list of strings, when a value can contain a space.
- The message text around the values, and the log level, stay as in the original.
- The judge does not compare log text.

## Consequences

- Log lines differ in punctuation and quotes from the original's. A person who reads them
  sees the same values.
- A tool that parses the original's log lines would need changes. No such tool is known.
- The port needs no `repr` helper.
