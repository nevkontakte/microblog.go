# Parse the content of a post as an HTML fragment

Status: open, for after parity. Asked by the owner in the review of batch 2
([#52](https://github.com/nevkontakte/microblog.go/pull/52)).

The original parses the HTML content of a post as a full document (BeautifulSoup with
html5lib) and keeps only the children of `body`. The port does the same with `html.Parse`
in `privacyreplace.ReplaceContent`, because the translation is one to one (ADR 0009). A
full parse moves the elements that go in `head` to `head`, for example a `<meta>`,
`<link>` or `<title>` at the start of the content, so they are not in the result. A
fragment parse (`html.ParseFragment` with a `body` context) keeps them.

After parity:

1. Find what the ActivityStreams specification says about the HTML of `content`.
2. Find how other fediverse software parses and sanitizes such content, for example
   Mastodon.
3. Select a full parse or a fragment parse, and use it in all places where the port parses
   the content of a post (for example `privacyreplace`, `highlight` and the inline images
   of `templates`).
