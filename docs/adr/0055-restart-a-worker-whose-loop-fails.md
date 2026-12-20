# 55. Restart a worker whose loop fails

Date: 2026-12-20

## Status

Accepted

Amends [0019](0019-run-the-server-and-the-workers-in-one-process.md)

## Context

A worker recovers from the failure of one message: it stores the error in the row of the
message and tries again later, or it marks the message as errored. An error outside one
message ends the loop of the worker, for example a failed query in `GetNextMessage` or a
failed commit.

In the original, the worker process then exits, and supervisord starts it again
(`autorestart=true` in `misc/supervisord.conf`). The web server and the other worker
continue.

ADR 0019 puts the web server and the workers in one process, with no supervisord. Nothing
restarts a worker whose loop ends. In the review of
[#69](https://github.com/nevkontakte/microblog.go/pull/69), the owner chose a restart in
the server, and not an exit of the whole process.

## Decision

When `workers.RunForever` returns and the server does not stop, the server starts the
worker again after 1 s. This applies to an error of `Startup` too. The server logs each
restart. The web server and the other worker continue.

A worker stops only when the server stops (ADR 0019 and ADR 0054).

The rest of ADR 0019 stays valid.

## Consequences

- A worker recovers from a failure outside one message, as the workers of the original do
  under supervisord. The web server does not stop for the failure of a worker.
- A worker that fails on each start logs an error each second, and does not stop.
  Supervisord stops a process after three failed starts. The port does not copy this,
  because the server has no state that shows a stopped worker to the operator.
- The restart is in `cmd/microblogpub`, where the server starts the workers.
  `internal/workers` does not change.
