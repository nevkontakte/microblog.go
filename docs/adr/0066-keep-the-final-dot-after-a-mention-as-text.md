# 66. Keep the final dot after a mention as text

Date: 2026-12-27

## Status

Accepted

## Context

Rulebook §3 tells the port to copy the behavior of the original, also where it is a
defect. The owner can decide to change a behavior before parity, and an ADR records each
change.

The pattern of a mention, `_MENTION_REGEX` in `app/source.py`, takes the dot at the end of
a sentence, as in `Hello @alice@example.com.`. `render_mention` removes the dot from the
mention and writes it after the link. When the actor of the mention is unknown, it loses
the dot: `@dan@unknown.test.` becomes `@dan@unknown.test`.

## Decision

The parser of mentions does not take a final dot. The dot stays text after the mention.
The pattern does not change, and the lookup of the actors still removes the dot itself, as
the original does.

## Consequences

- The renderer of mentions has no code for the dot.
- An unknown mention at the end of a sentence keeps its dot.
