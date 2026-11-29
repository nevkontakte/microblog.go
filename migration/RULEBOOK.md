# Translation Rulebook: Python (microblog.pub) → Go

> **The meta-rule: if two agents could answer a question differently, the answer goes in
> this file.** Every implementer, reviewer and fixer reads this document before they touch
> code. It is read-only inside any loop. Amendments are queued for the owner and applied
> between batches.

Read this whole document before you write any code. It cites the ADRs in `docs/adr/`. An
ADR explains a decision. This file states the rule that follows from it.

Status: **draft** (step 1). The gap inventory (prompt 02) and the stress test (prompt 03)
amend it.

## 0. Scope and posture

- **Structure-preserving, one-to-one** ([0009](../docs/adr/0009-translate-one-to-one-before-refactoring.md)).
  One Python file becomes one Go file, at the path that `migration/depmap/layout.tsv`
  names. Each Python function becomes one Go function with the same name (§4), the same
  parameters in the same order, and the same control flow. Classes keep their methods.
  You are translating, not improving. Refactors wait for parity.
- **No new functions.** A translation adds no function that the source doesn't have. The
  only exception is a helper that §2 lists for a Python behavior. When the source repeats
  a block of code, the translation repeats it too. Don't rename a function or change the
  order of its parameters.
- **Cheap-referee variant.** `go vet ./...` runs inside every unit's loop
  ([0002](../docs/adr/0002-follow-the-migration-kit-process.md)). A draft that doesn't
  vet is not done. `go build` is allowed too. `go test` stays out of the loops.
- **The original is the spec.** When this file and the original disagree on behavior,
  the original wins. When the original is wrong, the BUG rule (§2) applies.
- **No tolerated differences without approval.** Some differences from the original's
  output may be harmless, for example ones that a human user can't notice. The port may
  keep such a difference, and the judge may normalize it, only with the owner's explicit
  approval and an ADR for that case. Until then, the port matches the original.
- **Fidelity before speed.** A slow translation that is faithful is fine. Mark it
  `PERF(port):` with one line on the fast version, and move on.
- **Readable Go** ([0012](../docs/adr/0012-write-code-for-human-readers.md)). Write for a
  human reader. Handle every error. Keep names short and clear.
- **Out of scope:** the files that ADR 0016 excludes, the Python customization hooks
  ([0004](../docs/adr/0004-drop-python-customization-hooks.md)), and developer-only `inv`
  tasks.

## 1. Ecosystem: what we use and what we ban

[0020](../docs/adr/0020-adopt-the-go-dependency-set.md) records the choices. A module that
isn't in this table is banned. Add a row (an amendment) before you import anything else.

| Python | Go | Rule |
|---|---|---|
| asyncio, `async`/`await` | plain functions, goroutines | No async runtime. See §2, "Async". |
| FastAPI, Starlette, uvicorn, asgiref, python-multipart | `net/http` | [0018](../docs/adr/0018-serve-http-with-the-standard-library.md). `http.ServeMux` with method and path patterns. No web framework. |
| httpx (HTTP/1.1 and HTTP/2) | `net/http` client | [0018](../docs/adr/0018-serve-http-with-the-standard-library.md). Clients are built by `internal/httpclient` ([0028](../docs/adr/0028-put-the-http-client-in-its-own-package.md)). See §2, "HTTP client". |
| SQLAlchemy 1.4 (async ORM), aiosqlite | `database/sql` + `modernc.org/sqlite` | [0017](../docs/adr/0017-access-sqlite-through-database-sql.md). Hand-written SQL. No ORM, no query builder. See §2, "Database". |
| alembic | `internal/database/migrations` | [0017](../docs/adr/0017-access-sqlite-through-database-sql.md). The old migrations aren't ported. |
| Jinja2 | `html/template` | Templates may differ if the design is kept ([0003](../docs/adr/0003-keep-wire-and-disk-compatibility.md)). Jinja filters and globals become a `template.FuncMap`. Embedding per [0005](../docs/adr/0005-embed-templates-with-wholesale-override.md). Jinja prints `{{ x }}` with `x` None as the text `None`. The Go template prints `None` for nil too, and marks the site `BUG(port):`. A template that tests the value first stays as it is. |
| pydantic | structs + explicit validation | See §2, "Models". |
| pycryptodome (RSA) | `crypto/rsa`, `crypto/x509`, `crypto/sha256` | PKCS#1 v1.5 signatures, PKCS#1 PEM keys. |
| bcrypt | `golang.org/x/crypto/bcrypt` | Reads the existing `$2b$` hashes. |
| itsdangerous `URLSafeTimedSerializer` | hand-written in `internal/config` | Byte-identical tokens, so admin sessions survive the swap. See §2, "Signed tokens". |
| tomli, tomli-w | `github.com/BurntSushi/toml` | Reads and writes `data/profile.toml`. |
| mistletoe | `github.com/yuin/goldmark` | [0021](../docs/adr/0021-render-markdown-with-goldmark.md). The HTML must equal mistletoe's for the same input. |
| Pygments | `github.com/alecthomas/chroma/v2` | Lexer lookup by alias, and highlighting in templates. See §2, "Code blocks". |
| bleach | `github.com/microcosm-cc/bluemonday` | The policy reproduces bleach's allowed tags, attributes and protocols from `app/templates.py`. |
| bs4 + html5lib | `golang.org/x/net/html` | Parse and walk the tree directly. No CSS-selector library. |
| mf2py | `willnorris.com/go/microformats` | |
| PyLD | `github.com/piprate/json-gold` | [0015](../docs/adr/0015-use-json-gold-for-ld-signatures.md). Contexts come from the captured copies, never the web. |
| Pillow | `image`, `image/jpeg`, `image/png`, `image/gif`, `golang.org/x/image/webp`, `golang.org/x/image/draw` | Decode and resize. |
| Pillow (WebP encoding) | `github.com/gen2brain/webp` | The standard library has no WebP encoder. This module needs no cgo. The lossy re-encodes of uploads and of the media proxy's resized images may differ within a pixel threshold ([0022](../docs/adr/0022-allow-lossy-image-re-encodes-to-differ.md), [0031](../docs/adr/0031-apply-the-image-threshold-to-proxy-thumbnails.md)). |
| Pillow `Image.thumbnail((n, n))` | hand-written size, then `golang.org/x/image/draw` | The size follows Pillow's `round_aspect`: for the scaled side, take the floor or the ceiling, whichever gives the smaller error in the aspect ratio, and at least 1. Never truncate. A 1000 × 667 image becomes 740 × 494. |
| blurhash-python | `github.com/buckket/go-blurhash` | The hash must equal Python's for the same image (inventory). |
| `unicodedata.normalize("NFKC", …)` | `golang.org/x/text/unicode/norm` | For `slugify` (`app/utils/text.py`) only. The slug federates in the Article URL. Go's Unicode tables (15.0) are newer than Python 3.11's (14.0), so a title with a character added in 15.0 can get another slug ([0024](../docs/adr/0024-tolerate-unicode-version-differences.md)). |
| feedgen | `encoding/xml` | Hand-written RSS and Atom. The judge compares feeds as XML trees. `content:encoded` and `description` are escaped text (`&lt;p&gt;`), not CDATA, as feedgen 0.9.0 writes them. |
| html2text | hand-written over `golang.org/x/net/html` | Only templates use it. |
| emoji | hand-written | Only templates use it. |
| humanize | `github.com/dustin/go-humanize` | Only templates and `stats` use it. |
| python-dateutil | `time` | `time.Parse` with the layouts that the call sites need. |
| cachetools (`LFUCache`, `TTLCache`) | hand-written in the package that uses it | A map with a mutex, and the same size and TTL. |
| Pebble (process pool with timeout) | `context.WithTimeout` + goroutine | |
| loguru | `log/slog` | Same messages and levels. See §2, "Logging". |
| uvicorn `ProxyHeadersMiddleware` | hand-written in `internal/web/middleware` | Port uvicorn 0.18.3's `middleware/proxy_headers.py`. See §2, "HTTP". |
| invoke | `flag` + subcommands in `cmd/microblogpub` | [0019](../docs/adr/0019-run-the-server-and-the-workers-in-one-process.md). Subcommand names are the `inv` task names, except the two worker tasks, which become flags of `serve`. |
| prompt-toolkit | `bufio` + `golang.org/x/term` | |
| tabulate | `text/tabwriter` | |
| supervisor, Brotli, greenlet, boussole, libsass | none | One process ([0019](../docs/adr/0019-run-the-server-and-the-workers-in-one-process.md)). `net/http` handles compression, with its default encodings only ([0027](../docs/adr/0027-keep-go-default-content-encodings.md); §2, "HTTP"). SCSS is gone ([0011](../docs/adr/0011-replace-scss-with-plain-css.md)). |

