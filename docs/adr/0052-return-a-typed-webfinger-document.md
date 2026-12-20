# 52. Return a typed WebFinger document

Date: 2026-12-19

## Status

Accepted

## Context

Rulebook §0 lets the port differ from the original only when the owner approves the
difference and an ADR records it.

`webfinger` of `app/webfinger.py` returns the JSON document of an account as it is. Its
callers read `links` and the values of each link, and they fail or return the value as it
is when the document has another form. In the review of
[#67](https://github.com/nevkontakte/microblog.go/pull/67), the owner asked for a typed
result in place of a raw map.

## Decision

`Webfinger` of `internal/webfinger` decodes the document into a `Resource`, with string
fields. This gives another result than the original for a document of another form:

- A document without `links` gives no link. The original raises `KeyError`.
- A value of a link that is not a string, or `links` that is not a list, gives an error.
  The original returns a non-string value as it is, and the caller then fails on it, or
  ignores the link.

A test (ADR 0037, ADR 0047) that covers one of these inputs asserts the port's result.

The lookups of `get_actor_url` and `get_remote_follow_template` are methods of `Resource`:
`ActorURL` and `RemoteFollowTemplate`. They and the "lrdd" lookup of a host-meta document
use one helper that finds the first link with a relation and a media type.

## Consequences

- The callers of `Webfinger` get a typed result, and do not parse the JSON again.
- A remote server that sends an odd WebFinger document gets an error from the port, where
  the original sometimes ignored the odd value.
