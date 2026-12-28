# 80. Escape the custom emoji of remote content

Date: 2026-12-28

## Status

Accepted

## Context

Rulebook §2, "Rules from the kit", tells the port to copy a defect of the original and
mark it `BUG(port)`. The owner can decide, case by case, to fix a defect before parity
when no test depends on it. An ADR records each such fix
([0075](0075-skip-the-links-that-do-not-resolve-in-a-webmention-source.md)).

A remote object can have `Emoji` tags. Each tag has a name, such as `:blob:`, and the URL
of an image. `_replace_custom_emojis` of `app/templates.py` runs after bleach. It replaces
each name in the HTML string with an `img` element. It writes the name and the URL into
the element without escapes. It also replaces a name in attributes, not only in text. A
remote server controls the tags and the content. So it can add any HTML to our page. With
the content `:a" onmouseover="alert(1):` and a tag of the same name, the original writes
an `img` element with an `onmouseover` handler.

The default Content-Security-Policy of the original stops inline scripts, but not the
markup. An owner can also set a policy that allows inline scripts. No judge scenario and
no test of the original uses a name with such characters. In the review of
[#139](https://github.com/nevkontakte/microblog.go/pull/139), the owner asked to fix the
defect now.

## Decision

`replaceCustomEmojis` in `internal/templates/templates.go` parses the sanitized content.
It replaces a name only in a text node. It adds each image as an `img` node, and
`html.Render` writes the HTML with escapes.

## Consequences

- A name of a custom emoji cannot add markup or a handler to a page.
- A name in an attribute, such as the `title` of a link, stays text. The original puts an
  image into the attribute, which breaks the element.
- A name with `<` or `&` now shows its image. The original does not find such a name
  in the sanitized HTML, because bleach writes these characters as references.
- A page with custom emoji costs one more parse of the content.
- `replaceCustomEmojis` has no `BUG(port)` marker. Its test asserts the port's result.
