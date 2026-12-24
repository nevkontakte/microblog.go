# 61. Give each test the full schema of the original

Date: 2026-12-24

## Status

Accepted

## Context

The tests of `internal/app` made their tables in two ways:

- `testdata/models.sql` held the schema of three tables, with the rows that the original
  wrote.
- `actor_test.go` added `follower` and `following` with `CREATE TABLE` statements that a
  test writer typed.

Each new batch reads more tables. With this approach, each test file adds its own table
definitions. A definition that a person types can differ from the real schema: a missing
column, index or default. Then a test can pass on a schema that no instance has.

The port must open an existing `data/microblogpub.db` at Alembic revision `a209f0333f5a`
(ADR [0003](0003-keep-wire-and-disk-compatibility.md)). The port does not yet make its own
schema: `internal/database/migrations` is empty.

## Decision

The package `internal/database/testdb` gives each test its own database with the full
schema of the original. Only tests import it.

- `testdb.Open(t)` makes a database in a directory of the test, runs `schema.sql`, and
  sets `database.DB`. A cleanup closes the database.
- `schema.sql` is the output of `alembic upgrade head` of the original on an empty
  database: each statement in `sqlite_master`, and the row of `alembic_version`. Nobody
  edits it by hand. The package doc says how to make it again.
- A test never defines a table of the original. A test that needs rows inserts them into
  the tables that `testdb.Open` made. `testdata/models.sql` now holds only rows.

When the port has its own schema in `internal/database/migrations`, a test can compare
that schema with `schema.sql`.

## Consequences

- All tests use one schema, and that schema is the one on disk after a binary swap.
- A test is a little slower, because it makes 16 tables and 35 indexes. The tests make
  each database in a temporary directory, so the cost is small.
- To change the schema of the tests, a person makes `schema.sql` again from the original.
  This needs the Python environment of the original.
