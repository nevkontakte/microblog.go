# 38. Tolerate the differences of the batch-1 ports

Date: 2026-12-03

## Status

Accepted

## Context

Rulebook §0 lets the port differ from the original only when the owner approves the
difference and an ADR records it. In the review of
[#47](https://github.com/nevkontakte/microblog.go/pull/47), the first batch of the
translation, the owner approved these differences. Each one applies only to input that the
original's callers do not normally receive.

## Decision

The port keeps these differences from the original:

1. **RSA key formats (`internal/key`).** pycryptodome's `import_key` reads many formats.
   The port reads PKCS#1 for the instance's own key, which the original writes, and PKIX
   or PKCS#1 for the key of a remote actor. Mastodon and the other common servers publish
   PKIX.
2. **Two emoji files with one name (`internal/emoji`).** For `a.png` and `a.gif`, the
   original takes the file that its directory listing gives last, in an arbitrary order.
   The port takes them in sorted order.
3. **The port of httpx (`internal/httpclient`):**
   - It does not read `ALL_PROXY`. No deployment or test of the port sets it.
   - A `Content-Type` that `mime.ParseMediaType` refuses, and `cgi.parse_header` reads,
     gives no charset.
   - Charset labels have their WHATWG meaning, not Python's. Go does not know `latin-1`,
     so such a body decodes as UTF-8, and it reads `iso-8859-1` as windows-1252.
   - A JSON body in UTF-16 or UTF-32 without a charset and with a malformed code unit
     decodes with U+FFFD. Python refuses it.
4. **`datetime.ParseIsoformat`.** It reads the forms of the inventory row of
   `parse_isoformat` with `time.Parse`. So it also accepts an hour of one digit, which
   `isoparse` refuses. It refuses some forms that `isoparse` reads and that the callers do
   not receive: the hour `24:00`, a comma before the fraction, a lowercase `z`, an hour
   without minutes, and the basic format (`20240102T030405Z`).

The tests of these packages (ADR 0037) assert the port's result for these inputs. They
cite this ADR.

## Consequences

- The ports use the standard library and `golang.org/x/text`, with no copy of the Python
  parsers.
- A remote server, a client or a file that uses one of these unusual forms gets another
  result from the port than from the original.
