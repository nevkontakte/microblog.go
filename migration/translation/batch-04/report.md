# Translation, batch 4

Date: 2026-12-19. Prompt: `migration-kit/prompts/04-translation-kickoff.md`. Rulebook:
after #64.

## What ran

- **Order.** The report of batch 3 named the declarations of the first cycle as the next
  step. But `internal/app` imports four packages that did not exist:

  - `internal/urlcheck`
  - `internal/webfinger`
  - `internal/webmention`
  - `internal/workers`

  Rule 1 of rulebook §4 puts them first. This batch translates them. The declarations of
  the cycle are the next batch.

- **Units:**

  | Unit                  | Source                     | Go lines | Test lines | `TODO(port)` |
  | --------------------- | -------------------------- | -------: | ---------: | -----------: |
  | `internal/urlcheck`   | `app/utils/url.py`         |      264 |        111 |            1 |
  | `internal/webfinger`  | `app/webfinger.py`         |      339 |          0 |            3 |
  | `internal/webmention` | `app/utils/webmentions.py` |      261 |          0 |            3 |
  | `internal/workers`    | `app/utils/workers.py`     |      135 |          0 |            2 |

  - The batch has 999 lines of translated code, against 932 before the reviews. That is
    more than the limit of 700 lines of §4. The four files together are 418 lines of
    Python.
  - Three packages outside the units changed:
    - `internal/lru` (57 lines, with a test of 43) is the LRU cache of `@lru_cache`. It
      replaces the cache of `internal/highlight`.
    - `internal/httpclient` got `Response.Links` (51 lines, with a test of 103).
    - `internal/testserver` (99 lines, with a test of 59) is new. It serves fixed
      responses to the tests of the packages that fetch.
  - The original has tests only for `app/utils/url.py`. Their translation is in the test
    batches at the end (§4, rule 5).

- **Review:** a stack of six PRs:

  1. `internal/lru`
  2. `internal/urlcheck`
  3. `internal/webfinger`
  4. `internal/webmention`, with `Response.Links`
  5. `internal/workers`
  6. this report

- **Pipeline:** one implementer per unit. Then the batch had two review parts:

  - A: `urlcheck` and `webfinger`
  - B: `webmention` and `workers`

  Each part had two reviewers, one judge and one fixer. All 12 agents ran on Sonnet 5.5:
  no file of this batch is a protocol file of the model plan.

- **Checks:** `go vet ./internal/...` and `go build ./...` pass. CI runs `go test`.

## Reviews

- **Part A:** 26 findings, 13 from each reviewer. The judge confirmed 24 of them, merged
  into 13 rows (`confirmed-a.tsv`). The fixer applied all 13.
- **Part B:** 20 findings, 12 from reviewer 1 and 8 from reviewer 2. The judge confirmed
  15 of them, merged into 9 rows (`confirmed-b.tsv`). The fixer applied 8 rows. I applied
  B2, which needs a change in `internal/httpclient`.

The most important fixes:

- **Private addresses (A1, A2).** The table of private networks is now the one of Python
  3.11.18. An IPv4-mapped IPv6 address is checked as its IPv4 part. A zone (`%eth0`) no
  longer hides a link-local address.
- **Paths of `MakeAbs` (A5).** `url.URL.String` escaped the new path. So `/img.png?v=2`
  became `/img.png%3Fv=2`. The path now stays as it is, as `urlunsplit` writes it.
- **Cache sizes (A6).** The three caches of `url.py` never removed an entry. A host that
  later points to a private address stayed accepted. They are now LRU caches of the
  original sizes.
- **`<noscript>` (B4).** html5lib parses the content of `<noscript>` as elements. Go's
  parser read it as text, so it did not find a Webmention link in it.
- **A repeated `rel` (B5).** BeautifulSoup keeps the first value of a repeated attribute.
  The port read every value.

**One confirmed finding is partly undone (A3).** The judge confirmed a port of
`urllib.parse.urlparse` in `internal/urlcheck`. It relied on two inventory rows
(`opengraph.py` L124 and `webmentions.py` L61), which it believed were newer than
ADR 0030. They are older: ADR 0030 came from the stress test, after the inventory. ADR
0030 records your approval of `url.Parse` with these differences. Since batch 2, the rows
of `privacy_replace.py` follow it. So `CheckURL` uses `url.Parse` again. The two rows now
follow ADR 0030, like the rows of `privacy_replace.py`. The rest of A3 stays: a port above
65535 gives the original's error.

