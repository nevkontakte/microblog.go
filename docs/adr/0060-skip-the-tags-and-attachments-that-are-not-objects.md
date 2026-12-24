# 60. Skip the tags and attachments that are not objects

Date: 2026-12-24

## Status

Accepted

## Context

Rulebook §3 tells the port to copy a defect of the original and mark it `BUG(port)`. The
owner can decide to fix a defect before parity, and an ADR records each such fix
([0051](0051-fix-the-defects-of-the-webfinger-lookup.md)).

The `tag` and `attachment` lists of an ActivityPub actor or object can hold a link, and a
link can be an IRI string. The original reads these lists in two places:

- **The actor** (`app/actor.py`). The properties `tags` and `attachments` keep such an
  item.
  - The template filter `clean_html` renders the name and the summary of the actor. It
    reads the custom emoji in `_replace_custom_emojis` (`templates.py:373-374`), which
    calls `tag.get("type")`. A string has no `get`, so each page that shows the name of
    the actor fails with a 500.
  - The templates read `prop.type` of an attachment. Jinja gives `Undefined` for a string,
    so the profile shows an empty entry.
  - `_actor_hash` calls `attachment.get("type")`, so a refresh of the actor fails, and the
    server keeps the saved actor.
- **The object** (`app/ap_object.py`). The property `tags` keeps such an item, and
  `_replace_custom_emojis` fails on it as above. The property `attachments` calls
  `obj.get("type")`, so it fails on such an item.

`[]RawObject` cannot hold an item that is not an object. Before this decision, the port
returned an error for such an item, with a `BUG(port)` marker, or skipped it with a
comment. In the review of [#85](https://github.com/nevkontakte/microblog.go/pull/85), the
owner decided how the port handles such items.

## Decision

The port skips a tag or an attachment that is not an object, and logs a warning for it.
One function, `objectItems`, reads such a list for all callers:

- `ActorObject.Tags` and `ActorObject.Attachments`.
- `ObjectData.Tags`, which no longer returns an error.
- `ObjectData.Attachments`. It still returns an error for an attachment that is not valid.
- `ActorHash`, which reads the attachments with `Attachments`.

## Consequences

- A page that shows an actor or an object with such a tag works. In the original, it fails
  with a 500.
- A profile or an object with such an attachment shows the other attachments. The
  templates can differ from the original (CLAUDE.md, hard requirements), so this is not a
  difference that a test must assert.
- The hash of an actor ignores such an attachment, so the server refreshes the actor.
- The log shows each skipped item, so an operator can see that a server sends such items.
