# 65. Render autolinks with the renderer of goldmark

Date: 2026-12-27

## Status

Accepted

## Context

Rulebook §3 tells the port to copy the behavior of the original, also where it is a
defect. The owner can decide to change a behavior before parity, and an ADR records each
change.

`render_auto_link` in `app/source.py` writes each autolink as
`<a href="URL" rel="noopener">URL</a>`. It also renders mistletoe's `<...>` autolinks, and
it writes `<foo@bar.test>` as a link to `foo@bar.test`, without `mailto:`.

To copy this, the port needed a renderer of its own. goldmark's renderer writes the
attributes of an autolink node, and it adds `mailto:` to an email autolink.

## Decision

Autolinks use goldmark's renderer. A step after the parser gives each autolink the
attribute `rel="noopener"`.

## Consequences

- The port has no renderer of its own for autolinks.
- An email autolink links to `mailto:foo@bar.test`, where the original links to
  `foo@bar.test`.
- Posts already in the database keep their stored HTML.
