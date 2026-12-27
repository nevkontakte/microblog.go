# Stress test, round 1: queued changes

This file lists the changes that round 1 found necessary. Nobody edited the rulebook or
the inventory during the round. You decide each change. Then a separate PR applies the
approved changes, as #42 did for amendments 1 to 21.

## How to read this file

- **The pilot** is the trial run of the translation process on three files:
  `app/boxes.py`, `app/admin.py` and `app/main.py`. One agent translated each file. Two
  agents reviewed the translation, a third agent judged their findings, and a fourth agent
  applied the findings that the judge accepted.
- **Translator A** translated the same three files with the rulebook. **Translator B**
  translated them without the rulebook. An inspector agent compared the two translations
  and wrote one row for each difference.
- **Evidence** is a row ID. `diff-main D08` is row `D08` of `diff-main.tsv`.
  `pilot main 16` is row 16 of `pilot/main.confirmed.tsv`. "A's note" is a place where
  translator A wrote that the rulebook gives no rule.
- **RawObject** is the original's name for a decoded JSON object (`app/activitypub.py`).
  The rulebook maps it to the Go type `ap.RawObject`, a `map[string]any`.
- Each item has a **Status** line:
  - **Approved:** you approved it in the review of this PR.
  - **Decided:** you gave a different answer. The item now states your answer.
  - **Decision needed:** the item asks you a question. A recommendation comes first.

## Rulebook

### S1. The order of translation, and the APIs that other files use

**Status:** Decided. Your counter-proposal replaces my proposal. The 7 declarations go in
the files that own them, as you asked in the second review.

**The problem.** In the pilot, each agent had to guess the Go API of files that did not
exist yet. The guesses did not agree:

- `main.go` uses the field `WMReply`. `boxes.go` declares it as `WmReply` (pilot `main`
  16). So the two files do not compile together.
- `admin.go` calls `LocalActor.APID()` as a method. `boxes.go` declares `APID` as a field
  (pilot `admin` r3+3).

My proposal was a table of all the shared APIs, written before the translation starts. You
rejected it. Your rules:

1. We translate a package that is not in an import cycle after all the packages that it
   imports. So the agent that translates it reads the real Go code of its imports.
2. For the files that are in an import cycle, we declare only the minimum set of APIs that
   breaks the cycle. We do not declare all the public APIs in advance.
3. Quality and accuracy are the goal. Parallel work is not a goal.

**The facts.** The Go packages have no import cycles
(`migration/depmap/package_cycles.txt`). The cycles are between Python files that go into
one Go package, `internal/app`. Two cycles remain after the dropped edges of
`migration/depmap/dropped.tsv`:

| Cycle | Python files                                                       |
| ----- | ------------------------------------------------------------------ |
| 1     | `activitypub`, `actor`, `ap_object`, `httpsig`, `models`, `source` |
| 2     | `boxes`, `outgoing_activities`                                     |

The original also breaks these cycles. It imports some names inside a function or under
`TYPE_CHECKING`, not at the top of the file.

I calculated the order that needs the fewest declarations in advance. I tried all 720
orders of cycle 1 and both orders of cycle 2. The result:

| Cycle | Order of translation                                               | Names declared before their file exists                                                                           |
| ----- | ------------------------------------------------------------------ | ----------------------------------------------------------------------------------------------------------------- |
| 1     | `activitypub`, `ap_object`, `models`, `actor`, `httpsig`, `source` | `actor.Actor`, `actor.LOCAL_ACTOR`, `actor.RemoteActor`, `httpsig.auth`, `source.dedup_tags`, `source.hashtagify` |
| 2     | `boxes`, `outgoing_activities`                                     | `outgoing_activities.new_outgoing_activity`                                                                       |

So the whole translation needs 7 names in advance. The rulebook already defines
`actor.Actor` as the interface `BaseActor`.

**The 7 declarations.** Before the translation of a cycle starts, I write each declaration
in the Go file that owns it. For example, `internal/app/actor.go` starts with only
`LOCAL_ACTOR` and `RemoteActor`. Each declaration has:

