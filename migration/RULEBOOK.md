# Translation rulebook: Python (microblog.pub) to Go

> **The meta-rule: when two agents can answer a question in different ways, this file
> gives the answer.**

Every implementer, reviewer and fixer reads all of this file before they touch code.
Nobody edits this file inside a loop. The owner applies amendments between batches.

This file states rules. The ADRs in `docs/adr/` give the reasons. The gap inventory,
`migration/inventory.tsv`, gives the decision for each site.

## Terms

- **The original:** the Python program in `reference/microblog.pub`, at the pinned commit.
- **The port:** the Go program in this repository.
- **A translation:** the Go file that an agent makes from one Python file.
- **An agent:** a Claude Code subagent. An implementer translates a file. Two reviewers
  look for defects. A third agent decides on their findings. A fixer applies the findings
  that this agent accepts.
- **A unit:** one entry of `migration/manifest.tsv`. A loop is the work of the agents on
  one unit.
- **A batch:** a group of files that the agents translate together, and that the owner
  reviews in one PR (§4, "Batches").
- **A gate:** a stop at which the owner reviews the work and decides how to continue.
- **A site:** one place in a Python file, identified by its file and line.
- **A row:** one line of the gap inventory. It describes one site.
- **The owner:** the person who approves amendments, ADRs and pull requests.
- **The judge:** the program in `internal/judge`. It compares the port with the original.
- **A marker:** one of the comments `TODO(port):`, `TODO(post-parity):`, `PERF(port):` and
  `BUG(port):` (§3).
- **The handler wrapper:** the function in `internal/web` that runs a handler and writes
  the error that the handler returns (§2, "HTTP").
- **The recover layer:** the outermost HTTP middleware. It recovers a panic and writes a
  500 (§2, "HTTP").

## 0. Scope and posture

- **One to one** ([0009](../docs/adr/0009-translate-one-to-one-before-refactoring.md)).
  - One Python file becomes one Go file, at the path that `migration/depmap/layout.tsv`
    gives.
  - One Python function becomes one Go function. It has the same name (§4), the same
    parameters in the same order, and the same control flow.
  - A class keeps its methods.
  - Do not improve the code. Refactors wait until the port matches the original.
- **No new functions.**
  - A translation adds no function that the Python file does not have.
  - Do not rename a function. Do not change the order of its parameters.
  - When the Python file repeats a block of code, the translation repeats it too.
    - Two kinds of code are not new functions. The first kind is a helper that §2 names
      for a Python behavior. The second kind is the port of a library that §1 names, in
      the package that §1 or §4 names.
  - Port a behavior of a Python library only when an external observer can see its effect:
    the wire, the stored data, or the HTTP responses. In all other cases, use the behavior
    of the Go library.
  - A port of a library behavior goes in the package that §1 or §4 names for that library,
    never in the translated file. The package has its own directory and a file `NOTICE`
    with the license notices of the library
    ([0078](../docs/adr/0078-keep-the-license-notices-of-a-ported-library-in-its-package.md)).
  - Never write a closure to avoid a new function.
  - The cleanup pass can add a helper when the translation causes the need
    ([0049](../docs/adr/0049-clean-up-each-batch-after-the-translation.md)). The
    translation pass cannot.
- **The original is the specification.** When this file and the original disagree on
  behavior, the original is correct. When the original has a defect, apply the BUG rule
  (§2, "Rules from the kit").
- **No tolerated differences without approval.** The port can differ from the original
  only when the owner approves the difference and an ADR records it. Without an ADR, the
  port gives the same output as the original.
- **Fidelity before speed.** A slow, correct translation is acceptable. Mark it
  `PERF(port):` with one line that describes the fast version.
- **Style** ([0050](../docs/adr/0050-keep-the-go-style-guide-in-style-md.md)). Write Go as
  `STYLE.md` says: errors, godocs, control flow and tests. Where `STYLE.md` and the
  one-to-one rules of this section disagree, the translation pass follows this section.
  The cleanup pass applies `STYLE.md` within the limits below.
- **The cleanup pass**
  ([0049](../docs/adr/0049-clean-up-each-batch-after-the-translation.md)). After the
  review, a cleanup pass applies `STYLE.md` to the translation. It keeps the behavior of
  the translation, and it has three limits:

  1. It does not change an API signature: not the name, the parameters, or the results of
     an exported or unexported function. The owner can ask for a signature change.
  2. It extracts a helper only when the translation causes the need. When the original
     repeats code, the port keeps the repetition.
  3. It changes the control flow only to an equivalent idiomatic Go form. It keeps the
     order of execution and the logic of each function.

  When `STYLE.md` asks for a change that the limits do not allow, the cleanup pass reports
  it as a proposal to the owner.

- **Types for values with a meaning.** Do not use a primitive type for a value that has a
  type of its own: use `time.Duration` and not `int`, `time.Month` and not `"January"`. A
  Python number of seconds or days becomes a `time.Duration`. Remove a unit from the name:
  `INBOX_RETENTION_DAYS` becomes `InboxRetention`. A field that TOML decodes from a number
  of seconds or days has the type `config.Duration[config.Seconds]` or
  `config.Duration[config.Days]`, which holds a `time.Duration`. Calculate with the
  methods of `time.Time` and `time.Duration`, not with numbers of seconds.
- **The checks in the loop**
  ([0002](../docs/adr/0002-follow-the-migration-kit-process.md)). Agents run
  `go vet ./...` in each loop. They can also run `go build ./...`. A translation that does
  not pass `go vet` is not complete. Agents do not run `go test` in a loop.
- **Out of scope:**
  - the files that [0016](../docs/adr/0016-define-the-port-scope-and-layout.md) excludes
  - the Python customization hooks
    ([0004](../docs/adr/0004-drop-python-customization-hooks.md))
  - the `inv` tasks for developers only

## 1. Libraries

[0020](../docs/adr/0020-adopt-the-go-dependency-set.md) records the choices. Do not import
a module that this table does not name. To use another module, ask for an amendment first.

| Python                               | Go                                           |
| ------------------------------------ | -------------------------------------------- |
| asyncio, `async`, `await`            | functions and goroutines                     |
| FastAPI, Starlette, python-multipart | `net/http`                                   |
| uvicorn                              | `net/http`                                   |
| httpx                                | `net/http`, through `internal/httpclient`    |
| SQLAlchemy 1.4, aiosqlite            | `database/sql`, `modernc.org/sqlite`         |
| alembic                              | `internal/database/migrations`               |
| Jinja2                               | `html/template`                              |
| pydantic                             | structs and `Validate` methods               |
| pycryptodome (RSA)                   | `crypto/rsa`, `crypto/x509`, `crypto/sha256` |
| bcrypt                               | `golang.org/x/crypto/bcrypt`                 |
| itsdangerous                         | hand-written                                 |
| tomli, tomli-w                       | `github.com/BurntSushi/toml`                 |
| mistletoe                            | `github.com/yuin/goldmark`                   |
| Pygments                             | `github.com/alecthomas/chroma/v3`            |
| bleach                               | `github.com/microcosm-cc/bluemonday`         |
| bs4, html5lib                        | `golang.org/x/net/html`                      |
| mf2py                                | `internal/mf2py`                             |
| PyLD                                 | `github.com/piprate/json-gold`               |
| Pillow (decode, resize)              | `image`, `golang.org/x/image`                |
| Pillow (WebP decode, encode)         | `github.com/kolesa-team/go-webp/v2`          |
| Pillow (EXIF orientation)            | `github.com/bep/imagemeta`                   |
| blurhash-python                      | `github.com/buckket/go-blurhash`             |
| `unicodedata.normalize`              | `golang.org/x/text/unicode/norm`             |
| feedgen                              | `encoding/xml`                               |
| html2text                            | hand-written                                 |
| emoji (`replace_emoji`)              | none                                         |
| humanize                             | `github.com/dustin/go-humanize`              |
| python-dateutil                      | `time`                                       |
| cachetools                           | `internal/lfu`, `internal/ttlcache`          |
| Pebble                               | `context.WithTimeout` and a goroutine        |
| loguru                               | `log/slog`                                   |
| invoke                               | `flag` and subcommands in `cmd/microblogpub` |
| prompt-toolkit                       | `bufio`, `golang.org/x/term`                 |
| tabulate                             | `text/tabwriter`                             |
| supervisor, greenlet                 | none                                         |
| Brotli                               | none                                         |
| boussole, libsass                    | none                                         |