## Decisions for you

Each item is a `TODO(port)` in the code, unless the item says otherwise. My recommendation
comes first. All the items are decided.

1. **`MakeAbs` with a bad parent URL** (`internal/urlcheck`). Changed after the review of
   #66: `MakeAbs` returns an error, as Python raises `ValueError`, and the caller decides.
2. **The order of host-meta requests** (`internal/webfinger`). Decided in the review of
   #67: https first (ADR 0051, item 1).
3. **A link value that is not a string** (`internal/webfinger`). After the review of #67,
   `Webfinger` returns a typed document, so such a value gives an error (ADR 0052). The
   thread on #67 gives the context.
4. **SIGHUP** (`internal/workers`). Decided in the review of #69: the server stops on
   SIGHUP, SIGTERM and SIGINT, as the original does (ADR 0054).
5. **The order of close and wait** (`internal/workers`). Changed in the review of #69. The
   original closes the session, then waits up to 15 s for the cancelled loop. A
   `database.Session` is not safe for concurrent use, so the goroutine of the loop closes
   the session when the loop ends. If the loop does not stop in 15 s, the session stays
   open until the loop ends. You accepted this difference, so it is a comment and not a
   `TODO(port)`.
6. **The signature of `GetNextMessage`** (not a `TODO(port)`). Two inventory rows of
   `workers.py` said `(T, bool)`, and the other rows and the code say `(*T, error)`,
   because the query can fail. Decided in the review of #69: the two rows now say
   `(*T, error)`.
7. **`MakeAbs` or `url.URL.ResolveReference`** (`internal/urlcheck`). Decided in the
   review of #66: `ResolveReference` (ADR 0048).
8. **Proposals of the cleanup pass** (not `TODO(port)`). The cleanup cannot change a
   signature or a name (ADR 0049). The quality review found these:
   - Done, because they are only renames: `urlcheck.MustMakeAbs` → `MakeAbsNonEmpty` (in
     Go, `Must` means that the function panics), `urlcheck.getaddrinfo` → `lookupAddr`,
     `webfinger.GetWebfingerViaHostMeta` → `TemplateFromHostMeta`,
     `webmention.WebmentionFromMicroformats` → `FromMicroformats`, and
     `webmention.discoverWebmentionEndoint` → `findEndpoint`. Each one is in the cleanup
     commit of its package.
   - After parity, decided in the review of #67, with a `TODO(port)` marker:
     `httpclient.NewClient` takes an options struct in place of two booleans in a row.
   - Done, decided in the review of #68:
     - `Response.Links` returns `[]Link` in the order of the Python dict, in place of the
       keys and a map of maps.
     - `Webmention.ReceivedAt` is a `time.Time`.
   - Done, decided in the review of #69: `workers.RunForever` logs each error that ends
     the loop. A cancellation is at the Info level, and each other error, a deadline
     included, at the Error level.
9. **No worker code blocks after a cancel** (not a `TODO(port)`). Decided in the review of
   #69: the rulebook rule "Each wait ends on a cancel" (ADR 0056). The worker must stop
   eventually, with no time limit, so no test and no linter enforce it.

## Changes from the review of #66