Banned everywhere: cgo, `unsafe`, `reflect` outside `encoding/*`, global `init()` functions
that read files or the network, and any web framework, ORM or dependency-injection
library.

## 2. Constructs with no equivalent: one canonical mapping each

Every Python construct that Go lacks gets exactly one translation. An implementer who
invents a second mapping for a listed construct breaks a rule. A reviewer who sees an
unlisted construct flags it for this table.

### Types and values

| Python | Go | Notes |
|---|---|---|
| `None` for "no value" of a scalar or struct | pointer (`*T`) when the value can be absent in the source | Never a sentinel value (`""`, `0`, `-1`) for "absent", unless the source uses that sentinel. |
| `str \| None` field from a nullable DB column | `*string` in the row struct | `sql.NullString` only inside the scan code of `internal/database`. |
| `RawObject` (`dict[str, Any]`) | `app.RawObject`, `type RawObject = map[string]any` | An alias, so packages below `app` use `map[string]any` directly. JSON numbers decode as `float64`. Use the `json.Number` decoder only where the source compares integers (inventory). |
| a `RawObject` that Go code builds | only the types that `encoding/json` makes for `any` | `string`, `float64`, `bool`, `nil`, `[]any` and `RawObject`. An integer constant from the source can stay an `int`. Never put a `[]string`, a `[]RawObject`, a pointer or a struct in a `RawObject`: the code that reads it, for example the port of `as_list`, checks for the JSON types only. |
| `dict` with fixed keys, used as a record | a struct | |
| `dict` iterated where order matters (output, wire, templates) | a slice of pairs, or keys sorted as the source's insertion order requires | Python dicts keep insertion order. Go maps don't. The inventory lists each site. |
| `list[T]` | `[]T` | `nil` and empty are the same, with two exceptions: the source tells `None` from `[]`, or the slice reaches a nullable JSON column, where `nil` is SQL NULL and the original stores `[]` ([0017](../docs/adr/0017-access-sqlite-through-database-sql.md)). A function whose result can reach such a column starts from `[]T{}` where the source starts from `[]`. A form list read with `getlist` is made non-nil before it is stored. |
| `set[T]` | `map[T]struct{}` | Iterate in sorted order if the order reaches output. |
| `tuple` return | multiple return values | |
| `enum.Enum` (`VisibilityEnum`, …) | `type X string` with constants | The constant's value is the Python member **name** (`"PUBLIC"`), because SQLAlchemy stores names ([0003](../docs/adr/0003-keep-wire-and-disk-compatibility.md)). A method gives the Python `.value` where the source uses it. |
| `int` | `int64` for DB columns and IDs, `int` otherwise | |
| `float` | `float64` | |
| `bool` truthiness (`if x:`) | an explicit test: `x != ""`, `len(x) > 0`, `x != nil` | Write the test that the source's type implies. `0`, `""`, `[]`, `{}` and `None` are all false in Python. |
| truthiness of a `RawObject` value (`if ro.get("summary"):`) | `o.Truthy("summary")` | The method `func (o RawObject) Truthy(key string) bool` gives Python's truth value of `o[key]`. A missing key is false. |
| `datetime` (aware, UTC) | `time.Time` in UTC | `app/utils/datetime.py`'s `now()` becomes `datetime.Now()`. |
| `str` indexing and slicing, `len(str)` | `[]rune` when the source counts characters | Python counts code points. Go's `len` counts bytes. Use bytes only where the text is ASCII by construction (hashes, IDs). |
| `str.lower()` on text that reaches output | `text.PyLower` (home: `internal/text`) | Go's `strings.ToLower` differs from Python for some characters (U+0130, the final sigma). `PyLower` follows Python's Unicode case mapping. Lower-cased hashtags federate (`app/source.py`). |
| f-string, `%`, `.format` on a constant template | `fmt.Sprintf` or `+` | Keep the exact output text. |
| `.format` on a template from the config or the network | `strings.ReplaceAll(template, "{field}", value)` | Two sites: the CSP template (`app/main.py:150`, field `HIGHLIGHT_CSS_HASH`) and the remote-follow template (`:1208`, `:1252`, field `uri`). A template with `{{`, `}}` or another field gives another result than Python's ([0030](../docs/adr/0030-use-the-standard-library-for-urls-base64-and-templates.md)). |
| `urlparse(u).hostname` | `url.Parse(u)`, then `text.PyLower(u.Hostname())` | An empty host is Python's `None`. When `url.Parse` gives an error, take the path that the source takes for a URL without a host ([0030](../docs/adr/0030-use-the-standard-library-for-urls-base64-and-templates.md)). |
| `urllib.parse.quote(s)` | `url.QueryEscape(s)` | One site, `app/admin.py:64`. The text differs for `/` and space, and decodes to the same value ([0030](../docs/adr/0030-use-the-standard-library-for-urls-base64-and-templates.md)). |
| `base64.urlsafe_b64decode(s)` | `base64.URLEncoding.DecodeString(s)` | Where the source calls `.decode()` on the result, also check `utf8.Valid`. Go refuses characters outside the base64 alphabet, which Python ignores ([0030](../docs/adr/0030-use-the-standard-library-for-urls-base64-and-templates.md)). |
| `sorted(...)`, `list.sort(...)` | `slices.SortStableFunc` | Python's sort is stable. `slices.SortFunc` is not. |
| `re` | `regexp` | No source regex uses lookaround or backreferences, so RE2 accepts them all. Compile at package level with `regexp.MustCompile`. Note `re.match` (anchored at the start) versus `re.search`. Translate `\w`, `\d` and `\s` as the next table says. |
| `json.dumps` | `encoding/json` | Go sorts map keys and escapes `<`, `>`, `&` by default. Use an encoder with `SetEscapeHTML(false)`, because Python doesn't escape them. For the DB JSON columns, see §2, "Database". |

