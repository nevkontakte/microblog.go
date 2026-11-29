# Stress test, round 2: queued changes

Round 2 ran on `app/indieauth.py`, `app/activitypub.py` and `app/httpsig.py`
(`selection-round2.md`). Nobody edited the rulebook or the inventory during the round. You
decide each change. Then a separate PR applies the approved changes, as #44 did.

## How to read this file

The terms are the same as in round 1 (`amendments.md`):

- **Translator A** follows the rulebook. **Translator B** writes native Go and never sees
  the rulebook. An inspector compares the two and writes one row for each difference.
- **The pilot** is the production pipeline: an implementer, two reviewers, a third agent
  that rules on their findings, and a fixer.
- **Evidence** is a row ID. `diff-httpsig D13` is row `D13` of `diff-httpsig.tsv`.
  `pilot httpsig R1-9+R2-8` is a row of `pilot/httpsig.confirmed.tsv`. "A's note" is a
  place where translator A wrote that the rulebook gives no rule.
- Each item has a **Status** line: **Decision needed** or **Fix**. A fix corrects a defect
  in the rulebook or the inventory, and needs only your approval.

## Rulebook

### T1. `RawObject.Truthy` cannot be a method

**Status:** Decided. `RawObject` becomes a defined type, as you proposed, and `Truthy`
stays a method. This amends S4 a second time. If round 3 must change it again, the stop
rule of prompt 03 applies.

**The problem.** §2 declares `type RawObject = map[string]any`, an alias. S4 added the
method `func (o RawObject) Truthy(key string) bool`. Go refuses a method on an alias of a
type from another package, so the two rules do not compile together. The pilot and
translator A both found it (`diff-activitypub D01`, native-right).

**Proposal.** Keep the alias. Make `Truthy` a function: `app.Truthy(v any) bool` gives
Python's truth value of a JSON value. `nil`, `""`, `false`, `0`, an empty list and an
empty map are false. A missing key gives `nil`, so `app.Truthy(ro["summary"])` is false.

The other choice is a defined type, `type RawObject map[string]any`. Then the method
works.

**Decision.** The defined type, as you proposed in the review. My first text said that the
other packages must then convert between `map[string]any` and `RawObject`. A probe in Go
1.26 shows that this is not true: a value of one type assigns to the other without a
conversion, because `map[string]any` is not a defined type. The rules become:

- `type RawObject map[string]any`, with the method
  `func (o RawObject) Truthy(key string) bool`.
- `encoding/json` decodes a nested object as `map[string]any`, not as `RawObject`. So a
  type assertion on a nested value checks for `map[string]any`. The result assigns to a
  `RawObject` directly.

### T2. The home of `ServerError`

**Status:** Approved.

**The problem.** §4 puts `ServerError` in `internal/web`. But the files of `internal/app`
also raise `HTTPException`: for example, `app/httpsig.py:222` gives a 401 for a bad
signature. `internal/web` imports `internal/app`, so `internal/app` cannot import
`internal/web`. Translator A followed the rule and its file does not build. Translator B
declared a local error type and built (`diff-httpsig D13`, native-right). The pilot
implementer of `app/httpsig.py` found the same cycle.

**Proposal.** A new leaf package, `internal/httperror`, holds `ServerError`. Both
`internal/app` and `internal/web` use it. This is the same solution as
`internal/httpclient` for `ClientError` (ADR 0028). The change affects the structure, so
an ADR records it.

**Your decision.** Approve the package, or give another name.

### T3. Middleware that gives a value, and where its code lives

**Status:** Decided. The logic stays in its file, and the middleware adapter is in the
same package, not in `internal/web/middleware`.

**The problem.** Two rules disagree:

- §2 "HTTP" says that `httpsig.enforce_httpsig` "only accepts or refuses" a request, and
  that middleware is in `internal/web/middleware`.
- §0 and §4 keep each Python function in the Go file of its Python file. `enforce_httpsig`
  is in `app/httpsig.py`, so its port is in `internal/app/httpsig.go`.

Also, `enforce_httpsig` gives a value. The inbox route passes its `HTTPSigInfo` to
`new_ap_incoming_activity` (`app/main.py:1163-1172`). FastAPI runs a dependency once per
request and caches its result. A port can make it middleware and also call the checker in
the handler. Then the check runs twice: two body reads, two database queries, two sets of
log lines (`diff-httpsig D22`, native-right, and `pilot httpsig R1-9+R2-8`). Translator A
found the same conflict for the middleware functions of `app/indieauth.py`
(`diff-indieauth D22`).

**Proposal (§2 "HTTP", Middleware).**

- The logic of a dependency stays in the port of its Python file. For example,
  `EnforceHTTPSig` is in `internal/app/httpsig.go`.
- The adapter that turns such a function into `func(http.Handler) http.Handler` is in the
  same package as the logic, not in `internal/web/middleware` (your decision). The adapter
  cannot import `internal/web`. So it takes the function that writes an error response as
  a parameter, for example `HTTPSigMiddleware(writeError)`.