Section 2 gives the rules for asyncio ("Async"), FastAPI and httpx ("HTTP"), SQLAlchemy
("Database"), pydantic ("Models"), itsdangerous ("Signed tokens"), Pygments ("Code
blocks") and loguru ("Logging"). The other rules for these libraries:

- **FastAPI, Starlette, uvicorn**
  ([0018](../docs/adr/0018-serve-http-with-the-standard-library.md)). Use `http.ServeMux`
  with method and path patterns. Use no web framework. The behaviors of these libraries
  that the port keeps are in §2, "HTTP". uvicorn's `ProxyHeadersMiddleware` becomes
  hand-written middleware in `internal/web/middleware`.
- **httpx** ([0028](../docs/adr/0028-put-the-http-client-in-its-own-package.md)).
  `internal/httpclient` makes every client (§2, "HTTP").
- **SQLAlchemy**
  ([0044](../docs/adr/0044-access-sqlite-through-database-sql-with-a-transaction-from-the-first-write.md)).
  Write the SQL by hand. Use no ORM and no query builder.
- **alembic.** The port does not translate the old migrations.
- **Jinja2** ([0003](../docs/adr/0003-keep-wire-and-disk-compatibility.md),
  [0005](../docs/adr/0005-embed-templates-with-wholesale-override.md)).
  - A template can differ from the original if the page keeps its design.
  - Jinja filters and globals become a `template.FuncMap`.
  - Jinja writes `{{ x }}` as the text `None` when `x` is `None`. The Go template also
    writes `None` for nil. Mark that site `BUG(port):`. A template that tests the value
    first stays as it is.
  - All templates are in one set
    ([0076](../docs/adr/0076-compose-each-page-from-templates-with-typed-data.md)). A page
    is the entry point: it writes the whole document and calls the parts of the layout
    that it needs. Do not simulate inheritance.
  - Each template has a data type, a Go struct with all that it needs. A part that many
    pages use has a type of its own, which a page's type holds as a field or by embedding.
    Put logic and the URLs of `url_for` in methods or fields of the type, not in the
    template.
  - A macro is a `{{define}}` with a data type of its own, or a function that returns
    `template.HTML` from `Templates.Render`. Use a function when the macro has logic to
    test alone. The report of the batch lists the form of each macro.
- **pycryptodome.** Use PKCS#1 v1.5 signatures and PKCS#1 PEM keys.
- **bcrypt.** The port reads the existing `$2b$` hashes.
- **tomli.** The port reads and writes `data/profile.toml`.
- **mistletoe**
  ([0041](../docs/adr/0041-render-markdown-with-the-default-goldmark-renderer.md)).
  goldmark renders with its own HTML renderer. The HTML is the same document as
  mistletoe's for common input. ADR 0041 lists the differences.
- **bleach.** The policy has the tags, attributes and protocols that `app/templates.py`
  allows. Its list of classes also has `chroma`, the class of highlighted code
  ([0043](../docs/adr/0043-highlight-code-with-the-styles-and-lexers-of-chroma.md)).
  Before the policy runs, parse the HTML as an HTML5 fragment and render it again, as
  bleach does. Then a post with an unclosed element cannot change the rest of the page.
  Use the URL check of bluemonday, and accept the other differences from bleach (review of
  #144):
  - bluemonday removes the content of a script, a style and some other elements. bleach
    keeps it as text.
  - bluemonday refuses each URL that `url.Parse` refuses.
  - bleach writes a newline in place of a block element that it removes, and a `?` in
    place of a control character.
- **bs4** ([0042](../docs/adr/0042-write-html-with-html-render.md)). Walk the parsed tree
  directly. Use no CSS-selector library. Write the tree with `html.Render`, not with a
  custom writer that copies the output of bs4.
- **PyLD** ([0015](../docs/adr/0015-use-json-gold-for-ld-signatures.md),
  [0071](../docs/adr/0071-fetch-json-ld-contexts-in-the-port-as-the-original-does.md)). In
  production, the port fetches the JSON-LD contexts from the web, as the original does.
  The judge and the tests use the captured copies, never the network.
- **Pillow, the package.** The port of a behavior of Pillow goes in `internal/pillow`:
  decoding, the EXIF orientation, the conversion to RGB and the size of a thumbnail. The
  media proxy of `app/main.py` uses the same functions as `app/uploads.py`.
- **Pillow, lossy encodes.** A lossy re-encode of an upload or of a resized image of the
  media proxy can differ within a pixel threshold
  ([0022](../docs/adr/0022-allow-lossy-image-re-encodes-to-differ.md),
  [0031](../docs/adr/0031-apply-the-image-threshold-to-proxy-thumbnails.md)).
- **Pillow, `Image.thumbnail((n, n))`.** Calculate the size by hand, as Pillow's
  `round_aspect` does. For the scaled side, take the floor or the ceiling, whichever gives
  the smaller error in the aspect ratio. The result is at least 1. Do not truncate.
  Example: 1000 × 667 becomes 740 × 494.
- **blurhash.** For the same image, the hash is the same as Python's.
- **unicodedata.** The port uses NFKC only in `slugify` (`app/utils/text.py`). Go has
  Unicode 15.0 and Python 3.11 has Unicode 14.0. So a character that 15.0 added can give
  another slug ([0024](../docs/adr/0024-tolerate-unicode-version-differences.md)).
- **feedgen.** Write RSS and Atom by hand. `content:encoded` and `description` are escaped
  text (`&lt;p&gt;`), not CDATA, as feedgen 0.9.0 writes them. The judge compares the
  feeds as XML trees.
- **html2text.** Only the templates use it. It gives the text of the original for the HTML
  of the Markdown renderer, and is simple Go for other HTML
  ([0077](../docs/adr/0077-port-html2text-for-the-html-of-the-markdown-renderer.md)).
- **emoji.** Do not replace a Unicode emoji with a Twemoji image. It stays a character
  ([0079](../docs/adr/0079-show-unicode-emoji-as-characters.md)).
- **humanize.** Only the templates and `stats` use it. `naturaltime` becomes
  `humanize.RelTime(value, now, "ago", "from now")` of go-humanize. Its words are
  different: "1 minute ago" and not "a minute ago", weeks, and no months after one year.
  The owner accepted these differences in the review of #145, because the text is only for
  a person who reads a page.
- **python-dateutil.** Use `time.Parse` with the layouts that each site needs. For the
  `Date` header of a signed request, see `dateutil.parser.parse` in §2.
- **cachetools.** Keep the size and the TTL of the original. `LFUCache` becomes
  `internal/lfu`, as `functools.lru_cache` becomes `internal/lru`. `TTLCache` becomes
  `internal/ttlcache`
  ([0078](../docs/adr/0078-keep-the-license-notices-of-a-ported-library-in-its-package.md)).
- **invoke** ([0019](../docs/adr/0019-run-the-server-and-the-workers-in-one-process.md)).
  A subcommand has the name of its `inv` task. The two worker tasks become flags of
  `serve`.
- **supervisor, greenlet.** The port runs as one process
  ([0019](../docs/adr/0019-run-the-server-and-the-workers-in-one-process.md)).
- **Brotli.** The port uses Go's default content encodings
  ([0027](../docs/adr/0027-keep-go-default-content-encodings.md), §2, "HTTP").
- **boussole, libsass.** The port has no SCSS
  ([0011](../docs/adr/0011-replace-scss-with-plain-css.md)).

These are banned everywhere:

- cgo and `unsafe`
- `reflect`, except inside `encoding/*`
- an `init()` function that reads a file or the network
- web frameworks, ORMs and dependency-injection libraries

## 2. Python constructs: one translation each

Each Python construct that Go does not have gets exactly one translation in this section.
An implementer who uses another translation for a listed construct breaks a rule. A
reviewer who finds a construct that this section does not list reports it as an amendment.

### Types and values

- **`None` for a missing value** → a pointer `*T`, when the value can be missing in the
  original. Do not use a sentinel value (`""`, `0`, `-1`) for a missing value, unless the
  original uses that sentinel.
- **`str | None` from a nullable column** → `*string` in the row struct. Only the scan
  code of `internal/database` uses `sql.NullString`.
- **`RawObject` (`dict[str, Any]`)** → `app.RawObject`, declared as
  `type RawObject map[string]any`.
  - A `RawObject` and a `map[string]any` assign to each other without a conversion. So the
    packages that `internal/app` imports use `map[string]any`.
  - `encoding/json` decodes a nested object as `map[string]any`, not as `RawObject`. So a
    type assertion on a nested value checks for `map[string]any`. The result assigns to a
    `RawObject` directly.
  - JSON numbers decode as `float64`. Use the `json.Number` decoder only where the
    original compares integers. The row says where.
- **A `RawObject` that Go code builds** → holds only the types that `encoding/json` makes
  for `any`: `string`, `float64`, `bool`, `nil`, `[]any` and `RawObject`. An integer
  constant can stay an `int`. Do not put a `[]string`, a `[]RawObject`, a pointer or a
  struct in a `RawObject`. The code that reads a `RawObject` (for example, the port of
  `as_list`) checks for the JSON types only.
- **A `dict` that always has the same keys, used as a record** → a struct.
- **A `dict` whose order reaches output** → a slice of pairs, or keys in the order of
  insertion. Python keeps the insertion order of a `dict`. Go does not keep the order of a
  map. The rows give each site.
- **`list[T]`** → `[]T`. `nil` and an empty slice are the same, with two exceptions:
  - The original makes a difference between `None` and `[]`.
  - The slice goes into a nullable JSON column. There, `nil` is SQL NULL, and the original
    stores `[]`
    ([0044](../docs/adr/0044-access-sqlite-through-database-sql-with-a-transaction-from-the-first-write.md)).
    So a function whose result can go into such a column starts from `[]T{}` where the
    original starts from `[]`. A form list from `getlist` becomes non-nil before the port
    stores it.
- **`set[T]`** → `map[T]struct{}`. When the order reaches output, iterate in sorted order.
- **A returned `tuple`** → several return values.
- **`enum.Enum`** → `type X string` with constants (names in §4).
  - The value of a constant is the Python member's name (`"PUBLIC"`), because SQLAlchemy
    stores names ([0003](../docs/adr/0003-keep-wire-and-disk-compatibility.md)).
  - The enum has no method for the member's value. Where the original uses `.value`, the
    port converts the name at that place. The one use is `notification_type.value` in
    `boxes.py:59`, which becomes `strings.ToLower(string(t))` (review of #82).
- **`int`** → `int64` for columns and IDs, `int` for all other values.
- **`float`** → `float64`.
- **The truth value of a typed value (`if x:`)** → an explicit test that the type gives:
  `x != ""`, `len(x) > 0`, `x != nil`. In Python, `0`, `""`, `[]`, `{}` and `None` are
  false.
- **The truth value of a `RawObject` value (`if ro.get("summary"):`)** →
  `ro.Truthy("summary")`. The method `func (o RawObject) Truthy(key string) bool` gives
  Python's truth value of `o[key]`. A missing key is false.
- **`datetime`** (aware, UTC) → `time.Time` in UTC. `now()` from `app/utils/datetime.py`
  becomes `datetime.Now()`. `datetime.utcnow()` becomes `time.Now().UTC()`, not
  `datetime.Now()`.
- **`str` index, slice and `len`** → `[]rune` when the original counts characters. Python
  counts code points. Go's `len` counts bytes. Use bytes only for text that is always
  ASCII (hashes, IDs).
- **`str.lower()` on text that reaches output** → `text.PyLower`. Go's `strings.ToLower`
  differs from Python for some characters (U+0130, the final sigma). For example, hashtags
  in lower case federate.
- **f-string, `%`, and `.format` on a constant template** → `fmt.Sprintf` or `+`. The
  output text is the same.
- **`.format` on a template from the config or the network** →
  `strings.ReplaceAll(template, "{field}", value)` for the documented field. A template
  with `{{`, `}}` or another field gives another result than Python's
  ([0030](../docs/adr/0030-use-the-standard-library-for-urls-base64-and-templates.md)).
- **`urlparse(u).hostname`** → `url.Parse(u)`, then `text.PyLower(u.Hostname())`. An empty
  host is Python's `None`. When `url.Parse` gives an error, take the path that the
  original takes for a URL without a host
  ([0030](../docs/adr/0030-use-the-standard-library-for-urls-base64-and-templates.md)).
- **`urllib.parse.quote(s)`** → `url.QueryEscape(s)`. The text is different for `/` and
  for a space, but it decodes to the same value
  ([0030](../docs/adr/0030-use-the-standard-library-for-urls-base64-and-templates.md)).
- **`base64.urlsafe_b64decode(s)`** → `base64.URLEncoding.DecodeString(s)`. Where the
  original calls `.decode()` on the result, also check `utf8.Valid`. Go refuses characters
  outside the base64 alphabet. Python ignores them
  ([0030](../docs/adr/0030-use-the-standard-library-for-urls-base64-and-templates.md)).
- **Python parsers of remote input**
  ([0034](../docs/adr/0034-use-the-standard-library-for-remote-input.md)). The standard
  library refuses some values that Python accepts:
  - `int(s)` → `strconv.Atoi(strings.TrimSpace(s))`
  - `base64.b64decode(s)` → `base64.StdEncoding.DecodeString(s)`
  - `dateutil.parser.parse(s)` on a `Date` header → `http.ParseTime(s)`, then
    `time.Parse(time.RFC1123Z, s)`
  - `str.split()` → `strings.Fields(s)`
- **`mimetypes.guess_type(url)[0]`** → `mime.TypeByExtension(path.Ext(u.Path))`. It gives
  `nil` when the URL does not parse or the extension is unknown.
- **`sorted(...)`, `list.sort(...)`** → `slices.SortStableFunc`. Python's sort is stable.
  `slices.SortFunc` is not stable.
- **`json.dumps`** → `encoding/json` with `SetEscapeHTML(false)`. The keys of an object
  can be in another order than Python's, and the spaces and escapes can differ
  ([0035](../docs/adr/0035-tolerate-another-encoding-of-json.md)). Python does not escape
  `<`, `>` and `&`. Go escapes them by default. For the JSON columns, see "Database".
- **`re`** → `regexp`. Compile each pattern at package level with `regexp.MustCompile`.
  `re.match` matches at the start of the text only. `re.search` matches anywhere. No
  pattern of the original uses lookaround or backreferences.

**Unicode classes in a pattern.** Python's `\w`, `\d` and `\s` match Unicode characters.
Go's match ASCII only. For example, Go's `#\w+` finds the tag `caf` in `#café`. So never
copy `\w`, `\d` or `\s` from a Python pattern. Use this table. A test of every code point
against the original's Python gives this table.

| Python | Go                                     |
| ------ | -------------------------------------- |
| `\w`   | `[\p{L}\p{N}_]`                        |
| `\d`   | `\p{Nd}`                               |
| `\s`   | `[\t\n\v\f\r\x{1c}-\x{1f}\x{85}\p{Z}]` |

- Inside a bracket expression, put the parts in directly. `[\d\w]` becomes
  `[\p{Nd}\p{L}\p{N}_]`.
- `internal/text` declares the parts of `\s` once, as `PySpace`.
- Go's `\b` is ASCII only. The one pattern with `\b`, `_URL_REGEX` in `app/source.py`,
  keeps Go's `\b`
  ([0063](../docs/adr/0063-find-urls-with-the-linkify-extension-of-goldmark.md)).
- A character that Unicode 15.0 added can match in another way
  ([0024](../docs/adr/0024-tolerate-unicode-version-differences.md)).

### Control flow and errors

- **A function that can raise** → returns an `error` as its last result. A function that
  cannot fail in the original returns no error.
- **`raise SomeError(...)`** → `return ..., &SomeError{...}`, or a wrapped sentinel error.
  - Each Python exception class becomes a Go error type with the same name. Add the suffix
    `Error` only if the name does not have it (`FetchError`, `ObjectIsGoneError`,
    `InvalidURLError`).
  - A subclass has an `Unwrap` method that returns its parent's type. So `errors.As`
    matches as `except` does.
- **`except X:`** → `errors.As(err, &x)` or `errors.Is(err, x)`. Catch exactly the errors
  that the original catches.
- **`except Exception:` that logs and continues** →
  `if err != nil && ctx.Err() == nil { log; continue }`.
  - Python also catches defects here, such as `KeyError` and `TypeError`. Go code cannot
    catch them. So in such a block, a type assertion or a map lookup that can fail checks
    its `ok` result and takes the same path.
  - An error with `ctx.Err() != nil` goes back to the caller unchanged (see
    "Cancellation").
- **`try` and `finally`** → `defer`.
- **`with`** → an explicit open, then `defer` for the close.
- **`assert cond`** → `if !cond { panic("assertion failed: …") }`.
  - An assert marks a defect in the program. The original runs with asserts on.
  - Only two places recover a panic. The recover layer turns it into a 500, as for an
    uncaught `AssertionError`. Each worker recovers a panic in one message (see "A panic
    in a worker").
- **`raise HTTPException(status, detail)`** →
  `return &httperror.ServerError{Status: status, Detail: detail}`
  ([0033](../docs/adr/0033-put-the-server-error-in-its-own-package.md)). This is an error
  that our server sends to its client. The handler wrapper writes it (see "HTTP"). Headers
  go in its field `Header http.Header`.
- **`resp.raise_for_status()`** → `resp.RaiseForStatus()`, which returns an
  `*httpclient.ClientError` for a status that is not 2xx. This is an error status that our
  client got from another server.
  - When the same function catches the error and tests its status, test `resp.IsSuccess()`
    and `resp.StatusCode` instead. Do not make an error only to unwrap it.
  - `except httpx.HTTPStatusError` matches it with `errors.As`.
  - When no translated `except` catches a `ClientError`, the recover layer gives a 500.
    The port never sends the remote status.
- **`except httpx.HTTPError:`** → `if httpclient.IsHTTPError(err)`. `IsHTTPError` is true
  for a `ClientError` and for a transport error (`*url.Error`), as in httpx.
- **A `KeyError` or `IndexError` that reaches a handler** → an error that gives the
  same 500. Where the original crashes on bad input, the Go code returns an error. Mark
  the site `BUG(port):`.
- **Default and keyword arguments** → explicit arguments at every call. A function with
  many optional parameters takes an options struct named `<Function>Options`.
- **Decorators** (`@router.get`, `@lru_cache`) → an explicit registration in the same
  file, or a hand-written cache.
- **Generators** → `iter.Seq[T]` or `iter.Seq2[T, error]`. The original has only two
  generators:
  - FastAPI's `get_db_session` becomes an explicit session (see "Database").
  - httpx's `auth_flow` in `app/httpsig.py` becomes a function that signs the request.

**Cancellation.** Some `except Exception` blocks of the original ignore an error on
purpose, for work that is optional. For example, `fetch_actor` logs a failed refresh and
returns the cached actor. The Go version ignores the same errors, but not a cancellation:

1. In the original, `wait_for(save_to_inbox(...), timeout=60)` cancels the task when the
   time expires. `CancelledError` is not an `Exception`, so no `except Exception` catches
   it. The worker gets it and takes its timeout path.
2. In Go, an expired context is an ordinary error. So a block that ignores errors returns
   an error with `ctx.Err() != nil` unchanged.
3. A function that runs under a time limit, for example `SaveToInbox`, tests `ctx.Err()`
   before it returns nil. If the time expired, it returns the context error.
4. The worker gets the context error and takes its timeout path, as in the original. The
   same applies at shutdown.

**A panic in a worker.** Each worker recovers a panic where the original has
`except Exception` for one message: around `save_to_inbox` (`app/incoming_activities.py`)
and around the send (`app/outgoing_activities.py`). The worker then does these steps:

1. It makes the error `fmt.Errorf("panic: %v", r)`.
2. It takes the path of that `except` block exactly. It logs, then rolls back and reloads
   (incoming worker only).
3. It stores the error text in the column `error`. For a panic, the text is the error, a
   newline and `debug.Stack()`
   ([0023](../docs/adr/0023-store-go-error-text-instead-of-tracebacks.md)).
4. It calls `setNextTry`, then commits as the original does.

Only `setNextTry` sets `is_errored`, when the tries reach `_MAX_RETRIES`. So the port
retries a panic with backoff, as the original retries any error
([0019](../docs/adr/0019-run-the-server-and-the-workers-in-one-process.md)).

### Async

- `async def f(...)` becomes `func f(ctx context.Context, ...)`. `await` disappears. Each
  function that does blocking I/O (database, network, files) takes `ctx` as its first
  parameter, whether or not it is `async` in Python. An `async` function is a strong sign
  of blocking I/O. For example, `check_url` resolves a host name, so it takes `ctx`.
- `asyncio.wait_for(x, timeout=t)` becomes `context.WithTimeout`. The caller gets the
  context error when the time expires (see "Cancellation").
- The loops of the workers (`app/utils/workers.py`) become goroutines that the server
  starts ([0019](../docs/adr/0019-run-the-server-and-the-workers-in-one-process.md)). Keep
  the sleeps of the original (0.5 s after a message, 2 s when idle) and its order of work.
- **Each wait ends on a cancel**
  ([0056](../docs/adr/0056-end-each-wait-of-a-worker-on-a-cancel.md)). When the server
  stops, it cancels the context of the workers, and each worker must stop. So a function
  that takes `ctx` gives it to each call that can wait: the methods of `database.Session`,
  `httpclient` requests made with `http.NewRequestWithContext`, and `exec.CommandContext`
  for a subprocess. A sleep or a wait on a channel is a `select` on `ctx.Done()`. Such a
  function does not call `time.Sleep`, `context.Background()`, `context.TODO()` or
  `context.WithoutCancel`. The one exception is a cleanup that must run after a cancel,
  for example the rollback in `Session.Close`. It has a comment that says why. No time
  limit applies: the worker must stop, but it can finish the current call first.
- FastAPI's `BackgroundTasks` has one use: it closes the HTTP client of the media proxy
  after the response. It becomes a `defer`.

### Database

[0044](../docs/adr/0044-access-sqlite-through-database-sql-with-a-transaction-from-the-first-write.md)
gives the reasons for these rules.

- **Sessions.** `AsyncSession` becomes `*database.Session`.
  - A session holds one connection from its first statement. It starts a transaction at
    its first write (`Exec`, `Insert`, `Update`), as Python's `sqlite3` module does. A
    read before the first write runs outside a transaction.
  - `commit()` becomes `Commit()`. A `close()` without a commit rolls back.
  - A caller closes the rows of `Query` before the next statement of the session and
    before `Close`: `defer rows.Close()` right after the error check, in a function that
    reads all the rows. Open rows keep a read snapshot, and they block `Close`.
  - A session runs one transaction at a time. The first statement after a commit or a
    rollback starts the next transaction. For example, the outgoing worker keeps one
    session for all its life.
  - An HTTP request has one session, as FastAPI gives the same `get_db_session` session to
    all the dependencies and the handler of a request. `database.SessionMiddleware` opens
    the session, puts it in the request context and closes it after the response. A
    middleware or a handler gets it with `database.SessionFromContext`, which panics when
    the request has no session: that is a defect of the routes.
- **A failed write.** In SQLAlchemy, a failed flush sets the session to "pending
  rollback". Then every flush, query and commit fails until a rollback. SQLite keeps the
  transaction usable after a failed statement. So the Go session keeps the failed state
  itself:
  - The failed state belongs to the current transaction. The session keeps that
    transaction in a private type, with its first write error.
  - Each later statement and `Commit` returns that error. Only `Rollback` ends the failed
    transaction. The next transaction starts clean.
  - `Rollback` returns no error. After some errors, SQLite ends the transaction itself,
    and then `ROLLBACK` fails. Python's `sqlite3` sends no `ROLLBACK` then. The Go session
    discards its connection, which ends any transaction, and its next statement takes a
    new one.
  - The call sites stay one to one. The code between the failure and the next statement
    runs, as in the original.
- **Write-through.** The original's session has `autoflush=True`, so each change goes to
  the database before the next query. The Go session writes each change at once:
  - An assignment to a column of a loaded row becomes a struct assignment and then
    `session.Update(ctx, row, "column", …)`. Assignments that come one after the other
    share one `Update`, before the next statement that reads the database.
  - `session.add(new)` becomes `session.Insert(ctx, row)`. `Insert` sets the row's ID and
    the defaults (`default=now`, `default=False`), as SQLAlchemy does.
  - An assignment of a SQL expression, such as `announces_count + 1`, becomes
    `session.Exec(ctx, sql, args...)` with the expression in the SQL. `session.Update`
    would write the value in the struct, which can be old. The struct field stays
    unchanged, as in SQLAlchemy.
  - `flush()` disappears. `refresh(row)` becomes a new load of the row.
- **`VACUUM`.** SQLite refuses `VACUUM` inside a transaction. So `VACUUM` runs through
  `database.ExecNoTx(ctx, sql)` on the connection pool. Use `ExecNoTx` for `VACUUM` only.
- **No identity map.** SQLAlchemy gives the same object for each load of a row, and keeps
  its old values after a commit (`expire_on_commit=False`). Each Go load gives a new
  struct with the current values of the database. So:
  - Where the original changes a row through one reference and reads it through another,
    pass the same Go struct.
  - Where the original reads an old value from a cached object, read the same old value.
    Mark the site `BUG(port):`.
- **Queries.** A SQLAlchemy `select(...)` becomes one SQL string constant with `?`
  parameters, next to the function that runs it. The session takes only constants (the
  type `sqlConstant`). An `in_()` with a list of any length becomes
  `IN (SELECT value FROM json_each(?))`, with the list as one JSON argument. A query with
  an optional filter becomes one constant for each form. `joinedload` becomes a JOIN or a
  second query, as the row says. Keep `ORDER BY` and `LIMIT` exactly.
- **Row structs.** Each model class of `app/models.py` becomes a struct in
  `internal/app/models.go`. The fields have the same names in MixedCaps, and each has a
  `db:"column_name"` tag. One function per model scans its rows.
- **Formats on disk.** These come from databases that the original wrote, and from the
  SQLite type processors of SQLAlchemy 1.4.48:

  - `DateTime(timezone=True)`: the text `YYYY-MM-DD HH:MM:SS.ffffff`, always with six
    fraction digits. SQLAlchemy stores the time without its offset. All the values are
    UTC. The Go codec writes UTC in this format, and reads the text as UTC.
  - `Enum`: the member's name as text (`DIRECT`, `UNDO_LIKE`).
  - `Boolean`: the integer `0` or `1`. `None` is NULL.
  - `JSON`: the text that Python's `json.dumps` writes. The separators are `", "` and
    `": "`. Non-ASCII characters are `\uXXXX`. `<` is not escaped. A float has a fraction
    (`1.0`). Keys are in the order of insertion. An omitted column is SQL NULL, and an
    explicit `None` is the JSON text `null`. The Go codec writes the same values, not the
    same bytes, and it writes SQL NULL for a nil value
    ([0044](../docs/adr/0044-access-sqlite-through-database-sql-with-a-transaction-from-the-first-write.md)).
  - The database is in WAL mode. `alembic_version` holds `a209f0333f5a`.

  The codecs are in `internal/database`. Never format these values at a call site.

- **Schema.** On an empty database, the port makes the schema of Alembic's head revision.
  It changes the schema only through `internal/database/migrations`.

### HTTP

**Routes.** Each FastAPI route becomes a method of `*web.Server`. `internal/web/main.go`
registers it with the same method and path. Keep the status codes, headers, content types
and redirect targets exactly. JSON that federates keeps its exact keys and values. Its
keys can be in another order
([0035](../docs/adr/0035-tolerate-another-encoding-of-json.md)).

**The layers.** From the outside to the inside, a request goes through these layers:

1. The recover layer.
2. ProxyHeaders.
3. The port of `CustomMiddleware`.
4. The mux, and the middleware of each route.
5. The handler wrapper and the handler.

**Middleware.** A middleware is a function that wraps one `http.Handler` in another, for
example `middleware.Cached(server.ServeImage)`.

- The logic of a FastAPI dependency stays in the port of its Python file. Its middleware
  adapter, which gives `func(http.Handler) http.Handler`, is in the same package. For
  example, `EnforceHTTPSig` and its adapter are in `internal/app/httpsig.go`.
- An adapter outside `internal/web` cannot import `internal/web`. So it takes the function
  that writes an error response as a parameter, for example
  `HTTPSigMiddleware(writeError)`.
- Middleware that has no Python dependency of its own, for example `Cached`, is in
  `internal/web/middleware`.
- A FastAPI dependency that only accepts or refuses a request becomes middleware:
  `user_session_or_redirect`, `verify_csrf_token`, `basic_auth`, `_check_0rtt_early_data`.
- A dependency that gives a value to the handler becomes an explicit call at the start of
  the handler: `get_db_session`, `httpsig.httpsig_checker`.
- `verify_access_token` and `httpsig.enforce_httpsig` refuse a request and also give a
  value. Each becomes middleware that puts its value in the request context. The handler
  reads it with a typed function and does not run the check again. FastAPI runs a
  dependency only once per request.
- Each middleware checks only its own input
  ([0025](../docs/adr/0025-let-each-layer-check-its-own-input.md)). The handler parses the
  body and checks its own fields. So a bad request gets the answer of the first layer that
  refuses it. When all the middleware accepts a request, the handler gives FastAPI's 400
  for a body that it cannot parse.
- The CSRF middleware refuses a missing or empty `csrf_token` with a 422. The body is that
  of a `form.ValidationError` for that one field (see "Forms"). The middleware refuses an
  invalid token with a 403.

**The handler wrapper** writes two kinds of error:

- An `httperror.ServerError`, as `custom_http_exception_handler` (`app/main.py`) does. It
  writes the status and the headers of the field `Header`. When the `Accept` header starts
  with `text/html` and the status is from 400 to 599, it renders `error.html` with that
  status. The title is "Oops, nothing to see here" for 404, "Oops, something went wrong"
  for 500, and the detail for other statuses. For other requests, it writes
  `{"detail": <the detail, or the status phrase>}`.
- A `form.ValidationError`, as a 422 (see "Forms").

For any other error, the wrapper panics with the error. It writes nothing to the response.

**The 500.** In the original, Starlette writes the 500 for an uncaught exception. It does
this outside `CustomMiddleware`, so the 500 has no security headers, and the access log
shows `status_code=None`. The port does the same:

- The port of `CustomMiddleware` writes its log line in a `defer`. It writes
  `status_code=None` when the response has no status. It does not recover a panic.
- The recover layer recovers every panic. If the response has not started, it writes
  status 500, the header `Content-Type: text/plain; charset=utf-8` and the body
  `Internal Server Error`, with no other header. It logs the error at level ERROR.

**Routing misses.** The handler of the mux pattern `/` does what Starlette's router does
when no route matches. It checks in this order:

1. If another method has a route for the path, it gives `ServerError{Status: 405}` with an
   `Allow` header that lists the methods of the route. `HEAD` on a `GET` route is such a
   case, because FastAPI adds no `HEAD`.
2. If the path with a final `/` added or removed has a route, it gives a 307 to that path.
   It keeps the query string.
3. In all other cases, it gives `ServerError{Status: 404}`.

**Static files.** `/static` and `/custom_emoji` port Starlette's
`StaticFiles(html=False)`. Do not use `http.FileServer`.

- A directory, with or without a final `/`, gives `ServerError{Status: 404}`. A missing
  file gives the same. Never send a list of files.
- A method other than `GET` and `HEAD` gives `ServerError{Status: 405}`.
- A file gives 200 with these headers:
  - `Content-Type` from the extension, with `; charset=utf-8` for `text/*`
  - `Content-Length`
  - `Last-Modified`
  - `ETag`: the md5 of the file's mtime and size, without quotes, as Starlette makes it.
- A matching `If-None-Match` or `If-Modified-Since` gives 304. The port ignores `Range`.

**Responses** ([0084](../docs/adr/0084-port-the-redirect-and-the-cookie-of-starlette.md)).
`RedirectResponse(url, status_code=n)` becomes `response.Redirect(w, url, n)`, and
`resp.set_cookie(key, value)` becomes `response.SetCookie(w, key, value)`. Do not use
`http.Redirect` or `http.SetCookie`. They write other headers and another body.

**URLs of routes**
([0081](../docs/adr/0081-keep-the-route-table-in-a-package-of-its-own.md)).
`request.url_for(name, **params)` becomes `route.URL(r, route.Name, params...)`, and
`url_path_for(name, **params)` becomes `route.Path(route.Name, params...)`. The name is a
constant of `internal/route`, as `route.JSONFeed`. The scheme and the host come from the
request, after ProxyHeaders. The path comes from the route table in `internal/route`, with
the path parameters quoted. Never use `config.BaseURL` for `url_for`. A route of the port
gets its path from the same table.

**ProxyHeaders.** Port uvicorn 0.18.3's `ProxyHeadersMiddleware`. It acts when the peer is
in `trusted_hosts`, or when `trusted_hosts` contains `*`:

- The scheme becomes `X-Forwarded-Proto` without its spaces. The port does not check the
  value.
- With `*`, the client host becomes the first entry of `X-Forwarded-For`. Otherwise, it
  becomes the last entry that is not in `trusted_hosts`. The port becomes 0.

Only the access log line uses these values.

**Query parameters.** A query parameter is missing only when its key is missing. An empty
value (`?ap_id=`) is a value. A repeated key gives its last value, as Starlette's
`query_params[key]` does. `getlist` gives all the values.

**Forms.** The form helpers are in `internal/form` (§4).

- Multipart parsing keeps up to `form.MaxMemory` in memory, and the rest in temporary
  files. `form.MaxMemory` is 1 MiB, Starlette's `UploadFile.spool_max_size`.
- Starlette makes an `UploadFile` from a multipart part with `filename=""`. Go makes a
  plain value from it. So where the original takes `len(files)` of a `list[UploadFile]`,
  also count each value of `files` that is `""`.
- A missing or invalid field gives
  `&form.ValidationError{Errors: []form.FieldError{{Loc, Msg, Type}}}`. `Loc` is a `[]any`
  (§3).
- The handler wrapper writes a `form.ValidationError` as a 422 with the body
  `{"detail":[{"loc":...,"msg":...,"type":...}]}`.
- A required form field treats an empty value as missing. A required query field does not.
- The messages are:
  - `field required` (`value_error.missing`)
  - `value is not a valid integer` (`type_error.integer`)
  - `value could not be parsed to a boolean` (`type_error.bool`)
- A JSON body that does not decode gives one `FieldError` with `Loc` `["body", offset]`,
  `Type` `value_error.jsondecode` and Go's error text as `Msg`. It has no `ctx`
  ([0034](../docs/adr/0034-use-the-standard-library-for-remote-input.md)).
- Go's parser reads the body. `await request.form()` and the `Form(...)` parameters of a
  route become `r.ParseMultipartForm(form.MaxMemory)`, which also parses a URL-encoded
  body. Then read the fields from `r.PostForm`, not from `r.Form`, which also holds the
  query.
  - Ignore `http.ErrNotMultipart`. Starlette gives an empty form for a body of another
    content type.
  - At a route with `Form(...)` parameters, FastAPI parses the body before the handler. A
    body that does not parse gives a 400 with the detail
    `There was an error parsing the body`.
  - Where the handler calls `request.form()` itself, a body that does not parse raises an
    exception. Return the error with context, which gives a 500.
  - A route does not remove the temporary files of the form. The server wraps each route
    in `form.RemoveFiles`, inside `database.SessionMiddleware` and each other middleware
    that passes a copy of the request.

**The request ID.** The port of `CustomMiddleware` makes the request ID and puts it in the
request's `context.Context`. A `slog.Handler` in `internal/web` adds the ID to each log
line. Without an ID in the context, it adds `no_req_id` (see "Logging").

**The client.** httpx calls become calls on an `*httpclient.Client`. Make or reuse the
client where the original makes or reuses its `httpx.AsyncClient`. `Client.Do` gives an
`*httpclient.Response` with the whole body, as an httpx call that does not stream.
`client.get(url, params=params, headers={"User-Agent": config.USER_AGENT})` becomes
`Client.Get(ctx, url, params)`. `Client.Do` sets the User-Agent from `config` on each
request, as each request of the original does. Keep the timeouts, the redirect policy, the
other headers, and the HTTP/2 use.

- httpx applies its timeout to each phase. `http.Client.Timeout` limits the whole
  exchange, so it would stop the streamed body of the media proxy. Never set
  `http.Client.Timeout`.
- Translate `httpx.Timeout(t)` as follows. httpx's default `t` is 5 s.
  - `net.Dialer{Timeout: t}` for the connection
  - `Transport.TLSHandshakeTimeout` and `Transport.ResponseHeaderTimeout` set to `t`
  - a read limit of `t` on each read of the body. A reader wrapper starts a timer again at
    each `Read`, and cancels the request when the timer expires.
- `httpx.AsyncHTTPTransport(retries=n)` tries a failed connection again `n` times.
- A timeout error keeps `Timeout() == true`. So the translations of
  `except httpx.TimeoutException` still match it.
- Keep the default compression of `http.Transport`
  ([0027](../docs/adr/0027-keep-go-default-content-encodings.md)). Do not set
  `Accept-Encoding` on the port's own requests. Do not decode `deflate` or `br`.
- The media proxy is the exception. It sends the browser's `Accept-Encoding` header to the
  remote server unchanged, as the original does.

### Models

- A pydantic model becomes a struct. Its JSON tags are the Python field names or aliases.
  The model's validation becomes a `Validate() error` method. Call it where the original
  makes the model.
- A model that converts its input (for example, the number `5` to the string `"5"`) gets
  `Parse<Model>(raw app.RawObject) (*<Model>, error)` in place of `Validate`. It decodes
  the values, converts them and checks them as pydantic does.
- `Config` in `app/config.py` becomes `config.Config`. Its defaults and validators keep
  their exact behavior.

### Module state

- A module constant that Python calculates at import time (`config.ID`, `BASE_URL`,
  `LOCAL_ACTOR`) becomes a package variable. An explicit `Load` or `Init` function sets
  it. In a package with more than one translated file, the name is `Init<File>`, for
  example `InitActivityPub`. `main` calls these functions in the import order of the
  original. No `init()` reads a file.
- A module cache becomes a package variable with a mutex.

### Signed tokens

`itsdangerous.URLSafeTimedSerializer` signs the session cookie and the CSRF tokens with
`CONFIG.secret` and a salt. The port makes the same tokens, byte for byte
([0003](../docs/adr/0003-keep-wire-and-disk-compatibility.md)). A token has these parts:

1. the compact JSON payload, compressed with zlib when that is shorter (then it starts
   with `.`)
2. base64url without padding
3. the timestamp
4. the HMAC-SHA1 signature, with itsdangerous's default key derivation from the secret and
   the salt

So the admin sessions stay valid after the change to the port. The `hmac_sha256` URLs of
the media proxy are a wire format too, so they are also the same byte for byte.

### Code blocks

`app/source.py` writes a fenced code block as
`<pre><code data-microblogpub-lexer="ALIAS">`, without highlighting. `ALIAS` is the first
alias of the Pygments lexer. So:

- The Go code gets `ALIAS` from `highlight.LexerAlias(language)`: the first alias of the
  chroma lexer, changed to a Pygments alias where Pygments does not have chroma's.
- An empty language, or one that chroma does not have, gives no attribute.

Chroma highlights the code only when a template shows it. For an alias that Chroma does
not know, use Chroma's plain-text lexer
([0026](../docs/adr/0026-render-code-of-an-unknown-language-as-plain-text.md)). The style
is a chroma style with chroma's CSS. Chroma writes the HTML in the layout of Pygments,
with the class `chroma` on the `pre`
([0043](../docs/adr/0043-highlight-code-with-the-styles-and-lexers-of-chroma.md)).

### Logging

- `logger.info(f"...")` becomes `slog.InfoContext(ctx, "...")`, with the same message
  text. The other levels use the other `...Context` functions. The context gives the
  request ID (see "HTTP").
- Keep the level. Do not add log lines.
- `logger.exception` becomes `slog.ErrorContext`, with the error as an attribute. When the
  original then raises the error again, the port returns it with context and does not log
  it (`STYLE.md`, rule 1.4).
- A value that is not a string uses Go's `%v` in place of Python's `repr`
  ([0029](../docs/adr/0029-log-values-with-go-formatting.md)). The message shows the same
  information as the original:
  - each item of a list, a set or a map, and each field of a struct
  - the difference between `None` and an empty string
  - the content of a pointer, not its address
- Use `%q` for a string, or a list of strings, when a value can contain a space.

### Rules from the kit

**The BUG rule.** When the original has a defect, the port has the same defect. Mark the
site `BUG(port):` with one line that describes the defect. Also name the judge scenario
that shows it, if one exists. The judge expects the defect. The port corrects the defect
after parity, in a separate change (`migration-kit/prompts/06-post-parity.md`).

The owner can decide, case by case, to fix a defect before parity when no test depends on
it. An ADR records each such fix, for example
[0051](../docs/adr/0051-fix-the-defects-of-the-webfinger-lookup.md). An agent never makes
this decision. It applies the BUG rule, names the defect in its report, and asks the owner
in a review comment on the line of the defect in the PR. This is not a general rule: the
owner decides each defect.

**The error-kind rule.** A Python function can fail in two ways. Go keeps them apart:

- An exception that the original does not catch becomes a returned `error`.
- A `None` or `False` that the original returns for "not found" or "not valid" stays a
  value (`nil`, `false`). It is not an error.

The row of each site gives its kind.

**The UNKNOWN rule.** When this file and the inventory do not decide a case, use the most
conservative Go translation. Mark it `TODO(port):` with the open question. Then continue.

## 3. Dynamic values and markers

The port needs no `unsafe`. Dynamic data is the only escape hatch.

- Use `any` only in these places: the values of a `RawObject`, the JSON-LD code, and
  `form.FieldError.Loc`.
- A type assertion on such a value always uses two results (`v, ok := x.(string)`). When
  the value has another type, take the path that the original takes. Decide with `ok`. A
  truthiness test before the assertion does not replace it: a value of another type, such
  as a list, is truthy too.
- In Python, `==`, `!=` and `in` with a value of another type give `False`. They do not
  raise. For example, `5 in {"a"}` is `False`, and a query `ap_id == 5` finds no row. Take
  the not-equal or not-found path.
- Take an error path only where Python raises an exception. Examples: an index on a
  number, `.get` on a list, a string method on a number. This error is the translation,
  not a defect, so it needs no `BUG(port):`.
- A value from the network whose type the spec prohibits (ActivityStreams 2.0,
  ActivityPub) → return an error, also when the original accepts the value. It needs no
  marker. When the spec allows a type that the original does not handle, apply the BUG
  rule.
- Each deferred decision has one of these markers. Write the marker exactly so, because
  later steps search for it.
  - `TODO(port):` work that the port must do before parity. Examples are an open question
    of the UNKNOWN rule and a difference from the original that no ADR approves. Other
    examples are a declaration without its body, and a test that waits for a function that
    is not translated. The `todos` count of the `PORT STATUS` line counts only this marker
    (§6).
  - `TODO(post-parity):` a change after parity, such as a refactor, a new type or the
    removal of global state. The code is correct for parity without the change. When the
    change needs more than the comment can hold, the comment points to a note in
    `migration/post-parity/`.
  - `BUG(port):` a defect of the original that the port keeps (the BUG rule, §2).
  - `PERF(port):` a slow translation, with the fast version (§0).
- Do not write "after parity" in a `TODO(port):`. Such a change gets `TODO(post-parity):`.

## 4. Files, order and names

**Paths.** `migration/depmap/layout.tsv` gives the Go file of each Python file.
`migration/manifest.tsv` lists the work. A Python file that the kickoff (prompt 04)
divides into several units still becomes one Go file.

**Order of translation**
([0032](../docs/adr/0032-translate-in-strict-dependency-order.md),
[0036](../docs/adr/0036-translate-in-batches-of-packages.md)).

- Translate the packages in import order. Inside a package, translate the files in import
  order. A file comes after all the files that it imports. So its agent reads their real
  Go code.
- Two cycles of Python files are in `internal/app`. Translate their files in this order:
  1. `activitypub`, `ap_object`, `models`, `actor`, `httpsig`, `source`
  2. `boxes`, `outgoing_activities`
- Before a cycle starts, these 7 names get a declaration in the Go file that owns them:
  `actor.Actor` (`BaseActor`), `actor.LOCAL_ACTOR`, `actor.RemoteActor`, `httpsig.auth`,
  `source.dedup_tags`, `source.hashtagify` and
  `outgoing_activities.new_outgoing_activity`.
- Each declaration has:
  - the signature of a one-to-one translation
  - the members that the earlier files of the cycle use
  - a body that panics with `TODO(port)`
- Before the first route file, these names get a declaration in the same way
  ([0074](../docs/adr/0074-declare-the-core-of-the-http-server-before-the-route-files.md)):
  `Server`, `handlerFunc`, `Server.handle` and `Server.urlFor` in `internal/web/main.go`,
  and `MaxMemory`, `FieldError` and `ValidationError` in `internal/form`. The agent of
  `app/main.py` writes the bodies of `internal/web/main.go`.
- The Jinja templates of `app/templates/` come after `app/templates.py`, in batches of
  their own, before `app/admin.py`. Each template becomes a file of the same name in
  `internal/templates/html/`
  ([0076](../docs/adr/0076-compose-each-page-from-templates-with-typed-data.md)).
- The owner reviews the declarations at the gate before the cycle.
- The agent of the file that owns a declaration keeps the signature and writes the body.
  If the signature must change, the agent writes a `TODO(port)` and reports it. The owner
  decides at the gate of the batch.

**Batches** ([0036](../docs/adr/0036-translate-in-batches-of-packages.md)).

1. A batch holds the files of one package. A large package splits into batches of
   consecutive files, in the order of translation.
2. Two batches that follow each other can join when their Go code together stays under 700
   lines. A file never splits, so a large file is a batch by itself.
3. Inside a batch, at most 3 subagents run at a time. A file starts only when all the
   files that it imports exist.
4. Each batch is one PR, or a stack of PRs with one component and its tests in each
   ([0070](../docs/adr/0070-split-a-batch-into-pull-requests-by-component.md)). The
   owner's review of it is the gate of the batch. The next batch starts after the owner
   merges the PR or the stack.
5. The test files are batches at the end, because they use `internal/apptest`.

**Shared helpers.** A helper that more than one file uses goes in its own package. That
package does not import the packages of its callers. The form helpers of `app/admin.py`
and `app/main.py` are in `internal/form`.

**Packages.** The package name is the last element of the directory: `internal/urlcheck`
has `package urlcheck`. `cmd/microblogpub` has `package main`.

**Tests.** A Python test file becomes the `*_test.go` file that the layout gives. It uses
the external test package of its package (`package app_test` in `internal/app`). Test
helpers are in `internal/apptest`. A test function gets the Python name in MixedCaps, with
the prefix `Test`: `test_fetch_actor` becomes `TestFetchActor`.

**Names.**

- **Functions and variables.** `snake_case` becomes MixedCaps.
  - A public Python name becomes an exported Go name: `fetch_actor` becomes `FetchActor`.
  - A name with a leading `_` becomes an unexported Go name: `_get_public_key` becomes
    `getPublicKey`.
  - A name with a leading `_` that another Go package uses becomes exported:
    `actor._actor_hash` becomes `actor.ActorHash`
    ([0016](../docs/adr/0016-define-the-port-scope-and-layout.md)).
- **Constants.** `UPPER_CASE` becomes MixedCaps: `BASE_URL` becomes `BaseURL`.
- **Initialisms** stay in capitals: `ID`, `URL`, `HTTP`, `JSON`, `HTML`, `AP`. So `ap_id`
  becomes `APID`.
- **Enum members.** A member becomes a constant. Its name is the enum's name without the
  suffix `Enum`, then the member in MixedCaps.
  - `VisibilityEnum.PUBLIC` becomes `VisibilityPublic`.
  - `FetchErrorTypeEnum.TIMEOUT` becomes `FetchErrorTypeTimeout`.
  - The type keeps its Python name, `FetchErrorTypeEnum`.
  - A member with a spelling error gets the correct spelling: `UNAUHTORIZED` becomes
    `FetchErrorTypeUnauthorized`. Its value does not change.
- **Classes.** A class becomes a type with the same name. Its methods keep their names, in
  MixedCaps. A `@staticmethod` becomes a method of the type. For an enum, it is a method
  of the enum value.

**Collisions.** Sometimes two Python names give one Go name in one package. Then the
second name gets a suffix that tells how it is different. The row gives the suffix. This
table lists each collision:

| Python                                   | Go                       |
| ---------------------------------------- | ------------------------ |
| `app/boxes.py` `send_follow`             | `SendFollow`             |
| `app/boxes.py` `_send_follow`            | `SendFollowNoCommit`     |
| `app/indieauth.py` `check_access_token`  | `CheckAccessToken`       |
| `app/indieauth.py` `_check_access_token` | `checkAccessToken`       |
| `app/outgoing_activities.py` `loop`      | `LoopOutgoingActivities` |
| `app/incoming_activities.py` `loop`      | `LoopIncomingActivities` |
| `app/actor.py` `Actor` (the base class)  | `BaseActor`              |
| `app/models.py` `Actor` (the model)      | `Actor`                  |
| `app/models.py` `Actor.ap_id` (column)   | `APIDColumn`             |
| `app/models.py` `Actor.ap_type` (column) | `APTypeColumn`           |
| `app/models.py` `Actor.handle` (column)  | `HandleColumn`           |

- `_send_follow` is exported because `cmd/microblogpub` calls it. It does not commit.
- Both files of the workers define `loop`, and both go to `internal/app`. Each name tells
  which worker the function runs.
- `BaseActor` is an interface. A parameter of type `Actor` or `Actor | None` becomes
  `BaseActor`, with a nil interface for `None`. Never use `*BaseActor`.
- A parameter of type `models.Actor` becomes `*Actor`.
- The three columns of the model `Actor` collide with the methods of `BaseActor`. The
  methods `APID`, `APType` and `Handle` return them. The model embeds `ActorObject` as its
  `ap_actor` column
  ([0057](../docs/adr/0057-share-the-base-actor-properties-through-an-embedded-type.md)).
- The models `InboxObject` and `OutboxObject` embed `ObjectData` as their `ap_object`
  column
  ([0058](../docs/adr/0058-share-the-base-object-properties-through-an-embedded-type.md)).
  Their columns that collide with a method of `BaseObject` get the suffix `Column`:
  `APTypeColumn`, `APIDColumn`, `APActorIDColumn` (inbox only), `APContextColumn`,
  `APPublishedAtColumn`, `ActivityObjectAPIDColumn`, `VisibilityColumn` and
  `OGMetaColumn`. The relation `actor` of `InboxObject` gets the suffix `Relation`:
  `ActorRelation`. The methods of `BaseObject` return these fields.

**The home of each shared declaration:**

- `internal/app/activitypub.go`: `RawObject`, `RawObject.Truthy`, `VisibilityEnum`,
  `AS_PUBLIC`.
- `internal/config`: `AP_CONTENT_TYPE`. `app/config.py` defines it, and
  `app/activitypub.py` only imports it again.
- `internal/app/models.go`: the model structs, `AnyboxObject`.
- `internal/app/actor.go`: `BaseActor`, `LocalActor`, `RemoteActor`.
- `internal/httpclient`: the client constructor, `ClientError`, `IsHTTPError`.
- `internal/database/database.go`: `Session`. `internal/database/codec.go`: the codecs.
- `internal/highlight`: the alias of a fenced code block (`LexerAlias`).
- `internal/httperror`: `ServerError`
  ([0033](../docs/adr/0033-put-the-server-error-in-its-own-package.md)).
- `internal/web/main.go`: `urlFor`, the request ID and its `slog.Handler`.
- `internal/form`: `MaxMemory`, `ValidationError`, `FieldError`, the field validators.
- `internal/config/config.go`: `Config`, the token serializer.
- `internal/text/text.go`: `PyLower`, `PySpace`.

`AnyboxObject` is an interface for an `InboxObject` or an `OutboxObject`. A function that
returns it gives a nil interface for "not found". It never puts a nil `*OutboxObject` in
the interface.

## 5. The gap inventory

Python does not state some facts that Go must state:

- which values can be missing
- which exceptions a call can raise
- which `dict` orders matter
- when the ORM writes and which objects it shares
- which lengths count code points
- which JSON numbers are integers

Implementers do not decide these facts. They find them in `migration/inventory.tsv`, one
row per site. When a site has no row, the inventory has a defect. Report it, apply the
UNKNOWN rule, and continue.

## 6. Per-file obligations

- Each Go file starts with a comment that names its Python file:
  `// Translated from app/boxes.py.`
- Each translation ends with this status line:

  ```
  // PORT STATUS: confidence=[high|medium|low] todos=[N]
  ```

  `N` is the number of `TODO(port)` markers in the file. A reviewer reports a status line
  with a wrong count.

- Comments follow ASD-STE100 in strict mode.
- **Tests of library ports and helpers**
  ([0037](../docs/adr/0037-test-library-ports-against-probes-of-the-original.md)). Each
  port of a library that §1 names, and each helper that §2 names, gets a table test in its
  package, in a file `<file>_test.go` with the package `<package>_test`.
  - The expected values come from a probe of the original's Python 3.11 environment. A
    comment in the test gives the Python expression of the probe.
  - The cases include the inputs where Python and Go's standard library differ.
  - Agents do not run `go test`. CI runs it. The reviewers read the tests as code.
  - A Python test file of the original still becomes its own `*_test.go` file (§4,
    "Tests").
- **Test servers.** A test of a package that fetches a remote document gets the document
  from `internal/testserver`. Do not write another local server for one package.

## 7. Deviation log

Each departure from the documented process gets one entry here. Examples: a skipped pass,
a waived check, a subagent on a model that the model plan did not choose. The owner writes
it at a gate, or approves it there.

- **D1, 2026-11-29.** Stress test round 1. The permission check refused
  `git worktree add`. Translator A and the pilot worked in `git archive` copies of `main`
  in the scratchpad, with no branch (`migration/stress-test/round-1-report.md`). Approved
  by the owner, by the merge of
  [#43](https://github.com/nevkontakte/microblog.go/pull/43).
- **D2, 2026-12-22.** Translation batch 8 (`app/models.py`). The model plan chooses Opus
  for the skeptic reviewers of `models`. The first two reviewers ran on Sonnet. Two Opus
  reviewers then reviewed the final file, and their four findings are applied
  (`migration/translation/batch-08/report.md`).
- **D3, 2026-12-22.** Translation batch 8. The model plan names `claude-sonnet-5-5`. The
  alias `sonnet` of the Agent tool now gives `claude-sonnet-5-6`, at the same price. The
  implementer, the first two reviewers and the test writer ran on it. The tool takes only
  an alias, so later batches also run on Sonnet 5.6 unless the owner decides otherwise.
- **D4, 2026-12-27.** Translation batch 13 (`app/uploads.py`). ADR 0009 keeps the bugs of
  the original until parity. The original loses the palette of a palette image (PNG, BMP
  or TIFF; it stores a GIF as it is) and saves the image almost black. The port keeps the
  palette. No judge test uploads a palette image. Approved by the owner in the review of
  [#104](https://github.com/nevkontakte/microblog.go/pull/104).
- **D5, 2026-12-28.** Translation batch 20 (`app/templates.py`). The model plan sets the
  review judge on Opus. The first judge of `templates.go` ran on Sonnet. A second judge on
  Opus then ruled on the same findings in a separate context, and gave the same verdicts.
  The code needed no change (`migration/translation/batch-20/report.md`).
- **D6, 2026-12-31.** Translation batches 21 to 25. The agent calculated the cost of each
  batch with a script of its own, not with `migration/scripts/session_cost.py`. That
  script started each window at a time that the agent chose. It priced each cache write at
  the one-hour rate, and counted fewer pauses as active time. The owner found the
  difference in the review of #181. The lines of batches 21 to 25 now come from
  `session_cost.py`. The cause: a compaction of the context lost the command. Project rule
  8 in `CLAUDE.md` now names the script, and each session loads that file again after a
  compaction.