**Unicode classes in regular expressions.** Python's `\w`, `\d` and `\s` are
Unicode-aware. RE2's are ASCII only, so `#café` would become the tag `caf`. Never copy
`\w`, `\d` or `\s` from a Python pattern unchanged. Translate each class as this table
says (a probe of every code point in the original's venv confirms it):

| Python | Go |
|---|---|
| `\w` | `[\p{L}\p{N}_]` |
| `\d` | `\p{Nd}` |
| `\s` | `[\t\n\v\f\r\x{1c}-\x{1f}\x{85}\p{Z}]` |

- Inside a bracket expression, the parts go in directly: `[\d\w]` is
  `[\p{Nd}\p{L}\p{N}_]`.
- `\s` has no single Unicode class, so `internal/text` names its part once as `PySpace`
  (`\t\n\v\f\r\x{1c}-\x{1f}\x{85}\p{Z}`).
- RE2 has no Unicode `\b`. Its one use, `_URL_REGEX` (`app/source.py:26`), gets an
  inventory row with a hand-written boundary test.
- Characters newer than Python's Unicode 14.0 may match differently
  ([0024](../docs/adr/0024-tolerate-unicode-version-differences.md)).

### Control flow and errors

| Python | Go | Notes |
|---|---|---|
| a function that can raise | returns `error` last | A function that can't fail in the source returns no error. |
| `raise SomeError(...)` | `return ..., &SomeError{...}` or a wrapped sentinel | Each Python exception class becomes a Go error type with the same name and the `Error` suffix only if the name lacks it (`FetchError`, `ObjectIsGoneError`, `InvalidURLError`). Subclassing becomes an `Unwrap` to the parent's type, so `errors.As` matches as `except` does. |
| `except X:` | `if errors.As(err, &x)` / `errors.Is` | Catch exactly what the source catches. |
| `except Exception:` (log and continue) | `if err != nil && ctx.Err() == nil { log; continue }` | Python also catches bugs here (`KeyError`, `TypeError`). The Go code can't, so a type assertion or map lookup that can fail in that block must check its `ok` result and take the same path. An error with `ctx.Err() != nil` is returned unchanged: see "Cancellation" below. |
| `try` / `finally` | `defer` | |
| `with` (context manager) | an explicit open, then `defer` close | |
| `assert cond` | `if !cond { panic("assertion failed: …") }` | An assert marks a programming error. The original runs with asserts on. Two recovery points keep the original's results: the web server's recover/500 layer (§2, "HTTP") turns a panic into a 500, as an uncaught `AssertionError` is. Each worker recovers a panic in one message: see "A panic in a worker" below. Nothing else recovers panics. |
| `raise HTTPException(status, detail)` | `return &web.ServerError{Status: status, Detail: detail}` | An error that our server sends to its client. The handler wrapper writes the status, the headers in its `Header http.Header` field, and the body that FastAPI writes. `HTTPException(status_code=302, headers={"Location": …})` (`app/admin.py:70`) sets `Header`. |
| `resp.raise_for_status()` (httpx) | `return &ClientError{Response: resp}` for a status that isn't 2xx | An error status that our HTTP client got from another server. Home: `internal/httpclient` ([0028](../docs/adr/0028-put-the-http-client-in-its-own-package.md)), because `internal/webfinger`, `internal/microformats` and `internal/webmention` make requests too. `except httpx.HTTPStatusError` matches it with `errors.As`. A `ClientError` that no translated `except` catches gives the plain 500 of the recover/500 layer, never the remote's status. |
| `except httpx.HTTPError:` | `if httpclient.IsHTTPError(err)` | `IsHTTPError` lives next to `ClientError`. It is true for a `ClientError` and for any transport error (`*url.Error`), as `except httpx.HTTPError` catches both. |
| a bare `KeyError`/`IndexError` that reaches a handler | the same 500 | Where the source would crash on bad input, the Go code returns an error, which the handler wrapper passes to the recover/500 layer. Mark the site `BUG(port):`. |
| default arguments, keyword arguments | explicit parameters at every call site | For a function with many optional parameters, an options struct named `<Func>Options`. |
| decorators (`@router.get`, `@lru_cache`) | explicit registration in the same file, or a hand-written cache | |
| generators (`yield`) | `iter.Seq[T]` or `iter.Seq2[T, error]` | The translated files have only two generators, and both are framework protocols. FastAPI's `get_db_session` becomes an explicit session (§2, "Database"). httpx's `auth_flow` in `app/httpsig.py` becomes a function that signs the request in place. |

**Cancellation.** The original's `except Exception` blocks swallow errors on purpose, for
optional work. For example, `fetch_actor` logs a failed refresh and returns the cached
actor (`app/actor.py:254-265`). The Go catch-alls do the same for every error except
cancellation:
- When `wait_for(save_to_inbox(...), timeout=60)` expires (`app/incoming_activities.py:115`),
  Python cancels the task. `CancelledError` is not an `Exception`, so no `except
  Exception` catches it. It reaches the worker, which takes its timeout path.
- In Go, an expired context is an ordinary error, which a catch-all would swallow. So a
  catch-all returns an error with `ctx.Err() != nil` unchanged.
- A function run under the limit, such as `SaveToInbox`, tests `ctx.Err()` before it
  returns nil. If the limit expired, it returns the context error, so no caller has to
  test it separately.
- The worker then sees the context error and takes its timeout branch, as in the
  original. The same holds at shutdown.

**A panic in a worker.** Each worker recovers a panic where the source has `except
Exception` for that message: around `save_to_inbox` (`app/incoming_activities.py:129`)
and around the send (`app/outgoing_activities.py:258`). It turns the panic into
`fmt.Errorf("panic: %v", r)` and takes that handler's path exactly: log, roll back and
reload (incoming only), store the error's text in `error` (for a panic, the text, a
newline and `debug.Stack()`:
[0023](../docs/adr/0023-store-go-error-text-instead-of-tracebacks.md)), `setNextTry`,
then the source's commit. Only `setNextTry` sets `is_errored`, when the tries reach
`_MAX_RETRIES`. So a panic is retried with backoff, as any other error in the original
([0019](../docs/adr/0019-run-the-server-and-the-workers-in-one-process.md)).

