# 68. Render a profile text with Markdownify

Date: 2026-12-27

## Status

Accepted

## Context

Rulebook §3 tells the port to copy the behavior of the original. The owner can decide to
change a behavior before parity, and an ADR records each change.

`hashtagify` in `app/source.py` renders the summary and the metadata values of the
profile. It is a copy of `markdownify` without mentions, except that it keeps duplicate
tags. Its only caller, `app/activitypub.py`, removes the duplicates.

Without mentions, the Go `Markdownify` uses neither the context nor the database session,
and it cannot fail.

## Decision

`Hashtagify` calls `Markdownify` without mentions. Its tags have no duplicates.

## Consequences

- `Hashtagify` has no copy of the code of `Markdownify`.
- The actor document does not change, because `InitActivityPub` removed the duplicate tags
  before.
