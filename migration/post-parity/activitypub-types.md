# Give the ActivityPub objects types of their own

Status: open, for after parity. Asked by the owner in the review of batch 6
([#74](https://github.com/nevkontakte/microblog.go/pull/74)).

`internal/app/activitypub.go` translates `app/activitypub.py` one to one (ADR 0009). Each
ActivityPub object is a `RawObject` (`map[string]any`), and each reader of a property
tests its JSON type at run time. The original has the same design, but Python hides the
tests: `isinstance` and a `dict` that holds anything. In Go, the type assertions make the
code long, and the result types vary.

## What is missing

The review found three abstractions that the original does not have:

1. **A type for each kind of object:** an actor, an activity, a note and so on. Each type
   reads its properties once, when it is made, and gives them as typed fields or methods.
   `BaseActor` (`internal/app/actor.go`) does this for the actors now, and the review of
   batch 5 ([#73](https://github.com/nevkontakte/microblog.go/pull/73)) put a `TODO(port)`
   on it for the split of the model and the logic of an actor. The new types generalize
   it.
2. **A type for a collection:** a `Collection` or an `OrderedCollection` and its pages.
   `ParseCollection` then returns this type, not `[]any`. Its control flow gets simpler,
   because the type reads `items`, `orderedItems`, `first` and `next` in one place.
3. **A type that holds an object or a reference to a remote object.** In ActivityPub, a
   property such as `object`, `actor` or an item of a collection is an embedded object or
   its ID (a string). `GetID`, `GetObject`, `GetActorID` and `ParseCollection` now test
   for both at each call. With this type, `GetID` is a method with no type assertion, and
   `GetObject` fetches the object only when the value is a reference.

## Defects to correct with the refactoring

These sites have a `BUG(port)` marker. The owner decided to correct them after parity.

- `ParseCollection` tests the type of the first page in each step of its loop, not the
  type of the page that it fetched last.
- `itemList`: the spec allows one object or link in place of the list of `items` or
  `orderedItems`. The port returns an error. Read it as a list of one item.
- `ObjectVisibility`: the spec also allows `as:Public` and `Public` for the public
  audience (ActivityPub, section 5.6). The original tests only the full IRI.

Two smaller cases have no marker, because no known server sends them: the spec allows a
`Link` object in `first` and in `next`. The original reads a `Link` in `first` as a page,
and cannot fetch an object in `next`.

## Constraints

- The JSON on the wire must stay the same (wire compatibility). The types change how Go
  code reads an object, not what it sends.
- The database stores the objects as JSON (`ap_object`, `ap_actor` and other columns). The
  types must read the JSON that the original wrote (on-disk compatibility).
- A property that the types do not model must survive a read and a write. An object that
  the server stores or forwards keeps all its properties.
