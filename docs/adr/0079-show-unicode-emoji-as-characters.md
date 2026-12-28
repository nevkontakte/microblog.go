# 79. Show Unicode emoji as characters

Date: 2026-12-28

## Status

Accepted

## Context

The original replaces each Unicode emoji with a Twemoji image in two places:

- The filter `clean_html` (`app/templates.py:312-336`) calls `_emojify` last. `_emojify`
  changes only a local object: a post, a profile field or the name of the local actor. The
  content of a remote object keeps its characters.
- The emoji picker of the admin page "new" (`app/templates/admin_new.html:46`) shows each
  emoji of the configuration as an image. `app/static/new.js` inserts the `alt` attribute
  of the image that the owner clicks.

`_emojify` finds the emoji with `emoji.replace_emoji` of emoji 1.7.0. The image is
`/static/twemoji/<code points>.svg`. `inv install` downloads the SVG files of Twemoji
14.0.2 into `app/static/twemoji/` (`tasks.py:150-166`). The original gives no reason for
the replacement. It came with the custom emoji, in June 2022.

A port of `replace_emoji` needs the list of all emoji of emoji 1.7.0: a generated table of
4,710 lines, and the license notices of emoji and of Unicode. Go and `golang.org/x/text`
have no emoji data. Also, the original gives a broken image for an emoji with the
variation selector U+FE0F, because the file name keeps the selector and Twemoji does not.
For example, "❤️" gives `2764-fe0f.svg`, which does not exist.

The replacement is rendering only. The stored and federated content keeps the characters,
so wire and on-disk compatibility do not depend on it. Each common device can show the
characters today. An owner who wants one look for the local pages can use an emoji font in
the CSS.

## Decision

The port shows a Unicode emoji as a character, also in local content. It does not port
`_emojify`, `_replace_emoji`, `config.EMOJI_TPL` or `emoji.replace_emoji`, and it does not
download Twemoji. The owner decided this in the review of #138.

The emoji picker inserts the character of the element that the owner clicks, not the `alt`
attribute of an image. The port of `admin_new.html` and `new.js` makes this change.

This replaces the emoji part of the line "html2text, emoji, humanize" in
[0020](0020-adopt-the-go-dependency-set.md). The custom emoji (`:name:`) do not change.
They stay images.

## Consequences

- The port needs no emoji table, no emoji or Unicode license notice, and no Twemoji files.
- A local page shows the emoji font of the reader's device, as a remote post does in the
  original. The look can differ between devices.
- No local page shows a broken image for an emoji with U+FE0F.
- The judge scenario `emoji_note_with_emoji` checks that the page contains the emoji, not
  the URL of a Twemoji image. The page of the original contains the emoji in the `alt`
  attribute of the image, so the scenario passes on both implementations.
