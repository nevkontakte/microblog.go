# Translation, batch 3

Date: 2026-12-13. Prompt: `migration-kit/prompts/04-translation-kickoff.md`. Rulebook:
after #57, with the changes of this batch.

## What ran

- **Units:**

  | Unit                 | Source                   | Go lines | Test lines | `TODO(port)` |
  | -------------------- | ------------------------ | -------: | ---------: | -----------: |
  | `internal/media`     | `app/media.py`           |      105 |        127 |            0 |
  | `internal/highlight` | `app/utils/highlight.py` |      423 |        206 |            0 |
  | `internal/database`  | `app/database.py`        |      525 |        541 |            0 |
  - The `internal/highlight` lines are `highlight.go` (313) and `styles.go` (110). The
    `internal/database` lines are `database.go` (369) and `codec.go` (156).
  - The batch has 1053 lines of code after the reviews (841 before). That is more than the
    limit of 700 lines of §4. Most of it is the session and the codecs that rulebook §2
    "Database" defines, and these are one unit.

- **Review:** a stack of four PRs:
  1. `internal/media` (#58)
  2. `internal/highlight` and ADR 0043 (#59)
  3. `internal/database` and ADR 0044 (#60)
  4. this report

- **Pipeline:** one implementer per unit, two reviewers for each part, one judge and one
  fixer for each part. The two parts are media with highlight, and database. All agents
  ran on Sonnet 5.5: no file of this batch is a protocol file of the model plan.
- **Before the fan-out**, I made the data and the decisions that the implementers needed:
  - `migration/scripts/gen_highlight_data.py` wrote the alias table and the CSS of each
    style from Pygments 2.15.1. After your review of #59, the port uses chroma's styles
    and aliases, and the script is gone.
  - Probes of the original: the outputs of `highlight()`, the media signatures, the SQLite
    formats of SQLAlchemy, and the start of a transaction (see ADR 0044).
- **Checks:** `go vet ./internal/...` and `go build ./...` pass. In CI,
  `go test ./internal/...` passes on #58 and #59.

## Reviews

- **Media and highlight:** 22 findings, 11 from each reviewer. The judge confirmed 17 of
  them, merged into 11 rows (`confirmed-a.tsv`). The fixer applied all 11.
- **Database:** 20 findings, 7 from reviewer 1 and 13 from reviewer 2. After the merge of
  duplicates, the judge confirmed 7 rows (`confirmed-b.tsv`) and did not confirm 7. The
  fixer applied all 7. Two rows that it did not confirm are questions for you (below).

The most important fixes:

- **Blank lines in code (A1).** Pygments removes the newlines at the two ends of the code,
  and chroma does not. Each fenced block of a post starts with a newline, so each block
  would show a blank first line.
- **Lexer lookup (A2).** `lexers.Get` also matches file names. An alias that chroma does
  not know could get an unrelated lexer (`ecl` gave Prolog). Now only a lexer with the
  alias is used, and plain text otherwise (ADR 0026).
- **No line spans (A9).** Chroma wrapped each line in two spans that Pygments does not
  write.
- **Defaults (B1, B2).** `Insert` cuts the time to microseconds, as Python's `now()`. A
  new tag option `default=true` gives `Notification.is_new` its default of `True`.
- **Rollback after a cancel (B3).** A rollback with a cancelled context failed, and the
  connection went back to the pool inside its transaction. The rollback now runs without
  the cancel, and `Close` discards a connection whose rollback failed.
- **Database path (B5).** SQLite reads `?`, `#` and `%` in a `file:` URI. The path is now
  escaped, so the port opens the file that the original opens. After your review, the URI
  comes from `net/url`.

## Decisions for you

1. **Open rows block `Close` (#60, B4).** A `*sql.Rows` that a caller does not close
   blocks `Session.Close`. I propose to keep the standard `database/sql` shape, with the
   rule that a caller closes its rows. The other way is a `Query` that takes a scan
   function.
2. **JSON `None` (#60, B10).** SQLAlchemy writes an explicit `None` in a JSON column as
   the text `null`, and the port writes SQL `NULL`. Both read back as `None`, and no query
   of the original tests a JSON column for `NULL`. I propose to tolerate it, with an ADR.
3. **Where the transaction begins (#60, ADR 0044).** At the first write, as the original
   does (my proposal), or at the first statement, as SQLAlchemy intends. The options and
   their behavior under contention are in the thread on the ADR.
4. **`Close` without a context (#60).** I propose to keep `Close()`, because the rollback
   must run when the request's context is cancelled. `Close(ctx)` could only carry values
   for the log.

## Changes from your review

### `internal/media` (#58)

- **The expiry is a `time.Time`.** It is the start of a period of 24 hours. The code
  calculates with `Truncate`, `Add` and `After`, and writes the number of the period only
  in the signature and the URL. The bytes of both stay the same.
- **`ResizedMediaURL` still panics** on an unsupported size. Its callers give only the
  constant 50. The proxy route gets the size from a URL, and it checks the size itself
  (`app/main.py:1441`).
- **The size** is the side of a square that the image fits in: Pillow's
  `thumbnail((size, size))`. The original also supports only 50 and 740. The doc comments
  say so.
- **The size is a type,** `media.Size`, with the constants `SizeIcon` (50, the avatars)
  and `SizeImage` (740, the images of a post).
- **Post-parity notes:** `media-proxy-types.md` (`MediaProxy` and `ProxiedMediaURL` types
  with methods) and `config-as-dependency.md` (no global configuration).

### `internal/highlight` (#59)

- **Chroma's styles, not the CSS of Pygments.** A comparison of the colors (in #59) found
  a close chroma match for only 1 of the 11 Pygments styles that chroma does not have.
  With your approval:
  - `Init` uses the chroma style of the theme. It maps the 3 renamed Pygments styles, and
    the other missing ones to the closest chroma style, with a warning in the log.
  - `friendly_grayscale`, the default, is a chroma style in `styles.go`, with the entries
    of Pygments.
  - The CSS is chroma's own CSS (`.chroma .k { … }`), with `line-height: 125%` as in
    Pygments. The bleach policy of the port also keeps the class `chroma` (rulebook §2).
    For a theme other than the default, the code box has the theme's background. You need
    to approve this.
  - The 48 CSS files, the test against the CSS of Pygments and its test data are gone.
- **Chroma's aliases, not the table of Pygments.** `LexerAlias` gives the first alias of
  the chroma lexer, with a map of 6 entries for the aliases that Pygments does not have.
  It also matches the name of a chroma lexer (`markdown`). The alias table is gone.
- **Chroma v3.1.1, not v2.27.0.** The API changes are small (`Tokenise` and `Format` with
  iterators, `styles.Lookup`). The rulebook's table of dependencies names `chroma/v3`. A
  recount with v3 also corrected two of my numbers: 334 Pygments lexers are missing from
  chroma (I wrote 253), and `gruvbox-dark` has other colors in chroma's `gruvbox`.
- **ADR 0043 is rewritten** with these decisions, the numbers of the comparison and the
  tolerated differences that you approved. Its new name is "Highlight code with the styles
  and lexers of chroma".
- **Highlighted code with `<`.** As you decided, the port keeps the defect of the
  original: the lexer gets the HTML of the code, so the page shows `&lt;` for `<`. A
  `TODO(post-parity)` and the note `highlight.md` mark it for after parity.
- **Post-parity note `highlight.md`:** the text of the code, the package variables, a
  `pre` with two highlighted `code` elements, and the class `language-NAME` that the HTML
  standard suggests.
- **Code:** one helper writes the children of a node (`renderChildren`). The comments on
  the two panics say why the parser cannot fail.
- **Tests:** subtests everywhere, and `cmp.Diff` on the whole output of `Highlight`. A
  test of the cache itself replaces the test that only checked that two results are the
  same. `BenchmarkHighlight` measures `Highlight` without the cache.
- **ADR 0043 is clearer** about the style names (chroma has both `dracula` and the
  different `darcula`), about the sanitizer (bluemonday with bleach's policy), and about
  the form of the CSS.

### `internal/database` (#60)

- **The transaction starts at the first write.** ADR 0044 now cites SQLAlchemy's own
  documentation of this `sqlite3` behavior. The choice between the original's behavior and
  SQLAlchemy's intended isolation is open for you in #60.
- **Programming errors panic.** `Update` with a name that is not a column, or with `id`,
  panics. A failed conversion of an argument (for example a value that JSON cannot encode)
  now fails the transaction, as a failed flush does in SQLAlchemy.
- **The database path is a `file:` URI from `net/url`,** made from the absolute path, in
  place of the hand-written escapes.
- **`toDB` documents which conversions SQLAlchemy needs:** the time text, JSON for maps
  and slices, and pointers to these. The cases that only repeated the defaults of
  `database/sql` (named strings, `[]byte`) are gone.
- **A time read from a `DATETIME` column is UTC,** as the driver parses it with the DSN of
  `Init`. The extra `.UTC()` is gone, and a test checks the location.
- **The package doc states the rule for query text:** a constant with `?` placeholders. An
  extra security review found no SQL injection.
- **New tests:** sessions in parallel goroutines, with a read before the first write;
  `Close` after the request's context is cancelled; a failed argument conversion. CI runs
  `go test -race ./internal/...`.
- **Post-parity note:** `database-as-dependency.md` (no global connection pool).
- **Query text is a constant.** `Query`, `QueryRow`, `Exec` and `ExecNoTx` take the
  unexported type `sqlConstant`, as `safehtml` does. Another package can give only a
  string constant, so the compiler refuses a query built from data. A list of values of
  any length goes through `json_each(?)`. Rulebook §2 "Queries" and ADR 0044 say so.
- **One time layout.** The original writes every datetime through SQLAlchemy, with six
  fraction digits, so the reader no longer accepts text without a fraction.
- **Error strings name the step that failed** (`absolute path of …`, `open …`), not the
  caller. No other error string in the stack repeats one.
- **ADR 0044** now says what Python's `sqlite3` does, and why the Go driver does not do
  it.
- **Tests:** one `TestClose` with a subtest for each case. Each checks from another
  connection that the rows are gone and the lock is free. The parallel test uses
  `errgroup` (`golang.org/x/sync`, a new test dependency).

## Changes outside this batch

- **ADR 0043:** highlight with chroma's styles, CSS and lexers, in the layout of Pygments.
  The bleach policy of the port keeps the class `chroma`. The default style
  `friendly_grayscale` is defined in the port.
- **ADR 0044 supersedes 0017.** A probe showed that the original sends `BEGIN` only before
  the first write. A transaction from the first read could fail a later write with
  `SQLITE_BUSY_SNAPSHOT`. ADR 0044 is 0017 with that change, and the status of 0017 is
  _Superseded by 0044_.
- **Rulebook:**
  - §2 "Database": a session begins its transaction at its first write.
  - §2 "Code blocks": the alias comes from `highlight.LexerAlias`, chroma's first alias.
    It also cites ADR 0043.
  - §2 "bleach": the list of classes also has `chroma`.
  - §4: the homes of the codecs (`codec.go`) and of `LexerAlias`.
  - The links to ADR 0017 point to ADR 0044.
- **`go.mod`:** `github.com/alecthomas/chroma/v3` v3.1.1. ADR 0020 adopted `chroma/v2`.
  After your review of #59, ADR 0043 changes the module path to `chroma/v3`.
- **From the review of batch 2** (merged after its report):
  - #56 added the line `3-batch02-review` to the cost log.
  - #57 replaced `(*Config).CSRFTokenMaxAge` with the generic type `config.Duration[U]`
    (`Duration[Seconds]`, `Duration[Days]`). The configuration fields `InboxRetention`,
    `SessionTimeout` and `CSRFTokenExp` now decode directly into `time.Duration` values.
    Rulebook §0 names the type.

## Deviations

- **The database judge read one findings file only, at first.** I moved the folder of this
  batch for a moment, to change branches, while the judge read it. I gave it the second
  file after that, and it ruled on all 20 findings.
- **Denied commands.** The database judge tried to run `go test` and `git status` once
  each. Both are denied, and they changed nothing.
- **My own edits after the fixers:**
  - doc comments on the exported names of `internal/media`
  - `go mod tidy`, which marks chroma as a direct dependency

  The media and highlight judge did not confirm the `go.mod` finding, because it cited no
  rule.

## Burndown and next

- **Done:** 13 of 58 units (22%).
- **Next:** the declarations of the first cycle for your review (prompt 04, batch 4), then
  `internal/app`. The first cycle holds the shared declarations of rulebook §4:
  `RawObject`, the model structs and `BaseActor`. The models use the tag options of this
  batch.
- **Cost:** about $17 for this batch until this report (line `3-batch03` of
  `migration/cost-log.tsv`): $11 Opus and $5 Sonnet. This session started with a small
  context after the compaction, so the orchestration cost is lower than in batch 2.
- **Estimate for batch 4:** about 40 to 60 minutes of wall clock, from the 25 minutes of
  this batch for about 840 lines. Your attention: the review of the stack, about 30 to 60
  minutes.
