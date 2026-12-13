# Store the rendered HTML of each object

Status: open, for after parity. Asked by the owner in the review of batch 3
([#59](https://github.com/nevkontakte/microblog.go/pull/59)).

`_clean_html` in `app/templates.py` makes the HTML of an object for each page view, in
steps: `highlight`, `_update_inline_imgs`, `privacy_replace.replace_content`,
`bleach.clean` and the emoji. Only `highlight` has a cache, and it keeps the last 256
posts in memory. After a restart, or for older posts, each view does all the steps again.
Highlighting alone costs 0.2 ms to 4 ms for a typical code block, and up to 180 ms for a
full source file (benchmark in
[#59](https://github.com/nevkontakte/microblog.go/pull/59)).

After parity, store the HTML that `_clean_html` makes for an object in the database, when
the port saves the object. Show the page from the stored HTML, and remove the cache of
`internal/highlight`. Three points need a design:

1. **Schema.** A new column or table changes the database file. The port must still open a
   database of the original, and fill the HTML of its existing objects. This needs an ADR.
2. **Invalidation.** Make the HTML again when an `Update` activity changes the object, and
   when a setting that `_clean_html` reads changes: `privacy_replace`, the custom emoji,
   the base URL.
3. **Values that change with time.** `_update_inline_imgs` writes media proxy URLs, and
   their signature expires (`internal/media`). Store the HTML without these URLs, and add
   them when the page is shown, or sign them with no expiry.
