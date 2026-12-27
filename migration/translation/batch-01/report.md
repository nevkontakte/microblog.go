# Translation, batch 1

Date: 2026-11-29. Prompt: `migration-kit/prompts/04-translation-kickoff.md`. Rulebook:
after #46.

## What ran

- **Units:** the seven packages that import no other package of the port.

  | Unit                  | Source                  | Go lines | `TODO(port)` |
  | --------------------- | ----------------------- | -------: | -----------: |
  | `internal/datetime`   | `app/utils/datetime.py` |       79 |            0 |
  | `internal/version`    | `app/utils/version.py`  |       23 |            0 |
  | `internal/text`       | `app/utils/text.py`     |       87 |            0 |
  | `internal/emoji`      | `app/utils/emoji.py`    |       87 |            1 |
  | `internal/key`        | `app/key.py`            |      183 |            4 |
  | `internal/httperror`  | none (ADR 0033)         |       24 |            0 |
  | `internal/httpclient` | none (ADR 0028, httpx)  |      368 |            3 |

  The line counts are after the fixer, 851 lines in all. That is more than the limit of
  700 lines of §4, because the port of httpx is larger than the estimate.

- **Pipeline:** one implementer per unit, at most 3 at a time. Two reviewers read the
  whole batch, each in its own context. One judge and one fixer followed. All agents ran
  on Sonnet 5.5: no file of this batch is a protocol file of the model plan.
- **Checks:** `go vet ./internal/...` and `go build ./...` pass. I also compared
  `text.PyLower` with Python 3.11's `str.lower()` on every code point, and on 11 cases of
  the final sigma: no difference.

## Reviews

- 29 findings: 15 from reviewer 1 and 14 from reviewer 2 (`review1.tsv`, `review2.tsv`).
- The judge confirmed 22 of them, merged into 13 rows (`confirmed.tsv`): 8 behavior, 3
  adherence, 1 marker, 1 readability. No row needs a change in another file.
- The fixer applied all 13 rows, and reported each row ID.
- The judge did not confirm 7 findings:
  - 3 asked for doc comments, which no rule requires
  - 2 found sites without an inventory row (see below)
  - 1 asked for a cancellation test inside `IsHTTPError`, where §2 puts it at the call
    sites
  - 1 concerned an error text of `FromDict`, which has no caller.

## Questions for you

The `TODO(port)` markers that only you can decide:

1. **`internal/key`, the formats of RSA keys.** pycryptodome's `import_key` reads many
   formats. The port reads:

   - PKCS#1 for our own private key and its public key
   - PKIX and PKCS#1 for the public key of a remote actor. Mastodon sends PKIX.

   Must the port also read PKCS#8 for our own key, or certificates for a remote key? I
   recommend no: the original writes PKCS#1 for its own key (`app/key.py`), and the remote
   keys that the judge's replay set records are PKIX.

2. **`internal/key`, `FromDict`.** In the original, a value that is not a string passes
   until its first use. The port refuses it at once with "bad key data". The method has no
   caller yet, so the question waits for its first caller.
3. **`internal/emoji`, two files with one name.** `a.png` and `a.gif` give the same emoji
   name. Python's directory order is arbitrary, so the winner is too. Go sorts by name, so
   `a.gif` wins. I recommend that you accept this: the original has no defined result.
4. **`internal/httpclient`, three questions on httpx's input:**

   - httpx also reads `ALL_PROXY`. Go's `ProxyFromEnvironment` does not. Does any
     deployment set it?
   - `cgi.parse_header` reads some malformed `Content-Type` values that Go refuses. The
     port then uses no charset.
   - Python and Go know other charset names. For example, Python's "ascii" is a strict
     codec, and the WHATWG "ascii" is windows-1252.

   I recommend that you accept the three differences: they apply only to unusual input.

## Defects outside this batch

- **Inventory:** the row of `app/utils/version.py` L11 still ran `git rev-parse`, against
  your decision in #40 (the row of `app/config.py` L32). This PR corrects the row.
- **Inventory:** `app/utils/emoji.py` has no row, and `app/key.py` has no row for
  `to_magic_key`. The implementers applied the UNKNOWN rule. The questions above cover the
  open points.
- **Rulebook:** §1 names `golang.org/x/text` only for `unicode/norm`. The port of httpx
  also uses `golang.org/x/net/html/charset` and `x/text/encoding` for the charsets of
  httpx's `Response.text`. Both modules are already in `go.mod`.

## Burndown and next

- **Done:** 7 of 57 units (12%).
- **Next batch:** `internal/config` (`app/config.py`, about 550 lines), and the packages
  that need only `internal/config`: `internal/database`, `internal/media`,
  `internal/highlight` and `internal/privacyreplace`, until the 700-line limit.
- **Time:** this batch took about 50 minutes of wall clock for 851 Go lines. The remaining
  50 units have about 13,900 Python lines, so about 26,000 Go lines. At this pace, the
  translation needs about 25 hours of agent work, plus your reviews and each wait for a
  limit reset. That is about three times the estimate of the stress test (7 to 8 hours).
  The reason is the fixed cost of a batch: each agent reads the whole rulebook, and the
  files of this batch are small. The next batches have larger files, so I expect a faster
  pace. Each batch report gives the new estimate.