- the signature that a one-to-one translation of the Python gives
- the members that the earlier files of the cycle use (for `RemoteActor`, its constructor
  and the `BaseActor` methods)
- a body that panics with `TODO(port)`.

I show you the declarations at the gate before the cycle. Later, the agent that translates
the owner file finds the declarations already in that file. It keeps their signatures and
writes their bodies. So it edits only its own file. A separate stub file would cause two
problems, which your question found:

- The agent would declare the same name a second time in its own file. Go refuses two
  declarations of one name in a package.
- To correct that, the agent would have to edit the stub file, which is not its file.

No panic body runs. The agents translate the files of a cycle one after the other, and
nothing runs the package before all of them exist.

**Your question: what happens if a declared API must change during the translation?**

- Only 7 names are declared in advance. All other APIs come from real, translated code.
- An agent can find that a declared signature is wrong. For example, the Python returns a
  value that the declaration does not return. Then the agent does not change the
  signature. It keeps the declaration, writes a `TODO(port)` that states the necessary
  change, and reports it.
- At the end of the batch, I show you the change. You approve or reject it. Then the agent
  that owns the file makes the change. The compiler finds every caller that breaks. One
  agent corrects each such caller, in the file of that caller.
- The rule "an agent edits only its own file" stays true. A change that crosses files
  always goes through you.

**Time and parallel work.** You said that time is not a concern, and that parallel work
uses the token quota before it gives useful results. So the translation does one batch of
`migration/depmap/order.txt` at a time. A batch can contain more than one file. Then the
files of the batch also go one at a time.

### S2. A translation adds no new functions

**Status:** Approved.

**The problem.** The pilot agent of `boxes.py` added four functions that the original does
not have. The pilot agent of `main.py` renamed a function and changed the order of its
parameters (pilot `boxes` A4 to A6, pilot `main` 18). The rulebook says "one to one", but
the agents read that rule as advice.

**The new rule (§0).** "A translation adds no function that the source does not have. The
only exception is a helper that §2 lists for a Python behavior. When the source repeats a
block of code, the translation repeats it too."

### S3. Values in log messages

**Status:** Decided. You accepted Go's `%v` format. The log must show the same
information. You agreed to the ADR.

**The problem.** An f-string in the original writes Python's text form of a value, its
`repr`. For example, a list is `['https://a', 'https://b']`. Go's `%v` writes
`[https://a https://b]` (pilot `boxes` A1 to A3, `admin` r2+5, `main` 19).

**My proposal was** a helper `text.PyRepr` that copies Python's text form. You rejected
it, because no program reads these logs.

**The new rule (§2 Logging).** "A log message can format a value with `%v` in place of
Python's `repr`. The message must show the same information as the original:

- every item of a list, a set or a map, and every field of a struct
- the difference between Python's `None` and an empty string
- the content of a pointer, not its address.

Use `%q` for a string or a list of strings when a value can contain a space."

**The ADR.** The rule changes the text of the logs. That is a difference from the
original, and the project rules require an ADR for each tolerated difference. The rulebook
PR adds the ADR.

### S4. Python behaviors in the standard library

**Status:** Approved, with the changes below. You asked why each proposed helper is
necessary when Go's standard library has a similar function. I tested each case. Only one
case needs a new function, and that function is now a method. The rest use the standard
library. The rulebook PR adds one ADR for the four tolerated differences of this section.

I ran each test with the original's Python 3.11 and with Go 1.26.

#### `urlparse(u).hostname`

The original reads `.hostname` 22 times in 8 files. Examples: the `server` column of the
inbox (`boxes.py:1936`), the HTTP signatures (`httpsig.py:186`) and the link previews
(`opengraph.py`).

`net/url` is correct for almost all URLs. Two differences:

1. Python changes the host name to lower case. `url.URL.Hostname` does not.
2. `url.Parse` refuses some URLs that `urlparse` reads:

| Input                          | Python `hostname` | Go `url.Parse`                        |
| ------------------------------ | ----------------- | ------------------------------------- |
| `https://Ex.COM:8080/a`        | `ex.com`          | `Ex.COM`                              |
| `https://a b/`                 | `a b`             | error: invalid character in host name |
| `https://ex.com/%zz`           | `ex.com`          | error: invalid URL escape             |
| `http://ex.com` + U+007F + `/` | `ex.com` + U+007F | error: invalid control character      |

