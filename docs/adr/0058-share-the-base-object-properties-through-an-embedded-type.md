# 58. Share the base object properties through an embedded type

Date: 2026-12-20

## Status

Accepted

## Context

In the original, `Object` in `app/ap_object.py` is a base class. Three classes inherit
from it:

- `RemoteObject`, for an object that the server knows only from its ActivityPub JSON.
- `InboxObject` and `OutboxObject` in `app/models.py`, the models of the saved objects.
  `models.py` imports the base class as `BaseObject`.

Most properties of the base class read the ActivityPub object (`ap_object`), for example
`content`, `tags` and `poll_items`. The models get them by inheritance. The models replace
some properties with columns: `ap_id`, `ap_type`, `ap_actor_id`, `ap_context`,
`ap_published_at`, `activity_object_ap_id`, `visibility` and `og_meta`. `OutboxObject`
also replaces `actor`, `url` and `attachments`.

This is the same problem as the base class `Actor`, which ADR
[0057](0057-share-the-base-actor-properties-through-an-embedded-type.md) solves. One point
is new. Some base properties call other properties that a model replaces:

- `url` and `permalink_id` read `ap_id`.
- `attachments` reads `ap_type`.
- `visibility` reads `actor`.

In Python, these calls go to the column of the model. In Go, a method of an embedded type
calls the methods of the embedded type only.

## Decision

- The interface `BaseObject` has a method for each property of the base class, and for
  `og_meta`, which each kind of object has. Its name is the name under which `models.py`
  imports the class, as `BaseActor` is for `Actor`.
- The type `ObjectData` (`type ObjectData RawObject`) has the properties that only read
  the object, and the three `is_from_*` properties, which return false. `RemoteObject`
  embeds it. The models embed it as their `ap_object` column, with the tag
  `db:"ap_object"`.
- A method of `ObjectData` that calls a replaced property reads the value from the object.
  For `ap_id` and `ap_type`, the column of a model holds the same value as the object, so
  the result is the same.
- `visibility` needs the actor, which `ObjectData` does not have. `RemoteObject` defines
  `Visibility` itself. The models read their column.
- `RemoteObject` also defines `APObject`, `Actor` and `OGMeta`.
- The fields of the columns that collide with a method of `BaseObject` get the suffix
  `Column`, as in ADR 0057. The batch of `models.go` lists them in the collision table of
  rulebook §4.

## Consequences

- The code of each base property is in one place, as in the original.
- If a model's column and its object ever hold another `ap_id` or `ap_type`, the methods
  that read them through `ObjectData` give the value of the object. In the original, the
  server writes both from the same object, so they agree.
- `ObjectData` is exported, because `internal/database` sets the embedded field through
  reflection.
- `migration/post-parity/activitypub-types.md` plans types for each kind of object after
  parity. This decision keeps the shape of the original until then.