### Async

- `async def f(...)` becomes `func f(ctx context.Context, ...)`. `await` disappears.
  Every function that does I/O (database, HTTP, files) takes `ctx` first.
- `asyncio.wait_for(x, timeout=t)` becomes `context.WithTimeout`. The caller sees the
  expiry as the context error (§2, "Control flow and errors", "Cancellation").
- The workers' loops (`app/utils/workers.py`) become goroutines that the server starts
  ([0019](../docs/adr/0019-run-the-server-and-the-workers-in-one-process.md)). Keep the
  source's sleeps (0.5 s after a message, 2 s when idle) and its order of work.
- FastAPI `BackgroundTasks` close the media proxy's HTTP client after the response
  (`app/main.py:1399`, `:1468`). That is the only use, and it becomes a `defer`.

### Database

[0017](../docs/adr/0017-access-sqlite-through-database-sql.md) explains these rules.

- **Sessions.** `AsyncSession` becomes `*database.Session`. It wraps one connection and
  begins a transaction at its first statement, as SQLAlchemy's autobegin does.
  `commit()` → `Commit()`, `close()` without a commit rolls back. A session runs one
  transaction at a time, but can run several in turn: the next statement after a commit
  or a rollback begins the next. The outgoing worker, for example, keeps one session for
  its whole life ([0019](../docs/adr/0019-run-the-server-and-the-workers-in-one-process.md)).
- **A failed write.** In the original, a failed flush puts the session into a "pending
  rollback" state: every later flush, query and commit fails until a rollback. SQLite
  keeps the transaction usable after a failed statement, so the Go session keeps the
  state itself:
  - The failed state belongs to the current transaction. The `Session` holds that
    transaction in a private type, with its first write error.
  - Every later statement and `Commit` return that error. Only `Rollback` ends the
    failed transaction, as with SQLAlchemy's `PendingRollbackError`. The next
    transaction starts clean.
  - Call sites keep calling the session, as the source calls `db_session`, so they stay
    one-to-one. The code between the failure and the next statement still runs, as in
    the original.

  Two sites depend on it. At `app/boxes.py:1524`, a duplicate `Follower` insert fails
  and `except IntegrityError: pass` doesn't recover, so the Accept reply fails at its
  flush and is never sent. At `app/boxes.py:2480`, a duplicate `Following` insert fails
  at the next query, inside `_prefetch_actor_outbox`, after the GETs of the remote
  outbox. The original logs "Failed to prefetch outbox" and fails at the commit, and Go
  does the same GETs.
