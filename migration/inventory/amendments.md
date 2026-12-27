# Queued rulebook amendments

Amendments 1 to 21 were applied to `migration/RULEBOOK.md` and the inventory in this
change; the texts below are the record.

Prompt 02 queues these for the owner. The owner applies them to `migration/RULEBOOK.md`
between batches. Classifiers and reviewers don't.

1. **§4, name collisions inside one file.** `app/boxes.py` has `send_follow` and
   `_send_follow`. `tasks.py:416` calls `_send_follow` from `cmd/microblogpub`, so §4
   exports it as `SendFollow`, which collides with `send_follow`. Proposal: a private name
   that must be exported keeps a suffix that says how it differs, chosen in the inventory
   row (here `SendFollowNoNotify` or similar), and §4 lists each case. Source: inventory
   row `app/boxes.py` `_send_follow`. A second case: `app/indieauth.py` has
   `check_access_token` and `_check_access_token`, which both become `checkAccessToken` in
   `internal/web` even without an export (inventory row `app/indieauth.py` L429).
2. **§4, home of `AnyboxObject`.** The union of `InboxObject` and `OutboxObject` has no
   home. Proposal: an interface `AnyboxObject` in `internal/app/models.go`, next to the
   two structs. A function that returns it must return a nil interface, not a nil
   `*OutboxObject` in the interface. Source: inventory row `get_anybox_object_by_ap_id`.
3. **§2 Database, updates from SQL expressions.** At `app/boxes.py:1668-1670` and `:2121`,
   the source assigns a SQL expression to a column (`announces_count + 1`), not a value.
   The write-through rule's `session.Update` writes the Go struct's value, which can be
   stale. Proposal: add `session.Exec(ctx, sql, args...)` for these sites, with the
   expression in SQL
   (`UPDATE outbox SET announces_count = announces_count + 1 WHERE id = ?`), and leave the
   struct field unchanged, as SQLAlchemy does. Source: inventory rows `app/boxes.py` L1668
   and L2121.
4. **§2 HTTP, `HTTPError` headers.**
   `raise HTTPException(status_code=302, headers={"Location": ...})` at `app/admin.py:70`
   sends a redirect from a dependency. The rulebook's `web.HTTPError` has only `Status`
   and `Detail`. Proposal: add a `Header http.Header` field that the handler wrapper
   copies to the response. Source: inventory row `app/admin.py` L70.
5. **§2 Types and values, `str.lower()`.** Python's `str.lower()` differs from Go's
   `strings.ToLower` for some characters (U+0130, the final sigma; probed). Lower-cased
   hashtags federate (`app/source.py`, `markdownify`). Proposal: a row in §2:
   `str.lower()` on text that reaches output becomes `pyLower` (home: `internal/text`),
   which follows Python's Unicode case mapping. Source: inventory rows `app/source.py`
   (TEXT and route batches).
