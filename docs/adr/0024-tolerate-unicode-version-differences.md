# 24. Tolerate Unicode version differences

Date: 2026-11-28

## Status

Accepted

## Context

The original runs on Python 3.11, whose `unicodedata` and `re` use Unicode 14.0 (probed in
the original's venv: `unicodedata.unidata_version` is `14.0.0`). Go's `unicode` package and
`golang.org/x/text` use Unicode 15.0.

Two kinds of output depend on the Unicode tables:

- **Regular expressions.** Python's `\w`, `\d` and `\s` follow the Unicode categories.
  The port translates them to `\p{…}` classes (rulebook amendment 16), which agree with
  Python's for every character that Unicode 14.0 assigns. Hashtags, mentions and custom
  emoji are found with these classes (`app/source.py:24-26`, `app/utils/emoji.py:9`).
- **NFKC normalization** in `slugify` (`app/utils/text.py:6`), whose result is in an
  Article's URL (rulebook amendment 17).

Unicode keeps normalization stable for assigned characters, and categories of assigned
characters rarely change. So the two implementations agree on every character that
Unicode 14.0 assigns. They can differ on characters that Unicode 15.0 added. To Python
those are unassigned: NFKC leaves them unchanged, and `\w` doesn't match them. To Go they
are letters, and some have a compatibility mapping. For example, U+1E030 MODIFIER LETTER
CYRILLIC SMALL A is new in Unicode 15.0: Python's `slugify("Test \U0001E030b")` gives
`test-b` (probed), and the port would give `test-аb`.

Matching Python exactly would need a copy of the Unicode 14.0 tables in the port. The
rulebook allows a tolerated difference only with the owner's approval and an ADR
(`migration/RULEBOOK.md` §0). The owner approved this one in the review of the inventory
([#40](https://github.com/nevkontakte/microblog.go/pull/40)), as it affects no commonly
used character.

## Decision

- The port uses Go's Unicode tables for regular expression classes and for NFKC.
- For characters that Unicode 14.0 assigns, the result must equal the original's. A unit
  test compares the port's classes and `slugify` with probes from the original's venv.
- For characters added after Unicode 14.0, the result may differ. The judge doesn't use
  such characters.

## Consequences

- The port needs no copy of the Unicode tables.
- A post, hashtag or title that uses a character added after Unicode 14.0 can get another
  hashtag, mention match or Article URL than in the original.
- When Go moves to a newer Unicode version, more characters fall into this set. The
  unit test keeps the agreement for Unicode 14.0's characters.