- `enforce_httpsig` joins `verify_access_token` in the list of dependencies that refuse a
  request and also give a value. Its middleware puts the `HTTPSigInfo` in the request
  context. The handler reads it with a typed function and does not run the check again.

### T4. Ports of library behavior: where they live, and no inline closures

**Status:** Decided, with your limit: port a detail of a Python library only when an
external observer can see its effect.

**The problem.** S2 says that a translation adds no new functions. The only exceptions are
a helper that §2 names and the port of a library that §1 names. Two pilot files show the
effect:

- `activitypub.go` added five functions that port httpx's `Response.text` and
  `Response.json` (charset decoding). They are in the wrong file: §1 says that
  `internal/httpclient` ports httpx (`pilot activitypub` row 3).
- `indieauth.go` ported the error messages of Python's JSON decoder as about 120 lines of
  closures inside one handler. The fixer chose closures to avoid "a new function". The
  result is harder to read than a separate function.

**Proposal (§0, No new functions).** Add: "Port a behavior of a Python library only when
an external observer can see its effect: the wire, the stored data, or the HTTP responses.
Then the port goes in the package that §1 or §4 names for that library, never in the
translated file. In all other cases, use the behavior of the Go library. Never write a
closure to avoid a new function."

T5 decides whether the JSON decoder messages need a port at all.

### T5. Python's parsers of remote input

**Status:** Approved.

**The problem.** Remote servers and clients send these values, and the rulebook has no
rule for them. Go's standard library refuses some inputs that Python accepts. In each
case, translators A and B gave different results, and both were wrong for some inputs
(`diff-httpsig D05`, `D06`, `D17`, and `diff-indieauth D08`, `D19`, `D16`).

| Python                     | Where                                                                            | What Python accepts and Go refuses                                     |
| -------------------------- | -------------------------------------------------------------------------------- | ---------------------------------------------------------------------- |
| `int(s)`                   | `created` and `expires` of a signature header (`app/httpsig.py:48`)              | spaces at the ends, `+`, `_` between digits, non-ASCII digits          |
| `base64.b64decode(s)`      | the signature value (`app/httpsig.py:257`), HTTP basic auth (`app/indieauth.py`) | characters outside the alphabet, data after the padding                |
| `dateutil.parser.parse(s)` | the `Date` header of a signed request (`app/httpsig.py:52`)                      | many layouts, for example a one-digit day, `UTC` as the zone, ISO 8601 |
| `str.split()`              | `app/indieauth.py`                                                               | U+001C to U+001F are separators for Python, not for `strings.Fields`   |
| `json.loads` errors        | the 422 body of `/oauth/register` (`app/indieauth.py`)                           | Python's message text and position. Go has its own                     |

**Proposal.** Use the standard library, as ADR 0030 does, and tolerate the differences:

- `int(s)` → `strconv.Atoi(strings.TrimSpace(s))`
- `base64.b64decode(s)` → `base64.StdEncoding.DecodeString(s)`
- `dateutil.parser.parse(s)` → `http.ParseTime(s)`, which reads the three formats of
  HTTP/1.1, then `time.RFC1123Z`
- `str.split()` → `strings.Fields(s)`
- a JSON body that does not decode → one `FieldError` with `Loc` `["body", offset]` and
  Go's message, without Python's `ctx`.

A new ADR records the five differences.

**Effect.** A remote server that sends an unusual value gets an error where the original
accepts the value. Mastodon and the other common servers send values that both accept. A
client that sends malformed JSON to `/oauth/register` gets another error text in the 422
body.

**The other choice** is a Python-exact helper for each parser, in `internal/text`. That is
about 200 lines of new code, including a port of the JSON decoder's messages.

**Your decision.** Approve the standard library for all five, or name the ones that must
be exact.

### T6. `ctx` for a function that does I/O

**Status:** Decided, with your more general wording.

**The problem.** §2 "Async" says: "Each function that does I/O takes `ctx` as its first
parameter." `check_url` (`app/utils/url.py`) is not `async`, but it resolves the host
name, which is network I/O. Its inventory row gives `CheckURL(url) error` without `ctx`.
One reviewer read the rule as "only `async` functions get `ctx`" (`pilot activitypub` row
2).

**Proposal (§2 "Async"), in your wording.** "Each function that does blocking I/O takes
`ctx` as its first parameter, whether or not it is `async` in Python. An `async` function
is a strong sign of blocking I/O. For example, `check_url` resolves a host name, so it
takes `ctx`." Correct the inventory row of `check_url` to `CheckURL(ctx, url) error`.

### T7. Validation of a model that converts its input

**Status:** Approved.