**Proposal.** Use `url.Parse`, then `text.PyLower(u.Hostname())`. Add no helper. When
`url.Parse` gives an error, the translation takes the path that the source takes for a URL
without a host.

**Effect.** A remote server can send an ID with a space or a bad `%` escape. The original
accepts that ID. The port refuses it. Mastodon and other common servers do not send such
IDs.

**Status:** Approved. The difference for malformed URLs is tolerated.

#### `str.format`

The original calls it at 6 places. Two kinds of template exist:

| Place                   | Template                                                          | Can `fmt.Sprintf` do it? |
| ----------------------- | ----------------------------------------------------------------- | ------------------------ |
| `activitypub.py:273`    | a constant in the code                                            | Yes                      |
| `source.py:78`          | a constant in the code                                            | Yes                      |
| `templates.py:396`      | `config.EMOJI_TPL`, a constant in the code                        | Yes                      |
| `main.py:150`           | `custom_content_security_policy` from the owner's config file     | No                       |
| `main.py:1208`, `:1252` | the remote-follow template from another server's WebFinger answer | No                       |

`fmt.Sprintf` takes its template from the Go code. It cannot read a template that uses
Python's `{name}` syntax and that comes from a file or from the network.

**Proposal.**

- A constant template becomes `fmt.Sprintf`, with one `%s` for each field.
- A template from the config or from the network becomes
  `strings.ReplaceAll(template, "{uri}", value)`. The CSP template uses
  `"{HIGHLIGHT_CSS_HASH}"`.

**Effect of `strings.ReplaceAll`.** The result is the same for every template that uses
only the documented field. It is different for a template that contains `{{`, `}}`, or
another field name:

- Python changes `{{` to `{` and `}}` to `}`. `strings.ReplaceAll` keeps them.
- Python stops with an error, and the visitor gets a 500 page. The port sends the visitor
  to the URL with the unknown field in it.

Mastodon's template is `https://host/authorize_interaction?uri={uri}`, so this does not
affect Mastodon users.

**Status:** Approved.

#### `urllib.parse.quote`

The original calls it at 1 place: `admin.py:64`. It encodes the return URL in the redirect
to the login page.

`url.QueryEscape` is almost correct. I compared the two on a URL with all the special
characters. Only two characters are different:

| Character | Python `quote` | Go `url.QueryEscape` |
| --------- | -------------- | -------------------- |
| `/`       | `/`            | `%2F`                |
| space     | `%20`          | `+`                  |

`url.PathEscape` is worse: it leaves 7 characters as they are, where Python encodes them.

**Decision.** Plain `url.QueryEscape`, with no replacements. You asked if the Go form is
valid and if the redirect still works. Both are true:

- RFC 3986 allows `%2F` in a query.
- The login page reads `redirect` as a query parameter. Starlette and Go's `url.Values`
  both decode `+` as a space and `%2F` as `/` in a query. So the login page gets the same
  URL from both forms.

Only the text of the `Location` header is different. The ADR of this section records that
difference.

**Status:** Decided.

#### `base64.urlsafe_b64decode`

You are correct: Go has `base64.URLEncoding`. The original calls the function at 3 places:
the two media proxy routes (`main.py:1386`, `:1447`) and the page cursor
(`utils/pagination.py:12`). One difference:

| Input                         | Python           | Go `base64.URLEncoding` |
| ----------------------------- | ---------------- | ----------------------- |
| `aHR0cHM6Ly9leC5jb20=`        | `https://ex.com` | `https://ex.com`        |
| with a `\n` inside            | `https://ex.com` | `https://ex.com`        |
| with a `!` inside             | `https://ex.com` | error                   |
| with `junk` after the padding | `https://ex.com` | error                   |
| without the padding           | error            | error                   |

Python ignores the characters that are not in the base64 alphabet. Go refuses them.

