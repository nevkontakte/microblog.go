# 64. Read a full actor with one function

Date: 2026-12-26

## Status

Accepted

Amends [0059](0059-scan-each-query-with-its-own-column-list.md)

## Context

[ADR 0059](0059-scan-each-query-with-its-own-column-list.md) tells each query to name its
columns and to scan them in the same call. The models have no column list and no scan
method.

The original reads a full actor with `select(models.Actor)` in five places, in
`app/actor.py`, `app/httpsig.py` and `app/source.py`. The port repeated the same list of
ten columns and the same ten destinations five times. In the review of
[#93](https://github.com/nevkontakte/microblog.go/pull/93), the owner asked for one
function.

The query text of `database.Session` must be a constant. So a function cannot take the
WHERE clause as a string argument.

## Decision

`internal/app/models.go` has the constant `selectActor` and the function `oneActorOrNil`:

```go
actor, err := oneActorOrNil(dbSession.Query(ctx,
	selectActor+"WHERE actor.ap_id = ?", apID))
```

- `selectActor` is the SELECT of all the columns of the actor table, without a WHERE
  clause.
- `oneActorOrNil` takes the result of `Query` and scans the columns of `selectActor`. It
  returns nil when there is no row, and an error when there is more than one row, as
  `scalar_one_or_none` of the original.
- The column list and the destinations are next to each other in `models.go`.

The other rules of ADR 0059 do not change. A query that reads only some columns of an
actor, or another model, still names its own columns.

## Consequences

- The five queries are one line each.
- A swap of two columns in `selectActor` or in `oneActorOrNil` changes all five queries.
  The tests of `actor.go`, `httpsig.go` and `source.go` read full actors, so they find it.
- A new place that reads a full actor uses the same function.
