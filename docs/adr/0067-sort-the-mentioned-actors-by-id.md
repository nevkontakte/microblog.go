# 67. Sort the mentioned actors by ID

Date: 2026-12-27

## Status

Accepted

## Context

Rulebook §3 tells the port to copy the behavior of the original. The owner can decide to
change a behavior before parity, and an ADR records each change.

`markdownify` in `app/source.py` returns the mentioned actors in the order of their first
mention, which a Python dict keeps. This order becomes the order of `to` or `cc` in the
activities that federate. A Go map has no order, so the port needed a map and a slice.

ActivityStreams 2.0 does not give `to` and `cc` an order. In JSON-LD, an array is a set
unless the context declares it as a list, and the ActivityStreams context does not. Linked
Data signatures sign a form without order. Mastodon, Pleroma and the original read the
recipients as a set.

## Decision

`Markdownify` returns the mentioned actors sorted by ID. The lookup of the actors returns
only a map.

## Consequences

- An activity with mentions lists its recipients in another order than the original. A
  receiving server reads the same set.
- A test of an activity compares its recipients in the sorted order.
