# Use explicit transactions with retries

Status: open, for after parity. Asked by the owner in the review of batch 3
([#60](https://github.com/nevkontakte/microblog.go/pull/60)).

The port copies the transactions of the original (ADR 0044). A `Session` sends `BEGIN`
before its first write, so a read before that write sees the latest committed data, not a
snapshot. Each caller ends the session with `Commit` or `Rollback`. No code retries a
transaction that fails with `SQLITE_BUSY`.

After parity, change the database access:

- Each unit of work runs in an explicit transaction, for example a function that takes a
  callback and commits when the callback returns no error.
- A transaction that writes begins with `BEGIN IMMEDIATE`, so all of its reads and writes
  see one snapshot.
- When a transaction fails with `SQLITE_BUSY` or `SQLITE_BUSY_SNAPSHOT`, the function runs
  the callback again, a limited number of times. The callback must then have no effects
  outside the database, or effects that are safe to repeat.

This changes the isolation of the original, so it needs an ADR that supersedes ADR 0044.