**Decision.** Use `base64.URLEncoding.DecodeString`. Where the source calls `.decode()` on
the result, also check `utf8.Valid`, because `.decode()` refuses bytes that are not UTF-8.
Add no helper.

**Effect.** These values come only from URLs that our server makes, and those URLs contain
only base64 characters. A person can change the URL by hand and add a character. Then the
original shows the page, and the port answers with an error.

**Status:** Approved. The difference is tolerated.

#### `sorted` and `list.sort`

**Status:** Approved. Python's sort is stable, so the translation uses
`slices.SortStableFunc`. Go's `slices.SortFunc` is not stable (`diff-admin` d11).

#### The truth value of a RawObject value

**Status:** Decided. A method of `RawObject`, as you asked.

The original often tests a value of a decoded JSON object: `if ro.get("summary"):`. In
Python, `None`, `""`, `0`, `[]` and `{}` are false. In Go, the value has the type `any`,
so the code must test each possible type. The rulebook has a rule for typed values, but
not for `any`.

**The new rule.** `func (o RawObject) Truthy(key string) bool` gives Python's truth value
of `o[key]`. A missing key is false.

### S5. Comparison with a value of a different type

**Status:** Approved.

**The problem.** JSON from a remote server can contain a value of an unexpected type. For
example, a poll answer can have the number `5` as its `name`, where the original expects a
string. The original handles the answer at `boxes.py:2049`:

```python
answer_name = answer.ap_object["name"]
if answer_name not in {pi["name"] for pi in question.poll_items}:
    logger.warning(f"Invalid answer {answer_name=}")
    return
```

In Python, `5 not in {"yes", "no"}` is `True`. It is not an error. So the original logs
"Invalid answer" and continues with the next activity.

Translator A used a Go type check: `name, ok := answer["name"].(string)`. When the check
failed, A returned an error. So the port marks the activity as failed and tries it again
later. The original does not do that. Translator B ignored the failed check, so B was
correct (`diff-boxes` D19).

The rulebook already says: "take the path that the source takes when the value has another
type." But it does not say which Python operations are errors and which are not. So
translator A guessed wrong.

**Proposal (§3).** Add: "In Python, `==`, `!=` and `in` with a value of a different type
give `False`. They are not errors. For example, `5 in {"a"}` is `False`, and a query
`ap_id == 5` finds no row. The translation takes the not-equal or not-found path. Only the
operations that raise an exception take an error path. Examples: an index on a number,
`.get` on a list, and a string method on a number."

### S6. The Go types inside a RawObject

**Status:** Approved.

**The problem.** The port builds new activities in Go, for example a `Create` for a new
note. The activity is a `RawObject`, a `map[string]any`. Go lets the code put any type in
the map: `[]string`, `*string`, a struct.

Other code reads the same map. That code expects a map from `encoding/json`. Such a map
holds only `string`, `float64`, `bool`, `nil`, `[]any` and `map[string]any`. So the reader
checks for these types. Example: the translation of `as_list` (`activitypub.py:278`)
checks if a value is a `[]any`. It does not recognize a `[]string` as a list. So it puts
the whole value in a new one-item list.

Translator B put a `[]string` in `to` and a `*string` in `inReplyTo` (`diff-boxes` D25).
The JSON output is the same. But the code that reads the map in the same process can get
the wrong result. Example: `boxes.py:98` sets `is_hidden_from_homepage` from
`in_reply_to`. With a `*string` in the map, that code can see a value where Python sees
`None`.

The JSON output is correct in both cases, so a test that only checks the JSON does not
find this problem.

**Proposal (§2, the RawObject row).** Add: "A RawObject built in Go holds only the types
that `encoding/json` makes for `any`: `string`, `float64`, `bool`, `nil`, `[]any` and
`RawObject`. An integer constant from the source can stay an `int`. Never put a
`[]string`, a `[]RawObject`, a pointer or a struct in a RawObject."

### S7. HTTP behaviors of Starlette and uvicorn

**Status:** Approved, for all 12 rows, because each rule copies the original's behavior.
Row 12 has the design that you asked for.

