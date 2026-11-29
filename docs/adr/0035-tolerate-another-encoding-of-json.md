# 35. Tolerate another encoding of JSON

Date: 2026-11-29

## Status

Accepted

## Context

Python writes the keys of a `dict` in insertion order. `encoding/json` writes the keys of
a map in sorted order. So the actor document and every other JSON document that the port
writes has its keys in another order than the original's
(`migration/stress-test/amendments-round2.md`, T8).

Two more differences are in the bytes only:

- httpx sends a JSON request body (`json=payload`, for example the activities that `post`
  in `app/activitypub.py` delivers) as Python's `json.dumps` writes it by default: a space
  after `,` and `:`, and each non-ASCII character as `\uXXXX`. Starlette's `JSONResponse`
  writes compact JSON with UTF-8 characters, as `encoding/json` does.
- `encoding/json` always escapes U+2028 and U+2029. Python does not.

JSON objects have no order, and a JSON parser reads all these forms as the same value (RFC
8259). The receivers of ActivityPub, IndieAuth and Micropub JSON read it by key. The judge
already compares JSON with sorted keys (`internal/judge/wire.go`).
[0017](0017-access-sqlite-through-database-sql.md) made the same choice for the JSON
columns of the database. Exact order would need an ordered map type for every JSON value
that the port writes. The owner approved the order of keys in the review of
[#45](https://github.com/nevkontakte/microblog.go/pull/45). The spaces and the escapes are
for the owner's approval in the PR of this ADR.

## Decision

- The keys of a JSON object that the port sends can be in another order than the
  original's.
- The spaces between tokens and the escapes of characters can differ from the original's.
  The port writes all JSON with `encoding/json` and `SetEscapeHTML(false)`.
- All keys and values stay the same.
- A signature or a digest covers the bytes that the port sends, so it stays valid.

## Consequences

- The JSON bytes on the wire differ from the original's. A receiver that compares bytes,
  not values, sees the difference. No such receiver is known.
- The port writes JSON with `encoding/json`, with no ordered map type.