**The problem.** §2 "Models" gives `Validate() error`. Pydantic also converts some input
values: for example, `OAuthRegisterClientRequest` turns the number `5` into the string
`"5"`. That conversion needs the raw JSON value, which the struct no longer has. The pilot
implementer wrote `Validate(body app.RawObject) error` without a marker
(`pilot indieauth R1-13+R2-17`).

**Proposal (§2 "Models").** Add: "A model that converts its input gets
`Parse<Model>(raw app.RawObject) (*<Model>, error)` in place of `Validate`. It decodes,
converts and validates the values as pydantic does."

### T8. The order of keys in JSON that federates

**Status:** Approved.

**The problem.** Python writes the keys of a `dict` in insertion order. `encoding/json`
writes the keys of a map in sorted order. So the actor document (`ME` in
`app/activitypub.py`) and every other JSON response have their keys in another order (A's
note). The rulebook says "JSON that federates keeps its exact shape", and does not say
whether order is part of the shape. The judge already compares JSON with sorted keys
(`internal/judge/wire.go:133`), so no scenario sees the difference.

**Proposal.** An ADR that tolerates another key order in JSON responses and requests. JSON
objects have no order (RFC 8259). The JSON values and the bytes that a signature or a
digest covers stay exact, because the port computes the digest over its own bytes. The
rulebook then says: "JSON keys can be in another order. All values are the same."

**The other choice** is an ordered map type for every JSON value that the port writes.

### T9. Small rules

**Status:** Approved.

1. **`mimetypes.guess_type(url)[0]`** → `mime.TypeByExtension(path.Ext(u.Path))`, or `nil`
   when the URL does not parse or the extension is unknown (`diff-activitypub D17`,
   native-right).
2. **`datetime.utcnow()`** → `time.Now().UTC()`. Only `now()` of `app/utils/datetime.py`
   becomes `datetime.Now()` (`pilot httpsig R1-8+R2-11`).
3. **`@staticmethod`** → a method of the type. For an enum, a method of the enum value.
4. **The name of an `Init` function.** In a package with more than one translated file,
   the function is `Init<File>`, for example `InitActivityPub`. `main` calls them in the
   import order of the original.
5. **A repeated query key** gives its last value, as Starlette's `query_params[key]` does.
   `getlist` gives all values.
6. **One database session per request.** FastAPI gives the same `get_db_session` session
   to every dependency and the handler of a request. The port opens one session per
   request in the first middleware that needs it, puts it in the request context, and
   closes it after the response.

### T10. Batches of the translation

**Status:** Decided in the review of this PR.

**The problem.** The rulebook defines a batch as one line of `migration/depmap/order.txt`.
That gives 41 batch gates, and most of them hold one file.

**The new rule (Terms, and §4 "Order of translation"),** from your proposal:

1. Packages are translated in import order. Inside a package, files are translated in
   import order, with the fixed order of the two cycles.
2. A batch holds the files of one package. A large package splits into batches of
   consecutive files, in that order.
3. Two batches that follow each other can join when their Go code together stays under 700
   lines. One Python file is one Go file, so a large file is a batch by itself.
4. Inside a batch, at most 3 subagents run at a time, and fewer when the imports allow
   fewer.
5. Each batch is one PR, and your review of it is the batch gate. The next batch starts
   after you merge the PR.
6. The test files are batches at the end, because they use `internal/apptest`.

This gives about 30 batches. The rule changes the "one file at a time" of ADR 0032, so a
new ADR supersedes it.

## Inventory

**Status:** Approved.

- **Conflicting rows:**
  - `app/activitypub.py` rows 3 and 8 give `Resp` as `*Response` and as `*http.Response`.
    The correct type is the `httpclient` response of T4.
  - `app/actor.py` rows 34 and 35 give the handle as `string` and as `*string`.
  - `app/indieauth.py` rows 362 and 384 disagree on where the 0-RTT check runs for
    `POST /revoke_token`.
- **A row that points to no row:** `app/httpsig.py` L69 refers to an EXCEPT row that does
  not exist.
- **Missing rows:**
  - `app/activitypub.py`: `ME`, `AS_EXTENDED_CTX`, `post`, `wrap_object`,
    `object_visibility` and `get_actor_id`
  - `app/httpsig.py` L52: the `Date` header (T5).
- **`check_url`:** the signature gets `ctx` (T6).

## Changes that cross files

A fixer edits only its own file. These findings of the judge need a change in another
file. In the translation, the agent of that file makes the change, after your approval at
the end of the batch.

- `internal/httpclient`: the port of httpx's `Response.text` and `Response.json` (T4).
- `internal/form`: `FieldError` gets a field `Ctx`, if T5 keeps Python's error text.
- `internal/urlcheck`: `HasBlockedServers() bool`, for the `is_hostname_blocked(None)`
  case of `app/httpsig.py`.
- `internal/web`: the 0-RTT middleware is registered for `POST /revoke_token`.
- `internal/web/middleware`: the wrapper of `EnforceHTTPSig` (T3).