The original runs on FastAPI. FastAPI uses Starlette for routing and for responses.
uvicorn is the HTTP server. The port uses Go's `net/http`. These libraries do some things
that `net/http` does differently. The rulebook does not mention them. So each translator
chose its own behavior, and at least one translator was wrong in each case.

I tested each behavior on the original's versions: FastAPI 0.78.0, Starlette 0.19.1 and
uvicorn 0.18.3. The table gives the visible effect. Each row is a new rule in §2 HTTP.

| #   | Request                                                                     | The original                                                                        | A plain `net/http` port                                                         | Who sees it                                                    | Evidence                           |
| --- | --------------------------------------------------------------------------- | ----------------------------------------------------------------------------------- | ------------------------------------------------------------------------------- | -------------------------------------------------------------- | ---------------------------------- |
| 1   | A method that the route does not have, for example `HEAD /` or `POST /`     | 405, with an `Allow: GET` header                                                    | 200 for `HEAD`. 404 for `POST`                                                  | crawlers, link checkers                                        | `diff-main` D02, D03               |
| 2   | A path with an extra or a missing `/` at the end, for example `/followers/` | 307 redirect to `/followers`                                                        | 404                                                                             | visitors with an old link                                      | `diff-main` D03                    |
| 3   | A directory under `/static/` or `/custom_emoji/`                            | 404                                                                                 | 200 with a list of all the file names                                           | everyone. This is a small information leak                     | `diff-main` D11                    |
| 4   | An error, from a browser (`Accept: text/html`)                              | the HTML page `error.html`                                                          | JSON `{"detail": ...}`                                                          | visitors                                                       | `diff-admin` d20                   |
| 5   | `request.url_for(...)` builds a URL                                         | scheme and host from the request                                                    | scheme and host from `BASE_URL`                                                 | the owner, behind a proxy with another host name               | `diff-admin` d24                   |
| 6   | `?ap_id=` (a query parameter with an empty value)                           | an empty string, then 404                                                           | "missing", then 422                                                             | the owner, in the admin pages                                  | `diff-admin` d13                   |
| 7   | A file field without a file in a form                                       | one empty file                                                                      | no file                                                                         | the owner, when a note has a content warning and no attachment | `diff-admin` d15                   |
| 8   | A form field is missing or has a bad value                                  | 422, with the FastAPI JSON body                                                     | each translator wrote a different body                                          | API clients                                                    | `diff-admin` d12                   |
| 9   | `X-Forwarded-For` and `X-Forwarded-Proto` from a proxy                      | uvicorn's rules                                                                     | each translator wrote different rules                                           | the owner, in the access log only                              | `diff-main` D15                    |
| 10  | The browser's `Accept-Encoding` header on the media proxy                   | sent on to the remote server                                                        | the rulebook says "Don't set `Accept-Encoding`", which contradicts the original | nobody. The decoded image is the same                          | `diff-main` D23                    |
| 11  | A large file upload                                                         | Starlette keeps up to 1 MB of each part in memory, and the rest in a temporary file | the translators chose different limits                                          | nobody, unless memory is low                                   | A's notes in `admin.go`, `main.go` |
| 12  | The request ID on each log line                                             | loguru adds it to every line of the request                                         | each translator chose a different package for it                                | the owner, in the logs                                         | A's note in `main.go`              |

**Proposal.** One rule for each row. Each rule copies the original's behavior. The exact
text of each rule is in the `proposed_rule` column of the evidence row. For row 10, the
rule changes to: "Don't set `Accept-Encoding` on the port's own requests. The media proxy
sends on the browser's header unchanged."

**Row 12: the request ID.** You asked to send the request ID in the context, not as a
parameter of each function. The design:

- The request middleware (`main.py:124`) makes the ID. It puts the ID in the request's
  `context.Context`.
- One `slog.Handler` in `internal/web` reads the ID from the context and adds it to each
  log line. Without an ID in the context, it writes `no_req_id`, as `main.py:215` does.
- The translation logs with `slog.InfoContext(ctx, ...)` and the other `...Context`
  functions. The function signatures do not change, because the rulebook already passes a
  `ctx` to each function that does I/O.
