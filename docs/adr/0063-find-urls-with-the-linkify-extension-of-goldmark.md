# 63. Find URLs with the Linkify extension of goldmark

Date: 2026-12-26

## Status

Accepted

## Context

`app/source.py` renders a post with mistletoe and three span tokens of its own: URLs,
mentions and hashtags. mistletoe gives these tokens a precedence of their own. For
example, emphasis that ends in a URL replaces the URL, and a hashtag that starts in a URL
and ends after it also replaces the URL.

The first port copied this precedence in about 300 lines: a URL matcher with Python's
Unicode `\b`, a copy of goldmark's delimiter logic for emphasis, and a step that changes
the alternative text of images. In the review of
[#93](https://github.com/nevkontakte/microblog.go/pull/93), the owner found this code too
complex for what it does.

goldmark has the Linkify extension. It finds URLs in text, and it takes our own pattern
and protocols. It follows the CommonMark rules for emphasis, and it finds no URL in the
text of a link or in the alternative text of an image. The differences from mistletoe
occur only in uncommon input.

## Decision

The port finds URLs with goldmark's Linkify extension, with these options:

- the pattern of `_URL_REGEX`, with Go's `\b`
- the protocols `http:` and `https:` only
- no `www.` links and no email links, because the original has neither

The parsers of mentions and hashtags also find no token in the text of a link or of an
image, as Linkify does.

The known differences from the original:

- A URL starts only after a space, at the start of a line, or after `*`, `_`, `~` or `(`.
  `xhttp://a.com` stays text.
- A final `.`, `,`, `:`, `?`, `!`, `*`, `_`, `~` or an unbalanced `)` is not part of the
  URL. `see http://a.com.` links `http://a.com`.
- Go's `\b` is ASCII. `https://ex.comé` links `https://ex.com`. The original finds no URL.
- Emphasis follows CommonMark. In `http://a.com/_foo bar_`, the URL is
  `http://a.com/_foo`, and ` bar_` is text.
- A `%` in a URL that does not start an encoded byte becomes `%25` in the `href`.
- A URL keeps its own `#` and `@`. A hashtag or a mention never replaces a part of a URL.
- The text of a link and the alternative text of an image get no URL, mention or hashtag.
  The original puts a link in a link, and fails for a token in alternative text.
- `\#tag` and `\@user@host` are text, as CommonMark escapes them. The original writes a
  backslash and a hashtag or a mention.
- A `<...>` autolink in alternative text is removed, as goldmark does.

## Consequences

- `internal/app/source.go` has no URL matcher, no delimiter logic and no step for
  alternative text. It is about 300 lines shorter.
- `Hashtagify` cannot fail, so it keeps the signature of its declaration.
- A new post with one of these inputs gets other HTML than in the original. Posts already
  in the database keep their stored HTML.
- The inventory row for `_URL_REGEX` and rulebook §2 no longer ask for a hand-written
  matcher.