- **Write-through.** The source's async session runs with `autoflush=True` (a probe of
  `app/database.py:24` confirms it), so a change reaches the database before the next
  query. The Go session writes each change at once:
  - An attribute assignment on a loaded row becomes a struct assignment, followed by
    `session.Update(ctx, row, "column", …)` with the changed columns. Several
    assignments in a row share one `Update` call, placed before the next statement that
    reads the database.
  - `session.add(new)` becomes `session.Insert(ctx, row)`, which also fills the row's
    ID. Defaults (`default=now`, `default=False`) are set by `Insert` as SQLAlchemy sets
    them.
  - An assignment of a SQL expression to a column (`announces_count + 1`, at
    `app/boxes.py:1668-1670` and `:2121`) becomes `session.Exec(ctx, sql, args...)` with
    the expression in SQL (`UPDATE outbox SET announces_count = announces_count + 1
    WHERE id = ?`). `session.Update` would write the struct's value, which can be
    stale. The struct field stays unchanged, as SQLAlchemy leaves it.
  - `flush()` has no counterpart and disappears. `refresh(row)` becomes a new load of
    the row.
- **Statements outside a transaction.** SQLite rejects `VACUUM` inside a transaction,
  and the session begins one at its first statement. So `VACUUM` (`app/prune.py:32`,
  after the commit) runs through `database.ExecNoTx(ctx, sql)` on the connection pool.
  `ExecNoTx` is for `VACUUM` only.
- **No identity map.** The source's session returns the same object for each load of
  one row, and keeps it after a commit with its old values (`expire_on_commit=False`).
  Each Go load gives a new struct with the database's current values. So:
  - where the source changes a row through one reference and reads it through another,
    pass the one Go struct along;
  - where the source reads a stale cached object, reproduce the stale read and mark it
    `BUG(port):`.

  The inventory lists each site
  ([0017](../docs/adr/0017-access-sqlite-through-database-sql.md)).
- **Queries.** A SQLAlchemy `select(...)` becomes one SQL string in the same file, next
  to the function that runs it, with `?` parameters. `joinedload` becomes a JOIN or a
  second query, as the inventory says. Keep the source's `ORDER BY` and `LIMIT` exactly.
- **Row structs.** Each model class in `app/models.py` becomes a struct in
  `internal/app/models.go`, with the same field names in MixedCaps. Each field has a
  `db:"column_name"` tag. Scanning lives in one function per model.
- **Formats on disk.** These are observations, from databases that the original wrote
  in judge runs, and from SQLAlchemy 1.4.48's own SQLite type processors:
  - `DateTime(timezone=True)`: text `YYYY-MM-DD HH:MM:SS.ffffff`, always with six
    fractional digits (`.000000` too). SQLAlchemy drops the offset: it stores the wall
    clock of the value as given, and reads it back as a naive datetime. The values are
    UTC because the original creates them only with `now()` and `parse_isoformat()`
    (`app/utils/datetime.py`). The Go codec writes UTC in that format, and reads the text
    as UTC.
  - `Enum`: the member name as text (`DIRECT`, `UNDO_LIKE`).
  - `Boolean`: integer `0` or `1`. `None` is NULL.
  - `JSON`: text, as Python's `json.dumps` writes it: `", "` and `": "` separators,
    non-ASCII characters escaped as `\uXXXX`, `<` not escaped, floats with a fraction
    (`1.0`), and keys in insertion order. `None` in a nullable JSON column is SQL NULL,
    and so is a nil slice (see `list[T]` in "Types and values").
    [0017](../docs/adr/0017-access-sqlite-through-database-sql.md) decides that the Go
    codec writes the same values, not the same bytes.
  - The database is in WAL mode, and `alembic_version` holds `a209f0333f5a`.

  The codecs live in `internal/database`. Never format these by hand at a call site.
- **Schema.** On an empty database, the port creates the schema at Alembic's head
  ([0017](../docs/adr/0017-access-sqlite-through-database-sql.md)). It never changes the
  schema except through
  `internal/database/migrations`.

### HTTP

- **Server.** Each FastAPI route becomes a method on `*web.Server`, registered in
  `internal/web/main.go` with the same method and path. Keep status codes, headers,
  content types and redirect targets exactly.
- **Middleware.** Cross-cutting behavior follows the standard library's middleware
  pattern: a function that wraps one `http.Handler` (or the mux) in another, for example
  `middleware.Cached(server.ServeImage)`. Middleware lives in `internal/web/middleware`.
  - A FastAPI dependency that only lets a request through or refuses it becomes
    middleware: `user_session_or_redirect`, `verify_csrf_token`,
    `httpsig.enforce_httpsig`, `basic_auth`, `_check_0rtt_early_data`.
  - A dependency that gives the handler a value becomes an explicit call at the top of
    the handler: `get_db_session`, `httpsig.httpsig_checker`.
  - `verify_access_token` refuses a request and gives a value. It becomes middleware
    that stores the token's data in the request context, and a typed accessor for the
    handler.
  - Each middleware checks its own input and refuses on its own. The handler parses the
    body and validates its own fields
    ([0025](../docs/adr/0025-let-each-layer-check-its-own-input.md)). So a malformed
    body gets the response of the first layer that refuses (for example 302 or 425),
    and the handler gives FastAPI's 400 when every middleware lets the request through.
  - The CSRF middleware answers a missing or empty `csrf_token` with FastAPI's 422 body
    for that one field, and an invalid token with 403
    ([0025](../docs/adr/0025-let-each-layer-check-its-own-input.md)). The 422 body is
    `{"detail":[{"loc":["body","csrf_token"],"msg":"field required","type":"value_error.missing"}]}`.
    The route's own validation then reports only its own fields.
