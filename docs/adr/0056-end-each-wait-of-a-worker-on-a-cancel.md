# 56. End each wait of a worker on a cancel

Date: 2026-12-20

## Status

Accepted

## Context

When the server stops, it cancels the context of `workers.RunForever` (ADR 0019 and ADR
0054). `RunForever` then waits up to 15 s for the loop of the worker, and returns. Go
cannot stop a goroutine from outside. A worker that waits on a call that does not get the
context can continue after the cancel, for an unknown time.

In the review of [#69](https://github.com/nevkontakte/microblog.go/pull/69), the owner
asked for a design that makes sure that a worker stops after a cancel. The owner said that
the worker must stop eventually, and that a strict time limit is not necessary. A test of
the SQLite driver and linters in CI were also proposed, and the owner rejected them as
unnecessary.

The rulebook already says that each function that does blocking I/O takes `ctx`. It does
not say that the function gives `ctx` to each call that can wait, and it does not name the
calls that break this.

## Decision

The rulebook gets the rule "Each wait ends on a cancel" (§2, "Async"):

- A function that takes `ctx` gives it to each call that can wait: the methods of
  `database.Session`, `httpclient` requests made with `http.NewRequestWithContext`, and
  `exec.CommandContext` for a subprocess.
- A sleep or a wait on a channel is a `select` on `ctx.Done()`.
- Such a function does not call `time.Sleep`, `context.Background()`, `context.TODO()` or
  `context.WithoutCancel`.
- The one exception is a cleanup that must run after a cancel, for example the rollback in
  `Session.Close`. It has a comment that says why.

The reviewers of each batch check the rule. No time limit applies: a worker can finish its
current call before it stops.

## Consequences

- After a cancel, each wait of a worker ends, so the worker stops.
- The rule does not stop a loop that never waits. The work of a worker on one message is
  bounded, so this is not a risk now.
- No tool checks the rule. The reviewers find a break of it.
