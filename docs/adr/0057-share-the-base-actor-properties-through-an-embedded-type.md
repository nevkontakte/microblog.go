# 57. Share the base actor properties through an embedded type

Date: 2026-12-20

## Status

Accepted

## Context

In the original, `Actor` in `app/actor.py` is a base class. Two classes inherit from it:

- `RemoteActor`, for an actor that the server knows only from its ActivityPub object, and
  for the local actor (`LOCAL_ACTOR`).
- `Actor` in `app/models.py`, the model of a saved actor.

Most properties of the base class read the ActivityPub object (`ap_actor`), for example
`name`, `inbox_url` and `icon_url`. The model class gets them by inheritance. Four of its
columns replace a property of the base class: `ap_id`, `ap_actor`, `ap_type` and `handle`.

The rulebook (§4) makes the base class the interface `BaseActor`. Before the first cycle
of `internal/app`, the interface and `RemoteActor` get a declaration. Two problems come
from Go:

1. A Go interface has no method bodies, and embedding gives no virtual dispatch. So the
   properties that read the object need a home that both types can use.
2. A Go struct cannot have a field and a method with the same name. The rulebook gives
   each model field the name of its column in MixedCaps. So the fields `APID`, `APType`
   and `Handle` of the model `Actor` collide with the methods of `BaseActor`.

## Decision

- `BaseActor` has a method for each property of the base class, and for `is_from_db`,
  which the templates read on each kind of actor.
- The type `ActorObject` (`type ActorObject RawObject`) has the properties that only read
  the object. `RemoteActor` embeds it. The model `Actor` embeds it as its `ap_actor`
  column, with the tag `db:"ap_actor"`. Each type then has these methods, as each Python
  class has the properties of its base class.
- Each type defines the other methods itself: `APActor`, `APID`, `APType`, `Handle`,
  `IsFromDB` and `Server`. `Server` reads `ap_id`, which the model reads from its column.
- The fields of the columns `ap_id`, `ap_type` and `handle` of the model `Actor` get the
  suffix `Column`: `APIDColumn`, `APTypeColumn` and `HandleColumn`. The methods `APID`,
  `APType` and `Handle` return them. The collision table of rulebook §4 lists them.
- `NewRemoteActor` takes a `context.Context`, because it can look up the handle with
  WebFinger (rulebook §2, "Async").

## Consequences

- The code of each base property is in one place, as in the original.
- A reader of the model `Actor` finds the three columns under a name that differs from the
  column name. The `db` tags keep the column names.
- `ActorObject` is exported, because `internal/database` sets the embedded field through
  reflection.
- The suffix comes from a class of the original that is both a model and the logic of an
  actor. After parity, the owner revisits this split (a `TODO(port)` on `BaseActor`).