- **Where a 500 is written.** In the original, Starlette's `ServerErrorMiddleware` writes
  the 500 for an uncaught exception. It sits outside `CustomMiddleware`, so that 500 has
  none of the security headers, and the access log shows `status_code=None`. The port
  keeps that:
  - From the outside, the layers are: the recover/500 layer, ProxyHeaders, the port of
    `CustomMiddleware`, the mux.
  - The handler wrapper writes only `web.ServerError` responses. For any other error, it
    panics with the error, without writing to the response.
  - The `CustomMiddleware` port logs its line in a `defer` (`status_code=None` when
    nothing was written) and doesn't recover.
  - The recover/500 layer recovers every panic. If the response hasn't started, it
    writes status 500, `Content-Type: text/plain; charset=utf-8` and the body
    `Internal Server Error`, with no other header. It logs the error at ERROR, as
    uvicorn logs "Exception in ASGI application".
- **Routing misses.** The handler behind the mux's `/` pattern does what Starlette's
  router does on a miss, in this order:
  1. If another method serves the path, `ServerError{Status: 405}` with an `Allow` header
     that lists the route's methods. `HEAD` on a `GET` route is such a miss: FastAPI adds
     no `HEAD`.
  2. Else, if the path with a trailing `/` added or removed matches a route, a 307 to that
     path, with the query string kept.
  3. Else `ServerError{Status: 404}`.
- **Static files.** `/static` and `/custom_emoji` port Starlette's `StaticFiles(html=False)`,
  not `http.FileServer`:
  - A directory path, with or without a trailing `/`, and a missing file give
    `ServerError{Status: 404}`. Never serve a directory list.
  - A method other than `GET` and `HEAD` gives `ServerError{Status: 405}`.
  - A file gives 200 with `Content-Type` from the extension (`; charset=utf-8` for
    `text/*`), `Content-Length`, `Last-Modified`, and an `ETag` that is the md5 of the
    file's mtime and size without quotes, as Starlette makes it. A matching
    `If-None-Match` or `If-Modified-Since` gives 304. There is no `Range` handling.
- **The error page.** The handler wrapper writes a `ServerError` as
  `custom_http_exception_handler` (`app/main.py:226-254`) does. When the `Accept` header
  starts with `text/html` and the status is 400 to 599, it renders `error.html` with that
  status. The title is "Oops, nothing to see here" for 404, "Oops, something went wrong"
  for 500, and the detail for other statuses. Otherwise, it writes
  `{"detail": <the detail, or the status phrase>}`.
- **`request.url_for(name, **params)`** becomes `s.urlFor(r, name, params...)` in
  `internal/web`. The scheme and the host come from the request, after the ProxyHeaders
  layer. The path comes from the route table in `main.go`, with the path parameters
  quoted. Never build it from `config.BaseURL`.
- **ProxyHeaders.** Port uvicorn 0.18.3's `ProxyHeadersMiddleware`. When the peer is in
  `trusted_hosts`, or `trusted_hosts` has `*`:
  - the scheme is `X-Forwarded-Proto` with the spaces removed, with no check of the value
  - the client host is the first `X-Forwarded-For` entry for `*`, else the last entry
    that is not in `trusted_hosts`, with port 0.

  Only the access log line uses these values (`app/main.py:169-174`).
- **Query parameters.** A query parameter is missing only when its key is absent. An empty
  value (`?ap_id=`) is a value. Only form fields treat an empty value as missing.
- **Forms.** The form helpers live in `internal/form` (§4):
  - Multipart parsing keeps up to `form.MaxMemory` (1 MiB, Starlette's
    `UploadFile.spool_max_size`) in memory and the rest in temporary files.
  - A multipart part with `filename=""` is an `UploadFile` in Starlette, but a plain value
    in Go. Where the source takes `len(files)` of a `list[UploadFile]`, count each
    `files` value equal to `""` as a file too.
  - A missing or invalid form or query field gives `&form.ValidationError{Errors:
    []form.FieldError{{Loc, Msg, Type}}}`. `Loc` is `[]any`, an allowed use of `any`
    (§3). The handler wrapper writes it as 422 with the body
    `{"detail":[{"loc":...,"msg":...,"type":...}]}`. Required form fields treat an empty
    value as missing. Required query fields don't. The messages: `field required`
    (`value_error.missing`), `value is not a valid integer` (`type_error.integer`),
    `value could not be parsed to a boolean` (`type_error.bool`). An invalid multipart
    body gives 400 `There was an error parsing the body`.
- **The request ID.** The port of `CustomMiddleware` makes the ID (`app/main.py:124`) and
  puts it in the request's `context.Context`. A `slog.Handler` in `internal/web` adds it
  to each log line, or `no_req_id` when the context has none (`app/main.py:215`). See
  §2, "Logging".
