# Translation, batch 2

Date: 2026-12-03. Prompt: `migration-kit/prompts/04-translation-kickoff.md`. Rulebook:
after #47.

## What ran

- **Units:**

  | Unit                      | Source                         | Go lines | Test lines | `TODO(port)` |
  | ------------------------- | ------------------------------ | -------: | ---------: | -----------: |
  | `internal/config`         | `app/config.py`                |      618 |        428 |            1 |
  | `internal/privacyreplace` | `app/utils/privacy_replace.py` |      105 |          0 |            0 |
  | `internal/markdown`       | none (ADR 0041, mistletoe)     |       33 |        171 |            0 |

  The line counts are after the gate changes below, 756 lines of code in all. That is more
  than the limit of 700 lines of §4. `app/config.py` is one file, and a file never splits
  in a batch. `internal/markdown` is in this batch because the custom footer of
  `app/config.py` calls it.

- **Review:** you asked for smaller PRs (#48). The batch is a stack of five PRs:

  1. `internal/markdown`
  2. `internal/config`, part 1: the model and the loading of `profile.toml`
  3. `internal/config`, part 2: the tokens and the password check
  4. `internal/privacyreplace`
  5. this report.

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
  itsdangerous writes UTF-8. Now the port also writes UTF-8.
- **`VerifyPassword` (R2-13).** A bad hash in the configuration is now an error, not a
  wrong password.

Your review reversed two other fixes, which copied the bytes of Python libraries:
`writeNode`, which wrote HTML as BeautifulSoup does (R2-18), and the copy of urlparse's
`geturl()` (rows 12 and 15). See decision 8.

## Decisions at the gate (#48 to #53)

1. **The pydantic port (R2-08).** You chose a typed decode: a configuration format must
   exist that both implementations read, and a correction of the configuration before the
   migration is acceptable. `ParseConfig` and its conversion helpers (about 300 lines) are
   gone. The port decodes `profile.toml` with typed TOML. ADR 0040 records the decision.
2. **Inventory row L32 of `privacy_replace.py` (row 16).** Row L32 still asked for a copy
   of urlparse, against row L31 and ADR 0030. The PR of `internal/privacyreplace` corrects
   the row. The code does not change. I explained the edit in #48 and wait for your
   approval in that PR.
3. **ADR 0039 (row R2-17).** You accepted it: three more classes of malformed links, and
   the bytes of compressed tokens. In the review of #52, you also accepted the escapes of
   `url.URL.String()` in a replaced link, and ADR 0039 now lists them too.
4. **The Markdown renderer (rows R2-01, R2-02).** The custom renderers copied mistletoe's
   escaping, with a defect: an image `src` without escaping. You decided to use goldmark's
   own renderer (#49). `internal/markdown` is now a goldmark configuration of 33 lines,
   without the custom strikethrough parser and without the line-break step. Raw HTML
   passes through, as in mistletoe, and bleach sanitizes it at display. ADR 0041
   supersedes ADR 0021 and lists the differences from mistletoe.
5. **The `TODO(port)` markers of `internal/config`:**
   - `CSS_HASH` and `JS_HASH` stay a TODO until the static files are ported. A small
     package that holds only the embedded files prevents a cycle. Because of ADR 0005,
     `Init` will read the hashes from the files that the server serves.
   - The TODO for integers beyond 64 bits is gone: the TOML specification limits integers
     to 64 bits, and the typed decode refuses a larger value.
6. **The loading of the configuration (review of #50).**
   - The port decodes `profile.toml` one time. `validate` then checks the required fields,
     with one error for each missing field. BurntSushi/toml has no option for required
     keys.
   - A required text field with an empty value is an error. ADR 0040 records this
     difference from pydantic.
   - A post-parity note asks to move `IsActivityPubRequested` to the package of the HTTP
     handlers.
   - `SessionTimeout` and `InboxRetention` are `time.Duration` values.
7. **The token serializer (review of #51).**
   - The callers give only a hex string and `{"is_logged_in": bool}`, so the JSON is
     ASCII. The code that wrote U+2028 and U+2029 as Python does is gone.
   - The cut of the password to 72 bytes is gone. Go's bcrypt also uses only the first 72
     bytes, and a new test shows it with a hash from Python.
   - The maximum age of a token is a `time.Duration`, which `(*Config).CSRFTokenMaxAge`
     gives. `Loads` calculates the age with `time.Time`, in whole seconds as itsdangerous
     does, and a new test checks it.
   - `Dumps` documents the values that it accepts and the cases where its token is not the
     same as Python's.
   - `base64Decode` uses `base64.RawURLEncoding`, and `cutLast` replaces two
     `strings.LastIndex` blocks.
   - A post-parity note asks to move the serializer to a package of its own, or to use a
     compatible third-party package.
8. **The HTML of `internal/privacyreplace` (review of #52).** The custom writer that
   copied the output of bs4 is gone. The port writes the tree with `html.Render`. The
   caller passes the HTML to `bleach.clean`, which parses it again. ADR 0042 records the
   decision. A replaced link is now written with `url.URL.String()`, in place of a copy of
   `geturl()`. You accepted the other escapes that this gives, and ADR 0039 lists them.

## Changes outside this batch

- **Rulebook §4:** the home of `AP_CONTENT_TYPE` moves from `internal/app/activitypub.go`
  to `internal/config`. `app/config.py` defines it, and `app/activitypub.py` only imports
  it again.
- **Rulebook §0, "Readable Go":** new rules from your style guidance. Use a raw string for
  a literal with many `"` characters. Use a type such as `time.Duration`, not a primitive
  type, for a value with a meaning, and calculate with the methods of `time.Time` and
  `time.Duration`.
- **Rulebook §1:** the mistletoe entry follows ADR 0041, and the bs4 entry follows ADR
  0042 (write a tree with `html.Render`).
- **Post-parity notes:** `move-activitypub-check.md`, `extract-itsdangerous.md` and
  `parse-content-as-fragment.md` in `migration/post-parity/`.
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
  large because this session is long. The review of the stack (#48 to #53) cost about $24
  more until now, almost all Opus. It goes in the next line of the cost log. At this rate,
  the translation costs more than the estimate of the stress test. I propose to start the
  next batch in a new session, which starts with a small context.
