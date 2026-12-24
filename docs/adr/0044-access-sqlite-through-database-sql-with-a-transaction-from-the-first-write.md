# 44. Access SQLite through database/sql, with a transaction from the first write

Date: 2026-12-13

## Status

Accepted

Supersedes [0017](0017-access-sqlite-through-database-sql.md)

Amended by [0059](0059-scan-each-query-with-its-own-column-list.md)

## Context

The original uses the async ORM of SQLAlchemy 1.4 over aiosqlite (`app/database.py`).
Sixteen of the translated files run queries. The port must use the existing
`data/microblogpub.db` without a conversion
([0003](0003-keep-wire-and-disk-compatibility.md)). Its code must translate one-to-one
from the original ([0009](0009-translate-one-to-one-before-refactoring.md)).

These properties of the original decide the data layer:

- **Formats.** SQLAlchemy writes a datetime as text without an offset, and an enum as the
  member name. It writes JSON as text, and a boolean as 0 or 1. The port must write the
  same.
- **The start of a transaction.** The driver is Python's `sqlite3` module, in its default
  mode. It sends `BEGIN` before the first INSERT, UPDATE or DELETE, but not before a
  SELECT. Thus a SELECT before the first write runs outside a transaction and sees the
  latest committed data. A probe of the original confirms this. SQLAlchemy calls this
  behavior a bug of the driver and documents a fix, but `app/database.py` does not use the
  fix. The Go driver sends `BEGIN` only when the code asks for a transaction.
- **Autoflush.** SQLAlchemy writes the changes to loaded objects before each query. Some
  behavior depends on this. For example, after the Undo of a Like, the recount sees the
  Like as deleted, and the handler then subtracts one more. The `likes_count` becomes -1,
  and the judge checks this value (`app/boxes.py:1609`, `1639-1645`).
- **The identity map.** A session keeps one object for each row that it loads. A second
  load of the row gives the same object, with its changes. The session keeps these objects
  after a commit, so a later load can give old values. The outgoing worker shows this: it
  can send a poll as it was before a vote
  ([#37](https://github.com/nevkontakte/microblog.go/pull/37)).
- **Readability.** A reviewer compares each Go query with the SQLAlchemy expression that
  it translates. This is easier when the Go query is plain SQL.

The options are:

1. An ORM (GORM, ent, Bun). Each has its own session rules, and they differ from
   SQLAlchemy's in ways that are hard to see. Each format above needs an override.
2. A query builder (squirrel) or generated code (sqlc). A builder hides the SQL from the
   reviewer. sqlc needs a schema file and a generation step.
3. `database/sql` with hand-written SQL, and a small session type that copies the behavior
   above.

## Decision

The port uses `database/sql`, the pure-Go driver `modernc.org/sqlite`, and hand-written
SQL. The binary needs no cgo, and the judge already uses this driver.

The package `internal/database` holds:

- The connection setup, with the busy timeout of 15 s from `app/database.py`. WAL mode
  needs no setup, because the database file keeps it.
- `Session`, which copies the session of the original:
  - It uses one connection for its life.
  - It sends `BEGIN` before its first write, as `sqlite3` does.
  - It writes each change when the code makes it. Thus a later query sees the change, as
    with autoflush. The session has no `Flush`.
- The codecs for the formats of SQLAlchemy. No call site formats a value by hand.

Each query is a SQL constant with `?` parameters, next to the function that runs it. The
session accepts only constants: the type of the query text is the unexported type
`sqlConstant`. The SQL keeps the filters, the order and the limits of the original.

The session has no identity map. Each load gives a new struct with the current values.
Where the original reads a change through a second reference to an object, the Go code
passes the one struct along. Where the original reads an old cached object, the Go code
copies the old read and marks it `BUG(port):`. The gap inventory lists each such site.

**JSON columns hold the same values, not the same bytes.** Python writes JSON with spaces
after separators and with non-ASCII characters escaped. It keeps the keys in insertion
order. Go maps have no order. The Go codec writes compact JSON with sorted keys. A number
that Python wrote as `1.0` comes back as `1`. Both implementations read either form, and
no user sees these bytes. The owner approved this difference in the review of ADR 0017
([#39](https://github.com/nevkontakte/microblog.go/pull/39)).

**A nil value in a JSON column is SQL NULL.** SQLAlchemy writes an explicit `None` as the
JSON text `null`, and an omitted column as SQL NULL. The Go codec cannot tell the two
apart, so it writes SQL NULL for both. Both read back as `None` or nil, and `json_extract`
gives NULL for both. No query of the original tests a JSON column for NULL. The owner
approved this difference in the review of this ADR
([#60](https://github.com/nevkontakte/microblog.go/pull/60)).

Schema migrations are in `internal/database/migrations`
([0016](0016-define-the-port-scope-and-layout.md)):

- Migration `0000` creates the schema of the latest Alembic revision (`a209f0333f5a`) in
  an empty database, and writes this revision to `alembic_version`. A unit test compares
  this schema with the schema that the original creates. Thus the port can set up a new
  instance without the original.
- Each later migration is a numbered SQL file in the binary. It names its revision and the
  revision before it.
- `migrate-db` applies each pending file in its own transaction, and updates
  `alembic_version`.
- The server does not start on a database with an unknown revision. Its message tells the
  owner to run `migrate-db`. For a database older than `a209f0333f5a`, the message tells
  the owner to run the original's `inv migrate-db` first.

## Consequences

- ADR 0017 sent `BEGIN` before the first statement. Then a read started a snapshot. A
  later write could fail with `SQLITE_BUSY_SNAPSHOT` if another connection wrote between
  the two. The busy timeout does not prevent this error, and the original never gives it.
  This ADR removes the error.
- A read before the first write sees the latest committed data, not a snapshot. This is
  the isolation of the original, not the isolation that SQLAlchemy intends. A post-parity
  note proposes explicit transactions with retries
  (`migration/post-parity/explicit-transactions.md`).
- The SQL is visible in the code. Reviewers and the judge read the same language.
- The code cannot build SQL from a value, so the port needs no review for SQL injection.
  Queries that the original builds at run time become less plain:
  - A list in `in_()` becomes `IN (SELECT value FROM json_each(?))`, with one JSON
    argument.
  - A query with optional filters needs one constant for each combination that its callers
    use.
  - `Insert` and `Update` still make their text from table and column names in code.
- The session type stays small, because it does not record changes.
- The order of writes in a transaction differs from SQLAlchemy's order. Only a constraint
  error can show this, because it can come from a different line. The inventory checks
  each write that can cause a constraint error.
- Without an identity map, two loads of one row give two structs. The inventory must find
  each site where this changes the behavior.
- Without an ORM, the port has more scan code. One scan function for each model keeps this
  code in one place.
- The port cannot migrate a database older than `a209f0333f5a`. The original must do this.
