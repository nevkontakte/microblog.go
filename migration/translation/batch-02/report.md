# Translation, batch 2

Date: 2026-12-03. Prompt: `migration-kit/prompts/04-translation-kickoff.md`. Rulebook:
after #47.

## What ran

- **Units:**

  | Unit                      | Source                         | Go lines | Test lines | `TODO(port)` |
  | ------------------------- | ------------------------------ | -------: | ---------: | -----------: |
  | `internal/config`         | `app/config.py`                |      879 |        366 |            2 |
  | `internal/privacyreplace` | `app/utils/privacy_replace.py` |      165 |          0 |            0 |
  | `internal/markdown`       | none (ADR 0021, mistletoe)     |      391 |        222 |            0 |

  The line counts are after the fixer, 1,435 lines of code in all. That is twice the limit
  of 700 lines of §4. `app/config.py` is one file, and a file never splits. It holds three
  library ports: pydantic for the configuration file, itsdangerous for the signed tokens,
  and bcrypt's 72-byte limit. `internal/markdown` is in this batch because the custom
  footer of `app/config.py` calls it.

- **Pipeline:** one implementer per unit, two reviewers over the whole batch, one judge
  and one fixer. All agents ran on Sonnet 5.5: no file of this batch is a protocol file of
  the model plan.
- **Checks:** `go vet ./internal/...` and `go build ./...` pass. CI runs the tests.

## Reviews

- 36 findings: 17 from reviewer 1 and 19 from reviewer 2.
- The judge confirmed 31 of them, merged into 24 rows (`confirmed.tsv`): 10 behavior, 6
  adherence, 5 readability, 3 marker.
- The fixer applied 21 rows and reported each row ID. It left three rows for you: 16,
  R2-17 and R2-08 (see below).
- The judge did not confirm 5 findings, which asked for changes that no rule requires.
- **Deviation:** the judge ran `git log` once. Its prompt does not allow git commands. The
  command only reads, and it changed nothing.

The most important fixes:

- **Signed tokens (row 1).** The port escaped each non-ASCII character in the payload.
  itsdangerous writes UTF-8. A session token with a non-ASCII name was not the same as the
  original's token. Now it is, and a test with probes checks it.
- **HTML of `privacy_replace` (R2-18).** `html.Render` escapes quotes in text and always
  writes `"` around an attribute value. BeautifulSoup does neither. The fixer wrote a
  small writer, `writeNode`, that writes the tree as BeautifulSoup does.
- **The URL after the replacement (rows 12 and 15).** `url.URL.String()` escapes the path
  again. urlparse writes it as it is. The port now replaces only the host in the original
  text.
- **`VerifyPassword` (R2-13).** A bad hash in the configuration is now an error, not a
  wrong password.

## Questions for you

1. **The size of the pydantic port (R2-08).** pydantic converts the values of
   `profile.toml`: for example, it reads `"No"` as `false` and `1.0` as `true` for a
   boolean field. `ParseConfig` and its helpers (`pyStr`, `pyInt`, `pyBool` and a small
   `parser` type, about 300 lines) copy these conversions. A reviewer says that §2
   "Models" allows only one `Parse<Model>` function, and that its parameter is
   `RawObject`. `internal/config` cannot import `internal/app`, so the parameter is
   `map[string]any`.

   The options:
   - **A. Keep the conversions.** Add one line to §2 "Models" that names the helpers and
     the `map[string]any` parameter. Each existing `profile.toml` that the original reads,
     the port also reads. I recommend A, because of the on-disk compatibility requirement.
   - **B. Decode `profile.toml` into a typed struct.** The port is shorter. A file with a
     value of another type, for example `https = "no"`, then stops the start of the port.

2. **Inventory row L32 of `privacy_replace.py` (row 16).** Rows L31 and L32 contradicted
   each other: L31 said `url.Parse`, as ADR 0030 decides, and L32 said "do not use
   `url.Parse`". This PR removes the contradiction from L32 in a separate commit. The
   reviewers say that the inventory is read-only inside the loop. The orchestrator made
   the edit, not an implementer, as in batch 1. Do you approve the edit?
3. **The differences of ADR 0039 (rows R2-17, R2-01, R2-02).** The ADR lists them:
   - the Markdown inputs where goldmark and mistletoe give other HTML
   - three more classes of malformed links that `url.Parse` refuses: a port that is not a
     number, a leading space, a tab or a newline. You tolerated malformed URLs in #43, but
     ADR 0030 names only two classes.
   - compressed signed tokens, which have other bytes and stay valid both ways.

   The merge of this PR accepts the ADR. If you refuse a difference, the port needs a copy
   of the Python code for it: mistletoe's parser for Markdown, or urlparse's split for
   links.

4. **The `TODO(port)` markers of `internal/config`:**
   - `CSS_HASH` and `JS_HASH`: the original reads the static files from the disk. The port
     will read them from the embedded files (ADR 0011). The code waits for `web/static`.
   - an integer field with a value that does not fit in 64 bits. Python has no limit. The
     port gives an error. I recommend that you accept this.

## Changes outside this batch

- **Rulebook §4:** the home of `AP_CONTENT_TYPE` moves from `internal/app/activitypub.go`
  to `internal/config`. `app/config.py` defines it, and `app/activitypub.py` only imports
  it again.
- **Name:** the fixer named the variable that holds the class attributes of `NavBarItems`
  `NavBar`. Python has no instance of the class, so no name exists to copy.

## Burndown and next

- **Done:** 10 of 58 units (17%). The manifest gained the `internal/markdown` unit.
- **Next batch:** the packages that need only `internal/config` and batch 1:
  `internal/database`, `internal/media` and `internal/highlight`, until the 700-line
  limit. After them, the declarations of the first cycle for your review, then
  `internal/app`.
- **Cost:** this batch cost about $66 (line `3-batch02` of `migration/cost-log.tsv`): $57
  Opus and $9 Sonnet. The Opus part is the orchestration and the review of #47, and it is
  large because this session is long. At this rate, the translation costs more than the
  estimate of the stress test. I propose to start the next batch in a new session, which
  starts with a small context.