- A background task that the request starts gets `context.WithoutCancel(ctx)`. So it keeps
  the ID, as loguru's `contextualize` does, but the end of the request does not stop it.

### S8. Images and feeds

**Status:** Approved, for all 3 parts. The rulebook PR adds the ADR of part 3.

1. **Thumbnail size.** Pillow's `Image.thumbnail((740, 740))` rounds the short side to the
   nearer integer. Integer division in Go truncates it. Example: an image of 1000 × 667
   pixels becomes 740 × 494 in Pillow and 740 × 493 with truncation (`diff-main` D26). The
   size is visible in the page layout. **Proposal:** copy Pillow's rounding.
2. **Feed content.** The library `feedgen` writes the HTML of a note in the RSS feed as
   escaped text (`&lt;p&gt;`). Translator A wrote it as CDATA (`<![CDATA[<p>]]>`). A feed
   reader gets the same content from both. But the feed bytes are different (`diff-main`
   D35). **Proposal:** escaped text, as `feedgen` writes it.
3. **Resized images from the media proxy.** Pillow saves a resized image as lossy WebP at
   quality 80. No Go library gives the same bytes. ADR 0022 accepts small pixel
   differences, but only for uploads (`app/uploads.py`). The proxy resizes remote images
   too (`main.py`, `serve_proxy_media_resized`), and ADR 0022 does not cover those images
   (`diff-main` D28). **Proposal:** a new ADR that applies ADR 0022's pixel threshold to
   the resized images of the proxy too. The image size stays exact (part 1).

### S9. Helper functions that two files use

**Status:** Decided. The helpers go in their own package, `internal/form`.

**The problem.** `admin.go` and `main.go` both declared the same helpers: `parseForm`,
`quote` and `formMemory` (A's note in `main.go`). Two declarations with one name do not
compile in one package.

`quote` is not necessary now: S4 replaces it with `url.QueryEscape` at its one call site.
The other two helpers read an HTML form as FastAPI reads it. Rows 6, 7, 8 and 11 of S7
describe that behavior.

**The new rule (§4).** "A helper that more than one file uses goes in its own package. The
package must not import the package of its callers." For the form helpers, I propose
`internal/form`.

You approved the name `internal/form`.

## Inventory

**Status:** Approved. These rows are wrong. The rulebook PR corrects them, and round 2
starts from the corrected rows.

- **`app/main.py` rows 434 and 438** (`/remote_follow`, `/remote_interaction`) still state
  that a missing CSRF token gives the combined 422 answer. ADR 0025 removed that behavior.
- **`app/main.py` row 446** (the media proxy) still states that the proxy sets
  `Accept-Encoding`. ADR 0027 removed that behavior.
- **`app/admin.py` L906** says that bad input causes a panic. The rulebook says that bad
  input takes the source's error path (pilot `admin` judge, finding r5).
- **Names:** some rows write names of the same package in lower case
  (`fetchConversationRoot`), against the export rule of §4. Rows L103 to L109 write the
  constants of `FetchErrorTypeEnum` in four different ways.
- **Two missing rows:** `slugify` in `app/utils/text.py` (amendment 17), and the boundary
  test of `_URL_REGEX` (amendment 16).

## Process changes

These changes are mine. They do not change the rulebook.

- **The status line at the end of a file.** My prompt for the translators asked for a
  `// Status:` line. Rulebook §6 asks for a `// PORT STATUS:` line. All three agents wrote
  both. I corrected the prompt. It now refers to §6.
- **A finding that needs a change in another file.** An agent that applies findings edits
  only its own file. So it cannot apply a finding that needs a change in another file. In
  the pilot, it wrote a `TODO(port)` in its own file (pilot `admin`: the session cookie in
  `templates`). During the translation, I collect such findings in a list. At the end of
  each batch, I show you the list, and the agent of the other file applies the approved
  findings. S1 uses the same procedure.
- **Long `TODO(port)` lists.** Two agents wrote one comment with dozens of guesses about
  other files (pilot `admin` r4, `main` 21). Rulebook §6 asks for short, plain sentences.
  S1 removes the cause, because the agents read the real code of the other files.
