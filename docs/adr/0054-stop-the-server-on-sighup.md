# 54. Stop the server on SIGHUP

Date: 2026-12-20

## Status

Accepted

Amends [0019](0019-run-the-server-and-the-workers-in-one-process.md)

## Context

ADR 0019 says that the server stops on SIGTERM or SIGINT. The workers of the original also
stop on SIGHUP (`app/utils/workers.py:41`). Under supervisord, each worker is a separate
process, so a SIGHUP to a worker stops that worker.

In the port, the workers run in the `serve` process. The server cancels the context of
`workers.RunForever` to stop them. ADR 0019 does not say what the server does on SIGHUP.
In the review of [#69](https://github.com/nevkontakte/microblog.go/pull/69), the owner
chose the behavior of the original.

## Decision

The server stops on SIGHUP, SIGTERM and SIGINT, in the same way for each signal: it stops
accepting requests, it cancels the context of the workers, and the process exits.

The rest of ADR 0019 stays valid.

## Consequences

- An operator who sends SIGHUP to the server stops it, as SIGHUP stops a worker of the
  original. SIGHUP does not reload the configuration.
- `internal/workers` has no `TODO(port)` about SIGHUP.
