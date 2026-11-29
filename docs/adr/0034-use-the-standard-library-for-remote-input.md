# 34. Use the standard library for remote input

Date: 2026-11-29

## Status

Accepted

## Context

[0030](0030-use-the-standard-library-for-urls-base64-and-templates.md) uses Go's standard
library where Python's URL, base64 and template functions read values that our own server
makes. Round 2 of the stress test found five more Python parsers that read values from
other servers and clients (`migration/stress-test/amendments-round2.md`, T5):

| Python                     | Where                                         | What Python accepts and Go refuses                       |
| -------------------------- | --------------------------------------------- | -------------------------------------------------------- |
| `int(s)`                   | `created` and `expires` of a signature header | spaces at the ends, `_` between digits, non-ASCII digits |
| `base64.b64decode(s)`      | the signature value, HTTP basic auth          | characters outside the alphabet, data after the padding  |
| `dateutil.parser.parse(s)` | the `Date` header of a signed request         | many layouts, for example a one-digit day or ISO 8601    |
| `str.split()`              | `app/indieauth.py`                            | U+001C to U+001F are separators for Python               |
| `json.loads` errors        | the 422 body of `/oauth/register`             | Python's message text and position                       |

Exact ports would need about 200 lines of new code, including a port of the messages of
Python's JSON decoder. The owner approved the standard library in the review of
[#45](https://github.com/nevkontakte/microblog.go/pull/45).

## Decision

- `int(s)` becomes `strconv.Atoi(strings.TrimSpace(s))`.
- `base64.b64decode(s)` becomes `base64.StdEncoding.DecodeString(s)`.
- `dateutil.parser.parse(s)` on a `Date` header becomes `http.ParseTime(s)`, then
  `time.Parse(time.RFC1123Z, s)`.
- `str.split()` becomes `strings.Fields(s)`.
- A JSON body that does not decode gives one `FieldError` with `Loc` `["body", offset]`
  and Go's message, without Python's `ctx`.

## Consequences

- A remote server or client that sends an unusual value gets an error where the original
  accepts the value. Mastodon and the other common servers send values that both accept.
- `http.ParseTime` accepts the ANSI C layout, where the original gives a 500.
- A client that sends malformed JSON to `/oauth/register` gets another error text in the
  422 body.
- The port needs no parser of its own for these values.
