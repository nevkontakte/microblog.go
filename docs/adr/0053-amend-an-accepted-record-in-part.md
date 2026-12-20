# 53. Amend an accepted record in part

Date: 2026-12-20

## Status

Accepted

Amends [0001](0001-record-architecture-decisions.md)

## Context

ADR 0001 lets a new record change an accepted record in only two ways. The new record
supersedes the old one, or the old one becomes deprecated. Both ways mark the whole old
record as out of date.

In the review of [#67](https://github.com/nevkontakte/microblog.go/pull/67), ADR 0047
changed one part of ADR 0036: the unit tests of each package now come in its batch. The
rest of ADR 0036 stays valid. The owner asked for "amended, not entirely superseded", and
ADR 0036 now has the status "Amended by 0047". ADR 0001 does not define this status.

## Decision

A new record can amend an accepted record when it changes a part of the decision, and the
rest of the decision stays valid. In the same PR:

- The Status of the old record keeps `Accepted`, and gets a line
  `Amended by [NNNN](NNNN-title.md)` for each record that amends it.
- The Status of the new record has the line `Amends [NNNN](NNNN-title.md)`.
- The index shows the old record as `Accepted, amended by [NNNN](NNNN-title.md)`.
- Nothing else in the old record changes, as for a superseded record.

When the new record replaces the whole decision, it supersedes the old record, as ADR 0001
says.

## Consequences

- A reader of an amended record sees from its Status that another record changes it, and
  reads the two together.
- A partial change does not mark the valid parts of a record as out of date.
- The Status of a record can have more than one line.