6. **§2 Control flow and errors, httpx's error classes, and the two HTTP error types.**
   Several sites catch `httpx.HTTPError`, `httpx.HTTPStatusError` or
   `httpx.TimeoutException`. The rulebook names no Go counterpart for them. The owner
   chose two separate types with names that say which side the error is on:

   - `web.ServerError`, which replaces the rulebook's `web.HTTPError`: an error that our
     server sends to its client (FastAPI's `HTTPException`). The handler wrapper writes
     its status and detail.
   - `ClientError{Response}`, in `internal/app/activitypub.go`: an error status that our
     HTTP client got from another server, returned where the source calls
     `raise_for_status()`. A `ClientError` that no translated `except` catches gives the
     plain 500 of amendment 9, never the remote's status.
   - `isHTTPError(err)`, next to it: true for a `ClientError` and for any transport error
     (`*url.Error`), as `except httpx.HTTPError` catches both.

   Then rename `web.HTTPError` to `web.ServerError` in the rulebook and in the inventory
   rows (32 of them). Source: inventory rows in `inventory.except-sonnet-4.tsv`; owner
   review on #40.

7. **§2 Database, statements outside a transaction.** `app/prune.py:32` runs `VACUUM`
   after the commit. SQLite rejects `VACUUM` inside a transaction, and the rulebook's
   `Session` begins one at its first statement. Proposal: a `database.ExecNoTx(ctx, sql)`
   on the connection pool for `VACUUM` only. Source: inventory row `app/prune.py` in
   `inventory.session-sonnet-1.tsv`.
8. **§2 Database, a failed write.** In the original, a failed flush puts the session into
   a "pending rollback" state. Every later flush, query and commit in that session fails,
   until a rollback. With write-through, a failed INSERT or UPDATE returns its error, but
   SQLite keeps the transaction usable, so later statements would succeed. A session runs
   one transaction at a time, but can run several in turn: it begins one at its first
   statement, as SQLAlchemy's autobegin does, and the next statement after a commit or a
   rollback begins the next. The outgoing worker, for example, keeps one session for its
   whole life (ADR 0019). Proposal: the failed state belongs to the current transaction.
   The `Session` holds that transaction in a private type with its first write error.
   Every later statement and `Commit` return that error, and only `Rollback` ends the
   failed transaction, as with SQLAlchemy's `PendingRollbackError`. The next transaction
   starts clean. Call sites keep calling the session, as the source calls `db_session`, so
   they stay one-to-one. The code between the failure and the next statement still runs,
   as in the original. Two sites depend on it:

   - `app/boxes.py:1524`: a Follow from an actor that already follows us. The duplicate
     `Follower` insert fails, and `except IntegrityError: pass` doesn't recover. The
     Accept reply then fails at its flush, so the original never sends an Accept for the
     duplicate Follow. Without this amendment, Go would send it.
   - `app/boxes.py:2480`: an Accept for an actor that we already follow. The duplicate
     `Following` insert fails at the next query, inside `_prefetch_actor_outbox`, after
     the GETs of the remote outbox. The original logs "Failed to prefetch outbox" and
     fails at the commit. Go must do the same GETs.

   A probe of SQLAlchemy 1.4 confirms the state: after a caught `IntegrityError`, the next
   flush and the next query both raise `PendingRollbackError`.

## From the joint audit

The joint audit (`migration/inventory/audit/`) queued amendments 9 to 20. An independent
verifier confirmed each one, or corrected it. Each item names its finding, where the
verifier's evidence is. "Then" names the inventory rows to update once the owner applies
the amendment.

9. **§2 HTTP, Middleware, where a 500 is written** (AUDIT-EXCEPT-1). In the original,
   Starlette's `ServerErrorMiddleware` writes the 500 for an uncaught exception. It sits
   outside `CustomMiddleware`, so that 500 has none of the security headers, and the
   access log shows `status_code=None`. The rulebook doesn't fix the layer order.
   Proposal:

   - From the outside, the layers are: the recover/500 layer, ProxyHeaders, the port of
     `CustomMiddleware`, the mux.
   - The handler wrapper writes only `web.ServerError` responses. For any other error, it
     panics with the error, without writing to the response.
   - The `CustomMiddleware` port logs its line in a `defer` (`status_code=None` when
     nothing was written) and doesn't recover.
   - The recover/500 layer recovers every panic. If the response hasn't started, it writes
     status 500, `Content-Type: text/plain; charset=utf-8` and the body
     `Internal Server Error`, with no other header. It logs the error at ERROR, as uvicorn
     logs "Exception in ASGI application".

   In §2, row "a bare KeyError/IndexError", "returns an error that becomes a 500 too"
   becomes "returns an error, which the handler wrapper passes to the recover/500 layer".

10. **§2 Control flow and errors, a panic in a worker** (AUDIT-EXCEPT-2). The rule says a
    worker "marks that message as failed", which one row reads as `is_errored` at once.
    The original sends every exception through its `except Exception`, which retries with
    backoff, and ADR 0019 already requires the same. Proposal: replace that sentence with:

    - Each worker recovers a panic where the source has `except Exception` for that
      message: around `save_to_inbox` (`incoming_activities.py:129`) and around the send
      (`outgoing_activities.py:258`).
    - It turns the panic into `fmt.Errorf("panic: %v", r)` and takes that handler's path
      exactly: log, roll back and reload (incoming only), store `err.Error()` in `error`
      (ADR 0023), `setNextTry`, then the source's commit.
    - Only `setNextTry` at `_MAX_RETRIES` sets `is_errored`.

    Then remove "a panic would mark the message as failed at once" from rows
    `app/boxes.py` L2047 and L2175.

11. **§2 HTTP, Client, httpx timeouts** (AUDIT-EXCEPT-6). httpx's timeout applies to each
    phase: connect, TLS handshake, write, and each socket read. `http.Client.Timeout`
    limits the whole exchange, so it would cut off the media proxy's streamed body after
    10 s, where the original keeps streaming. Proposal: translate `httpx.Timeout(t)` (the
    default is 5 s) as:

    - `net.Dialer{Timeout: t}` for the connect;
    - `Transport.TLSHandshakeTimeout` and `ResponseHeaderTimeout` set to `t`;
    - a read deadline of `t` on each body read, from a reader wrapper that resets a timer
      on each `Read` and cancels the request when it fires.

    Never set `http.Client.Timeout`. `httpx.AsyncHTTPTransport(retries=n)` retries a
    failed connect `n` times. The timeout error keeps `Timeout() == true`, so the rows for
    `except httpx.TimeoutException` still match it.

12. **§2 Control flow and errors, `except Exception` and cancellation** (AUDIT-EXCEPT-8).
    The original's `except Exception` blocks swallow errors on purpose, for optional work:
    for example, `fetch_actor` logs a failed refresh and returns the cached actor
    (`app/actor.py:254-265`). There are 12 such blocks on the incoming worker's path. The
    Go catch-alls do the same for every error, as the rule already says. The one exception
    is cancellation. When `wait_for(save_to_inbox(...), timeout=60)` expires
    (`incoming_activities.py:115`), Python cancels the task, and `CancelledError` is not
    an `Exception`, so no `except Exception` catches it: it reaches the worker, which
    takes its timeout path. In Go, an expired context is an ordinary error, which a
    catch-all would swallow. Proposal: the §2 row for `except Exception` becomes
    `if err != nil && ctx.Err() == nil { log; continue }`, and an error with
    `ctx.Err() != nil` is returned unchanged. A function run under the limit, such as
    `saveToInbox`, also tests `ctx.Err()` before it returns nil, and returns the context
    error if the limit expired, so that no caller has to test it separately. The worker
    then sees the context error and takes its timeout branch, as in the original. The same
    holds at shutdown.
13. **§1 Jinja2, a None that Jinja prints** (AUDIT-NONE-9). `{{ x }}` with `x` None prints
    the text `None`. Two rows disagree on whether the Go template does the same. Proposal:
    the Go template prints `None` for nil too, with a `BUG(port):` marker. A template that
    tests the value first stays as it is. Then rows `app/actor.py` L120 and
    `app/utils/indieauth.py` L25 follow it, as row `app/ap_object.py` L255 does.
14. **§2 Types and values, nil lists in JSON columns** (AUDIT-NONE-10). The list rule says
    nil and empty are the same. But a nil slice reaches a nullable JSON column as SQL
    NULL, where the original stores `[]`, against ADR 0017's "same values". Proposal: nil
    and empty stay the same unless the source tells `None` from `[]`, or the slice reaches
    a nullable JSON column. A function whose result can reach such a column starts from
    `[]T{}` where the source starts from `[]`. A form list read with `getlist` is made
    non-nil before it is stored.
15. **§4 Collisions, the two Actor types** (AUDIT-NONE-12). The home table puts a type
    `Actor` in both `internal/app/models.go` and `internal/app/actor.go`, which can't
    compile in one package. Proposal: `app/actor.py`'s `Actor` (the base class) becomes
    the interface `BaseActor`, as `app/models.py:26` already names it. The model keeps
    `Actor`. A parameter typed `Actor` or `Actor | None` in the source is `BaseActor` (a
    nil interface for `None`), never `*BaseActor`. Then update rows `app/ap_object.py`
    L317 and `app/boxes.py` L977, L1327, L1811, L1896, L2112, L2214.
16. **§2 Types and values, Unicode classes in regular expressions** (AUDIT-REST-1).
    Python's `\w`, `\d` and `\s` are Unicode-aware; RE2's are ASCII only. With ASCII
    classes, `#café` would become the tag `caf`, and `slugify("Über uns")` would give
    `ber-uns`. Proposal: translate each class to Unicode classes, which a probe of every
    code point in the original's venv confirms exactly:

    | Python | Go                                     |
    | ------ | -------------------------------------- |
    | `\w`   | `[\p{L}\p{N}_]`                        |
    | `\d`   | `\p{Nd}`                               |
    | `\s`   | `[\t\n\v\f\r\x{1c}-\x{1f}\x{85}\p{Z}]` |

    Inside a bracket expression, the parts go in directly: `[\d\w]` is
    `[\p{Nd}\p{L}\p{N}_]`. Only `\s` has no single Unicode class, so `internal/text` names
    its part once as `PySpace` (`\t\n\v\f\r\x{1c}-\x{1f}\x{85}\p{Z}`). Never copy `\w`,
    `\d` or `\s` from a Python pattern unchanged. RE2 has no Unicode `\b`; its one use,
    `_URL_REGEX` (`app/source.py:26`), gets an inventory row with a hand-written boundary
    test. Characters newer than Python's Unicode 14.0 may match differently: ADR 0024
    tolerates that.

17. **§1, NFKC normalization in slugify** (AUDIT-REST-2). `slugify` normalizes to NFKC,
    and the slug federates in the Article URL. No §1 row allows a module for it. Proposal:
    a §1 row for `golang.org/x/text/unicode/norm`, for `slugify` only. Then add an
    inventory row for `app/utils/text.py` `slugify`: `norm.NFKC.String`, `pyLower`, the
    classes of amendment 16, then `strings.Trim(value, "-_")`. Go's Unicode tables (15.0)
    are newer than Python 3.11's (14.0), so a title with a character added in 15.0 can get
    another slug. The owner tolerates that: ADR 0024.
18. **§2 HTTP, Middleware, a malformed body** (AUDIT-REST-3). FastAPI parses the body
    before every dependency (`fastapi/routing.py:186-214`), so a malformed form gets 400
    before the session or 0-RTT checks run. With those checks as middleware (ADR 0018),
    the port answers such a request with 302 or 425 instead. The owner tolerates that
    difference (ADR 0025): no browser sends a malformed body, and matching it would need a
    body parse outside the middleware chain. Proposal: no rule change. Each middleware
    checks its own input; the handler parses the body and gives the 400.
19. **§2 HTTP, Middleware, a missing CSRF token** (AUDIT-REST-4). In the original, a
    missing or empty `csrf_token` is reported in one 422 together with the route's other
    missing fields, CSRF first. The owner chose not to reproduce that merge (ADR 0025):
    each layer checks its own input and refuses on its own. Proposal: the CSRF middleware
    answers a missing or empty token with FastAPI's 422 body for that one field
    (`{"detail":[{"loc":["body","csrf_token"],"msg":"field required","type":"value_error.missing"}]}`),
    and an invalid token with 403, as now. The route's own validation then reports only
    its own fields. The difference: a request that lacks the token and another field lists
    only the token. Then update row `app/admin.py` `login_validation`, whose step (1)
    describes the merge.
20. **§2 Code blocks, the lexer table** (AUDIT-REST-8). `get_lexer_by_name` looks up
    lower-cased aliases, not lexer names, so a table keyed by lexer names gives another
    `data-microblogpub-lexer` attribute in federated Note content. Proposal: the table
    maps each Pygments alias, lower-cased, to its lexer's first alias. The first lexer in
    Pygments' `LEXERS` order wins a shared alias. Look up `strings.ToLower(language)`; an
    empty language has no attribute. Generate the table from Pygments 2.15.1, the version
    in the original's `poetry.lock`.
21. **§2 HTTP, Client, content encodings** (found while answering the owner's review
    question on #40). The original's httpx client sends
    `Accept-Encoding: gzip, deflate, br` on every request and decodes all three, because
    the original depends on Brotli (`pyproject.toml:44`; probed in its venv: httpx 0.23.0
    lists `identity`, `gzip`, `deflate` and `br`). Go's `http.Transport` sends
    `Accept-Encoding: gzip` and decodes only gzip. The owner chose Go's default (ADR
    0027). Proposal: a row in §2 HTTP, Client: keep `http.Transport`'s default
    compression. Don't set `Accept-Encoding`, and don't decode `deflate` or `br`: a server
    that honours the header sends gzip or no encoding. The §1 row for Brotli stays "none".
    Row `app/main.py` L1433 already says so.
