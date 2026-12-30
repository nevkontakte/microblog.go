# 85. Export the full scans of the models

Date: 2026-12-30

## Status

Accepted

Amends [0069](0069-read-a-full-actor-with-one-function.md)

## Context

ADR 0069 put the SELECT of all the columns of an actor and its scan in
`internal/app/models.go`, next to each other. Later batches added the same pair for an
inbox object and an outbox object. They also added two functions: one loads the relations
of an inbox object, and one loads the attachments of an outbox object. No other package
can use these names.

The routes of `app/admin.py` read full inbox and outbox objects with their relations, as
`select(models.InboxObject).options(joinedload(...))` does. These routes are in
`internal/web`, which cannot use an unexported name of `internal/app`. Without these
names, each route repeats the 27 columns of an inbox object and their scan.

## Decision

`internal/app` exports these names. Their behavior does not change.

| Before                        | After                         |
| ----------------------------- | ----------------------------- |
| `selectActor`                 | `SelectActor`                 |
| `oneActorOrNil`               | `OneActorOrNil`               |
| `selectInboxObject`           | `SelectInboxObject`           |
| `scanInboxObjects`            | `ScanInboxObjects`            |
| `selectOutboxObject`          | `SelectOutboxObject`          |
| `scanOutboxObjects`           | `ScanOutboxObjects`           |
| `loadInboxObjectRelations`    | `LoadInboxObjectRelations`    |
| `loadOutboxObjectAttachments` | `LoadOutboxObjectAttachments` |

## Consequences

- A route that reads full objects uses these names, as the code of `internal/app` does.
- A query that reads only some columns still names its own columns (ADR 0059).
- The column lists stay in one place. A new column changes one constant and one scan.
