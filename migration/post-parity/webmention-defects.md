# Correct two defects of the Webmention endpoint

Status: open, for after parity (markers: `BUG(port)` in `WebmentionEndpoint`,
`internal/web/webmentions.go`). Asked by the owner in the review of batch 18
([#132](https://github.com/nevkontakte/microblog.go/pull/132)).

## A source that answers 404 or 410

When a source page answers 410, the receiver should delete the Webmention that it stored
for the page (W3C Webmention, "Updating existing Webmentions"). The original treats a 404
as a 410.

`webmention` in `app/webmentions.py` catches `URLNotFoundOrGone` and sets
`is_webmention_deleted`, but then it reads `data_and_html`, which has no value. So it
raises `UnboundLocalError`, and the answer is a 500. The branch that deletes the stored
Webmention never runs: it marks the row as deleted, reverts the side effects, adds a
`DELETED_WEBMENTION` notification, and answers 200 with `{}`. The judge scenario
`webmention__gone_source` records the 500.

After parity, when the fetch of the source gives 404 or 410, do not examine the page, and
run the branch that deletes the stored Webmention. Update the scenario
`webmention__gone_source`, because the answer changes from 500 to 200.

## The unique index on the source

The initial Alembic migration of the original makes a unique index on `webmention.source`
(line 291). The endpoint looks for a stored Webmention by its source and its target. So a
page that mentions two local objects gives a 500 for the second one: the insert of its row
fails on the index.

After parity, replace the index with a unique index on `source` and `target`. This changes
the schema of the database, so it needs an ADR. The port must still open a database of the
original, and change its index once.