- **The style guide** (`STYLE.md`, from
  [#71](https://github.com/nevkontakte/microblog.go/pull/71)) has rules 1.3 and 1.4: add
  context to an error that you return, and do not log it. All the code of this batch
  follows them.
- **`CheckURL` is also the port of `is_url_valid`.** It returns an `InvalidURLError` with
  the reason where `is_url_valid` returns `False`, and it does not log the reason. A port
  out of range or a failed DNS lookup gives another error, as Python raises. The cache of
  `check_url` changes no result, because `is_url_valid` depends only on the configuration
  and the cached DNS lookup.
- **`IsHostnameBlocked`** looks up the host and each domain that contains it in the set of
  blocked servers. It has no cache.
- **`MakeAbs`** takes and returns a `string`. No caller passes `None`. It resolves the
  reference with `url.URL.ResolveReference` (ADR 0048). After a second review, it keeps a
  URL with a scheme as it is, in place of each URL that starts with `http`. The tests
  assert the port's results, and a comment gives the original's result where it differs.

## Changes from the review of #67

- **ADR 0047** amends ADR 0036: each package of a batch gets its unit tests in the batch.
  When the translation gets to the tests of the original, the translation agent decides
  where each test file goes, and the batch report records the decision. The packages of
  this batch now have unit tests: `webfinger`, `webmention` and `workers` test their
  behavior on a local server or a fake queue.
- **ADR 0051:** the defects of `app/webfinger.py` are fixed, because no test depends on
  them. **ADR 0052:** `Webfinger` returns a typed document. Both lists of URLs try https
  first.
- **`httpclient.Client`:** `Do` returns a `Response` with the whole body, and gives a
  transport error when the body read fails. `Response.RaiseForStatus` ports
  `raise_for_status`. The rulebook says so. A failed read of the body is a `*url.Error`
  from `readTimeoutBody.Read`, and `Do` returns it as it is, with no second `*url.Error`
  around it.
- **Error strings** are distinct at each call site in all the packages of the batch.

After a second review of #67:

- **`Client.Get`** ports `client.get` with `params`. `internal/webfinger` and
  `internal/webmention` use it, and do not build the request.
- **The status is tested directly.** `getFirst` tests `Response.IsSuccess` and the status
  code, and makes a `ClientError` only for the log line and for the error that it returns.
  `STYLE.md` rule 1.5 and the rulebook ("HTTP") say so.
- **The first lrdd template** of a host-meta document is a method of its type.
- **The tests check the error apart from the result** (`STYLE.md` rule 7.9), and compare
  the WebFinger document with `cmp.Diff`. This also changes the tests of `urlcheck` and
  `webmention`. A new case covers a host-meta document that declares another encoding.
- **After parity:** `RaiseForStatus` becomes `ErrorForStatus` (a `TODO(port)` marker).

After a third review of #67:

- **The link lookups are methods.** `Resource.ActorURL` and
  `Resource.RemoteFollowTemplate` hold the lookups of `GetActorURL` and
  `GetRemoteFollowTemplate`. They and the lrdd lookup use one helper, `Links.find`. One
  `Link` type serves the WebFinger and the host-meta documents, because RFC 6415 defines
  the JRD as the JSON form of the XRD (ADR 0052).
- **The comment on the `CharsetReader`** of `TemplateFromHostMeta` gives the reasons for
  it.
- **`Client.Do` sets the User-Agent** of the server, as each request of the original does.
- **ADR 0053** amends ADR 0001: it defines the status "Amended by", which ADR 0036 uses.

## Changes from the review of #68

- **`Response.Links`** returns a `[]Link`. A `Link` has the key of the Python dict, the
  URL and the parameters. The function still joins repeated `Link` headers before it
  parses them, as httpx does: RFC 8288 lets one header hold a list of links, and RFC 9110
  lets a recipient join repeated headers with ", ". On bad input, the join gives other
  results than a parse of each header: an empty header adds a link with an empty key. The
  tests show this case, and a quoted value with ", <" that splits a link in two.
- **`Webmention.ReceivedAt`** is a `time.Time` in UTC. Nothing reads it.
  `datetime.Isoformat` has no caller now, so this batch does not add it.
- **Three `TODO(port)` markers** for after parity: a helper package for HTML parsing, URL
  safety checks in `httpclient.Client` or an `UntrustedURL` type, and an RFC 8288 parser
  for the `Link` header.
- **The godoc of `FromMicroformats`** describes the microformats2 items, without a
  reference to mf2py.
- **`internal/testserver`** replaces the local test servers of `webfinger` and
  `webmention`. It is in #67, the first PR that uses it. The rulebook (§6, "Test servers")
  tells the next batches to use it.
- **The webmention.rocks tests.** The original says that it passes all the tests of
  webmention.rocks. A new commit of #68 has a unit test for each of the 23 discovery
  tests, and a probe of the original on the same pages. The original fails tests 15, 22
  and 23. The port fails only test 23: after a redirect, it resolves a relative endpoint
  against the URL before the redirect, as the original does. The godoc gives these
  results. The owner decided to fix test 23 after parity, after a review of the security
  of the URL after the redirects (a `TODO(port)` marker). webmention.rocks is under the
  Apache License 2.0, and a comment on the test attributes the cases to it.

## Changes from the review of #69

- **ADR 0054** amends ADR 0019: the server stops on SIGHUP too, as the workers of the
  original do.
- **The session of a worker:** the goroutine of `RunForever` closes the session after the
  loop ends. Only one goroutine uses the session (decision 5).
- **The log of `RunForever`:** it logs the error that ended the loop, also a cancellation,
  because the error tells why the loop ended (decision 8). The names of the tasks in the
  log are an enum type.
- **ADR 0055** amends ADR 0019: when the loop of a worker fails, the server starts the
  worker again after 1 s, as supervisord restarts a worker of the original. The restart
  comes with the translation of `cmd/microblogpub`.
- **ADR 0056** and the rulebook rule "Each wait ends on a cancel": a function that takes
  `ctx` gives it to each call that can wait, so a worker stops after a cancel.
  `Session.Close` has a comment on its rollback, the one exception.
- **Two `TODO(port)` markers for after parity:** a refactor of the `Worker` interface, for
  example a worker that keeps its session, and a refactor of `mainLoop` and `RunForever`
  when the uses of the workers are clear.

## The cleanup pass

The process of [0049](../../../docs/adr/0049-clean-up-each-batch-after-the-translation.md)
ran on this batch after the reviews of #66 and #67, all on Opus:

1. Three cleanup agents made the code follow `STYLE.md`, within the limits of ADR 0049.
2. A quality reviewer compared each cleanup with its translation commit (`quality.tsv`).
   It found 0 changes of behavior, 0 breaks of the limits and 32 style findings.
3. A cleanup agent applied 26 of the findings. The other 6 change a signature or a name,
   so they are proposals (decision 8).
4. My own review shortened two chains of error context, in `internal/webmention` and in
   `MakeAbsNonEmpty`, where the inner error repeated the URL that the outer one adds.

Each PR of the stack has its cleanup in a separate commit, after its translation commit.
`go build`, `go vet` and gofmt pass on each commit.

## Changes outside this batch

- **`internal/lru`** replaces the LRU cache of `internal/highlight`. The rulebook puts a
  helper that more than one package uses in its own package (§4).
- **`internal/httpclient`** has `Response.Links`, the port of httpx's `Response.links`,
  and the `Client` type above. Rulebook §0 puts the port of a library behavior in the
  library's package.
- **`internal/testserver`** is new, for the tests of all the packages that fetch.
- **Inventory:** the two rows of A3 above, the rows of `url.py` (#66), the rows of
  `webfinger.py` (ADR 0051 and ADR 0052), and the two rows of `workers.py` on
  `GetNextMessage` (decision 6).

## Deviations

- **The usage limit stopped three reviewers.** They continued from their transcripts after
  the reset, and each finished its findings file.
- **My own edits after the fixers:**
  - B2: `Response.Links` and its test, and the call in `internal/webmention`.
  - A3: `url.Parse` in `CheckURL` and `MakeAbs` (above), and the probe tests of `MakeAbs`
    and `CheckURL`.
  - The cache of `internal/highlight` moved to `internal/lru`.
- **The usage limit stopped the quality reviewer.** It continued from its transcript after
  the reset.
- **The quality reviewer ran `git log` once**, where its prompt allows only `git show`. It
  read the commit hashes and changed nothing.
- **Cost script:** it counted the 12 subagents of this batch in the phase before it. The
  log has the correct counts.

## Burndown and next

- **Done:** 17 of 58 units (29%).
- **Next:** the declarations of the first cycle for your review (§4, batch 5):
  `actor.Actor` (`BaseActor`), `actor.LOCAL_ACTOR`, `actor.RemoteActor`, `httpsig.auth`,
  `source.dedup_tags` and `source.hashtagify`. Then `internal/app`, from
  `app/activitypub.py`.
- **Cost:** about $83 for this batch, in three lines of `migration/cost-log.tsv`:

  - `3-batch04`, the translation and this report: $13.39 ($8.05 Opus and $5.34 Sonnet), in
    30 active minutes.
  - `3-batch04-review`, the cleanup pass and the first review rounds: $32.08 Opus, in 90
    active minutes.
  - `3-batch04-review2`, the later review rounds of #67 to #70: $37.81 Opus, in 144 active
    minutes.

  The reviews cost five times the translation. The CI work of #64 before this batch has
  its own line, `ci-faster-judge` ($13.64). The script now gives $13.39 for `3-batch04`,
  where the first version of this report gave $12.79: the line was written before the last
  minute of its phase ended.

- **Cost of the reviews and the cleanup pass:** about $32, all Opus, in 89 active minutes
  (line `3-batch04-review`). It includes the changes from the reviews of #66 and #67, the
  setup of #71 and the cleanup pass with its 5 subagents.
- **Estimate for batch 5:** the declarations are about 100 lines with no fan-out. About 20
  minutes of wall clock, and 15 minutes of your attention.