- **Client.** httpx calls become calls on a client from `internal/httpclient`, built or
  reused where the source builds or reuses its `httpx.AsyncClient`. Keep the source's
  timeouts, redirect policy, headers (User-Agent from `config`), and HTTP/2 use.
  - httpx's timeout applies to each phase. `http.Client.Timeout` limits the whole
    exchange, so it would cut off the media proxy's streamed body. Never set
    `http.Client.Timeout`. Translate `httpx.Timeout(t)` (httpx's default is 5 s) as:
    - `net.Dialer{Timeout: t}` for the connect;
    - `Transport.TLSHandshakeTimeout` and `ResponseHeaderTimeout` set to `t`;
    - a read deadline of `t` on each body read, from a reader wrapper that resets a
      timer on each `Read` and cancels the request when the timer fires.
  - `httpx.AsyncHTTPTransport(retries=n)` retries a failed connect `n` times.
  - The timeout error keeps `Timeout() == true`, so the translations of `except
    httpx.TimeoutException` still match it.
  - Keep `http.Transport`'s default compression. Don't set `Accept-Encoding` on the
    port's own requests, and don't decode `deflate` or `br`. The media proxy is the one
    exception: it sends on the browser's `Accept-Encoding` header unchanged, as the
    original does. A server that honours the header sends gzip or no
    encoding ([0027](../docs/adr/0027-keep-go-default-content-encodings.md)).
- **Responses that federate** keep their exact JSON shape. The judge compares them.

### Models

- A pydantic model becomes a struct with JSON tags that equal the Python field names or
  aliases. Validation that the model performs becomes a `Validate() error` method,
  called where the source constructs the model.
- `app/config.py`'s `Config` becomes `config.Config`. Its defaults and validators keep
  their exact behavior.

### Module state

- Module-level constants computed at import time (`config.ID`, `BASE_URL`, `LOCAL_ACTOR`,
  …) become package-level variables that an explicit `Load` or `Init` function sets.
  `main` calls them in the import order of the source. No `init()` reads a file.
- Module-level caches become package-level values with a mutex.

### Signed tokens

`itsdangerous.URLSafeTimedSerializer` signs the session cookie and CSRF tokens with
`CONFIG.secret` and a salt (`app/config.py:245-252`). The port reproduces its format
exactly:
- the compact JSON payload, compressed with zlib when that is shorter (a leading `.`),
- base64url without padding,
- the timestamp,
- the HMAC-SHA1 signature, with itsdangerous's default key derivation from the secret
  and the salt.

 Existing admin sessions then survive the swap
([0003](../docs/adr/0003-keep-wire-and-disk-compatibility.md)). The media proxy's
`hmac_sha256` URLs are a wire format, so the same exactness applies to them.

### Code blocks

`app/source.py` writes a fenced code block as
`<pre><code data-microblogpub-lexer="ALIAS">` without highlighting. `ALIAS` is
Pygments' first alias of the lexer. `get_lexer_by_name` looks up lower-cased aliases,
not lexer names. So:
- The Go code takes `ALIAS` from a table that maps each Pygments alias, lower-cased, to
  its lexer's first alias. The first lexer in Pygments' `LEXERS` order wins a shared
  alias.
- Generate the table from Pygments 2.15.1, the version in the original's `poetry.lock`.
- Look up `strings.ToLower(language)`. An empty or unknown language has no attribute.

Chroma only highlights at display time, in templates. For an alias that Chroma doesn't
know, the port uses Chroma's plain-text lexer instead of guessing
([0026](../docs/adr/0026-render-code-of-an-unknown-language-as-plain-text.md)).

### Logging

`logger.info(f"...")` becomes `slog.InfoContext(ctx, "...")` with the same message text,
and the other levels use the other `...Context` functions. The context carries the
request ID (§2, "HTTP"). Keep the level. Don't add log lines. `logger.exception` becomes
`slog.ErrorContext` with the error as an attribute.

A value in a log message that is not a string uses Go's `%v` in place of Python's `repr`
([0029](../docs/adr/0029-log-values-with-go-formatting.md)). The message must show the same information as the original:
- every item of a list, a set or a map, and every field of a struct
- the difference between `None` and an empty string
- the content of a pointer, not its address

Use `%q` for a string or a list of strings when a value can contain a space.

A background task that a request starts gets `context.WithoutCancel(ctx)`. It keeps the
request ID, as loguru's `contextualize` does, and the end of the request doesn't stop
it.

### The rules from the kit

**The BUG rule:** when the original's behavior is itself defective, reproduce it
bug-for-bug and mark the site `BUG(port):` with a one-line description and, where one
exists, the judge scenario that shows it. The judge asserts the defective behavior. Fixes
ship after parity, in a flagged change (`migration-kit/prompts/06-post-parity.md`).

**The error-kind rule:** a Python function can fail in two different ways that Go must
keep apart:
- An exception that the source lets propagate becomes a returned `error`.
- A `None` or `False` that the source returns for "not found" or "invalid" stays a
  value (`nil`, `false`), not an error.

The inventory records which kind each site is.

**The UNKNOWN rule:** when neither this file nor the inventory decides a case, translate
to the most conservative representation that Go offers. Mark it `TODO(port):` with the
open question, and keep moving.

## 3. The sanctioned escape hatch

Go needs no `unsafe` for this port. The escape hatch is dynamic data:

- `any` is allowed only in `RawObject` values, in the JSON-LD code, and in
  `form.FieldError.Loc` (§2, "HTTP"). A type assertion
  on such a value always uses the two-result form (`v, ok := x.(string)`), and takes the
  path that the source takes when the value has another type.
- In Python, `==`, `!=` and `in` with a value of a different type give `False`. They are
  not errors. For example, `5 in {"a"}` is `False`, and a query `ap_id == 5` finds no
  row. The translation takes the not-equal or not-found path. Only the operations that
  raise an exception take an error path. Examples: an index on a number, `.get` on a
  list, and a string method on a number.
- Every deferred decision carries a marker: `TODO(port):`, `PERF(port):`, `BUG(port):`.
  The format is exact, because later steps grep for it.

## 4. Naming and output paths

These rules make the run resumable, because a unit is done when its output file exists.

- **Paths.** `migration/depmap/layout.tsv` maps each source file to its Go file, and
  `migration/manifest.tsv` lists the work. One source file, one Go file. A file that the
  kickoff (prompt 04) splits into several units still becomes one Go file.
- **Order of translation** ([0032](../docs/adr/0032-translate-in-strict-dependency-order.md)). One file at a time, in the order of
  `migration/depmap/order.txt`. Each file is translated after all the files that it
  imports, so its agent reads their real Go code. Two cycles of Python files are inside
  `internal/app`. Their files go in this order:
  1. `activitypub`, `ap_object`, `models`, `actor`, `httpsig`, `source`
  2. `boxes`, `outgoing_activities`

  Before a cycle starts, the names that earlier files of the cycle use are declared in
  the Go files that own them: `actor.Actor` (`BaseActor`), `LOCAL_ACTOR`, `RemoteActor`,
  `httpsig.auth`, `source.dedup_tags`, `source.hashtagify` and
  `outgoing_activities.new_outgoing_activity`. Each declaration has a one-to-one
  signature, the members that the earlier files use, and a body that panics with
  `TODO(port)`. The owner reviews them at the gate before the cycle. The agent of the
  owner file keeps the signatures and writes the bodies. If a signature must change, it
  writes a `TODO(port)` and reports it. The owner decides at the end of the batch.
- **Shared helpers.** A helper that more than one file uses goes in its own package. That
  package doesn't import the packages of its callers. The form helpers of
  `app/admin.py` and `app/main.py` live in `internal/form`.
- **Packages.** The package name is the last element of the directory
  (`internal/urlcheck` → `package urlcheck`). `cmd/microblogpub` is `package main`.
- **Tests.** A Python test file becomes the `*_test.go` file that the layout names, in
  the external test package (`package app_test`). Test helpers live in
  `internal/apptest`. Each Python test function becomes `TestName` with the Python name
  in MixedCaps (`test_fetch_actor` → `TestFetchActor`).
- **Functions and variables.** snake_case becomes MixedCaps. A leading `_` (private in
  Python) becomes an unexported name (`_get_public_key` → `getPublicKey`). A private
  name that another Go package uses becomes exported without the underscore
  (`actor._actor_hash` → `actor.ActorHash`) (ADR 0016).
- **Constants.** `UPPER_CASE` module constants become MixedCaps (`BASE_URL` → `BaseURL`).
  Initialisms stay upper case: `ID`, `URL`, `HTTP`, `JSON`, `HTML`, `AP` (`ap_id` → `APID`).
- **Enum members.** A member becomes a constant named after the enum without its `Enum`
  suffix, then the member in MixedCaps: `VisibilityEnum.PUBLIC` → `VisibilityPublic`,
  `FetchErrorTypeEnum.TIMEOUT` → `FetchErrorTypeTimeout`. The type keeps its Python name.
  A misspelt member gets the correct spelling: `UNAUHTORIZED` → `FetchErrorTypeUnauthorized`.
- **Classes.** A class becomes a type with the same name. Its methods keep their names,
  in MixedCaps.
- **Collisions.** If two Python names map to one Go name in a package, the second keeps a
  suffix from its source file (`utils/indieauth.py`'s `get_client_id_data` lives in its
  own package, so this is rare). A private name that must be exported and then collides
  with a public name keeps a suffix that says how it differs. The inventory row chooses
  it. Record each collision in this table:

| Source | Go | Why |
|---|---|---|
| `app/boxes.py` `send_follow` | `SendFollow` | |
| `app/boxes.py` `_send_follow` | `SendFollowNoCommit` | `tasks.py:416` calls it from `cmd/microblogpub`, so it is exported. Unlike `send_follow`, it doesn't commit. |
| `app/indieauth.py` `check_access_token` | `CheckAccessToken` | Keeps the exported form, because `_check_access_token` takes `checkAccessToken` in `internal/web` (inventory row `app/indieauth.py` L429). |
| `app/indieauth.py` `_check_access_token` | `checkAccessToken` | |
| `app/actor.py` `Actor` (the base class) | the interface `BaseActor` | `app/models.py:26` already names it so. A parameter typed `Actor` or `Actor \| None` in the source is `BaseActor` (a nil interface for `None`), never `*BaseActor`. |
| `app/models.py` `Actor` (the model) | the struct `Actor` | A parameter typed `models.Actor` is `*Actor`. |

- **Home of shared types:**

| Type | Home |
|---|---|
| `RawObject`, `VisibilityEnum`, `AS_PUBLIC`, `AP_CONTENT_TYPE` | `internal/app/activitypub.go` |
| The HTTP client constructor (§2, "HTTP client"), `ClientError`, `IsHTTPError` | `internal/httpclient` |
| model structs (`Actor` row, `InboxObject`, `OutboxObject`, …), the interface `AnyboxObject` | `internal/app/models.go` |
| `BaseActor` interface, `LocalActor`, `RemoteActor` | `internal/app/actor.go` |
| `Session`, the DB codecs | `internal/database/database.go` |
| `ServerError` | `internal/web/main.go` |
| `Config`, the signed-token serializer | `internal/config/config.go` |
| `PyLower`, `PySpace` | `internal/text/text.go` |
| `RawObject.Truthy` | `internal/app/activitypub.go` |
| `MaxMemory`, `ValidationError`, `FieldError`, the form parsers | `internal/form` |
| the request ID's context key and `slog.Handler`, `urlFor` | `internal/web/main.go` |

`AnyboxObject` is the union of `InboxObject` and `OutboxObject`. A function that returns
it returns a nil interface for "not found", never a nil `*OutboxObject` in the interface.

## 5. The gap inventory

Python leaves several decisions implicit that Go makes explicit:
- nullability
- the exceptions a call can raise
- dict order
- the ORM's flush and identity semantics
- text length in code points
- JSON number types

Implementers don't decide these. They look them up in `migration/inventory.tsv`, one row
per site (prompt 02). If a site isn't in the inventory, that is an inventory bug. Flag it,
apply the UNKNOWN rule, and keep moving.

## 6. Per-file obligations

- Every Go file starts with a comment that names its source file:
  `// Translated from app/boxes.py.`
- Every translated file ends with a status trailer:

  ```
  // PORT STATUS: confidence=[high|medium|low] todos=[N]
  ```

  Reviewers check the trailer against the file's `TODO(port)` count. A trailer that
  undercounts is a finding.
- Comments follow ASD-STE100 in strict mode, as the judge's comments do.

## 7. Deviation log

Every departure from the documented process gets one line here: skipped passes, waived
checks, untriggered model defaults. It is written at gates, by the owner or with the
owner's sign-off.

| ID | Date | Deviation | Sanctioned by |
|---|---|---|---|
| D1 | 2026-11-29 | Stress test round 1: the permission check refused `git worktree add`. Translator A and the pilot worked in `git archive` copies of `main` in the scratchpad, with no branch (`migration/stress-test/round-1-report.md`). | owner, merge of [#43](https://github.com/nevkontakte/microblog.go/pull/43) |
