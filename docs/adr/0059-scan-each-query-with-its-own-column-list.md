# 59. Scan each query with its own column list

Date: 2026-12-23

## Status

Accepted

Amends
[0044](0044-access-sqlite-through-database-sql-with-a-transaction-from-the-first-write.md)

Amended by [0069](0069-read-a-full-actor-with-one-function.md)

## Context

ADR
[0044](0044-access-sqlite-through-database-sql-with-a-transaction-from-the-first-write.md)
replaces SQLAlchemy with `database/sql`. Each query is a SQL constant. In its
consequences, that ADR expects "one scan function for each model". It does not give the
shape of this function. The translation of `app/models.py` must decide how a query reads
its rows, because each later file reads models.

The order of the columns on disk depends on the migration history of each database.
Alembic adds a new column at the end of a table. In a database that the original made,
`outbox.slug` and `outbox.conversation` are the last columns, but they are not the last
fields of the model. So `SELECT *` with a fixed list of destinations is not safe.

A shared column list for each model, with a method that gives the destinations in the same
order, has these problems:

- A swap of two columns of the same type, in the list or in the method, reads the wrong
  data, and the compiler and the tests do not see it.
- Each query reads all the columns of the model, also when it needs only some of them.

A scan by column name with reflection does not have the first problem. But it is a small
ORM, and it needs the same set of columns in the database and in the struct. The owner
rejected it: if the port needs an ORM, it must use a library. The database layer gets a
larger change after parity, so until then the code must be simple and robust.

## Decision

Each query names the columns that it reads, qualified by the table name, and scans them
with `Rows.Scan` of `database/sql`:

```go
err := s.QueryRow(ctx,
	[]any{&actor.ID, database.Time(&actor.CreatedAt), database.JSON(&actor.ActorObject)},
	"SELECT actor.id, actor.created_at, actor.ap_actor FROM actor WHERE actor.ap_id = ?",
	apID)
```

- The column list and the destinations are in the same order. For one row, they are in the
  same call. For many rows, `Session.Query` has the column list, and the `Scan` in the
  loop that follows it has the destinations:

  ```go
  rows, err := s.Query(ctx,
  	"SELECT actor.id, actor.ap_actor FROM actor WHERE actor.is_blocked = ?", true)
  if err != nil {
  	return nil, fmt.Errorf("query blocked actors: %w", err)
  }
  defer rows.Close()
  var actors []*Actor
  for rows.Next() {
  	actor := &Actor{}
  	if err := rows.Scan(&actor.ID, database.JSON(&actor.ActorObject)); err != nil {
  		return nil, fmt.Errorf("scan blocked actor: %w", err)
  	}
  	actors = append(actors, actor)
  }
  if err := rows.Err(); err != nil {
  	return nil, fmt.Errorf("read blocked actors: %w", err)
  }
  ```

- A datetime destination is wrapped in `database.Time` or `database.NullTime`, and a JSON
  destination in `database.JSON`.
- A query with a JOIN lists the columns of each table that it reads.
- The models do not have a column list or a scan method. A query reads only the columns
  that its caller needs.

## Consequences

- The order of the columns on disk does not matter.
- A reviewer compares the column list and the destinations in one place.
- A swap of two columns of the same type in one query is still possible. The tests of the
  file that has the query find it.
- Queries that read the same model repeat their column lists.
- A new column of a table does not change the existing queries.
- A `LEFT JOIN` gives NULL for each column of a missing row. The query uses destinations
  that accept NULL for those columns.
