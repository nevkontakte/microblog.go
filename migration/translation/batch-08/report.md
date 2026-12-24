# Translation, batch 8

Date: 2026-12-22. Prompt: `migration-kit/prompts/04-translation-kickoff.md`. Rulebook:
after #78.

## What ran

- **Unit:** `app/models.py` (656 lines of Python) to `internal/app/models.go`, the third
  file of the first cycle of `internal/app` (rulebook §4).

  | Unit                     | Go lines | Test lines | `TODO(port)` | `BUG(port)` |
  | ------------------------ | -------: | ---------: | -----------: | ----------: |
  | `internal/app/models.go` |      905 |        878 |            0 |           0 |

- **Design:** ADR 0059, which amends ADR 0044. Each query names the columns that it reads
  and gives `Rows.Scan` the destinations in the same order, in the same call. The models
  have no column list or scan method. A query must name its columns, because the order of
  the columns on disk depends on the migration history of the database. The fixture of
  this batch shows it: in a database that the original made, `outbox.slug` and
  `outbox.conversation` are the last columns.
- **Names:** the rulebook now lists the fields of `InboxObject` and `OutboxObject` that
  collide with a method of `BaseObject`, as ADR 0058 asks: the suffix `Column` for a
  column, and `ActorRelation` for the relation `actor` of `InboxObject`. Six inventory
  rows now use these names.
- **Pipeline** (`migration/translation/prompts/README.md`):

  1. An implementer and two reviewers, on Sonnet 5.6. The findings were few and confirmed
     by the code, so I ruled on them myself, with no judge and no fixer.
  2. A cleanup, a quality review and a second cleanup with its findings, on Opus 5.5.
  3. Unit tests, on Sonnet 5.6.
  4. Two Opus 5.5 reviewers on the final file, which the model plan asks for `models`
     (deviation D2).
  5. My own review against `STYLE.md` and the original.

- **PRs:** a stack of three:

  1. ADR 0059, the rulebook and inventory names, and the saved actor and objects: `Actor`,
     `InboxObject`, `OutboxObject`, and the `Upload` and `OutboxObjectAttachment` that
     `OutboxObject.attachments` reads.
  2. The other 11 models and their 2 enums.
  3. This report.

- **Checks:** `go vet ./internal/...`, `go build ./...` and gofmt pass at each commit. CI
  runs `go test`. No test ran before the PR, because `go test` is denied in the session.

## Reviews

- **Sonnet reviewers:** 4 findings, 3 different. A test of the column lists was missing
  (both reviewers). The design of the review of #81 removed these lists. The comment on
  `Revisions` gave the form of `ObjectRevision`, but `send_update` writes the keys
  `ap_object`, `source` and `updated`. The comment now gives these keys. The header now
  lists the backref `OutboxObjectAttachment.outbox_object`, which no code reads.
- **Opus reviewers:** 4 findings, 3 different:
  - `Actor.Server` had a `BUG(port)` marker that said that `urlparse` raises where
    `url.Parse` fails. That is true only for an unmatched `[`. For the other errors,
    `urlparse` gives a host. The rulebook rule for `urlparse(u).hostname` decides this
    case, so a comment that cites the rule replaces the marker.
  - Inventory row 494 wrote `revisions` only when the loaded value was NULL. The original
    writes it also for `[]`, because `revisions or []` then makes a new list. Row 222 for
    `boxes.py` already said so. Row 494 now agrees.
  - The fixtures of the URL test left the `ap_id` column empty, so a URL that reads the
    wrong one of the column and the object passed. The fixtures now set both.
- **Quality review:** 4 findings, all on style. The second cleanup applied 3. The fourth,
  a type for the poll type, changes a field type, so it is a proposal below. The reviewer
  found no change of behavior.
- **My review:** I wrapped the lines that were longer than 90 columns.
- **Owner review of #81:** the first design had a column list and a scan method for each
  model. A swap of two columns of the same type in them read the wrong data, and the test
  did not see it. The owner rejected a scan by column name, because it is a small ORM. ADR
  0059 now puts the column list and the destinations in each query.

## Tests

- **The `ap_actor` round trip from the review of #73.** The original wrote one row each of
  `actor`, `inbox` and `outbox` through its own models (`testdata/models.sql`, written by
  `testdata/models_fixture.py` with the original's virtualenv). The test writes a model
  with the same values with `Session.Insert`, and compares what SQLite stores for the two
  rows: the type and the text of each column, with the JSON columns compared as parsed
  JSON. This tests the `db` tags, the field types and the defaults of the models. The one
  known difference is a nil JSON value, which the port writes as SQL NULL (rulebook §2).
  The actor has non-ASCII text, `<`, a nested object, a `null`, a float and an empty list.
  The rows also have a JSON `null`, an empty JSON list and an enum. In the review of #81,
  the owner removed the read of these rows, because the test itself defined its query: the
  codec tests of `internal/database` test the formats, and now include the text that
  `json.dumps` writes.
- The logic of the models: attachments, URL, the related objects, the facepile item of a
  Webmention, the enums, and the methods of `BaseActor` and `BaseObject` that read the
  columns.

## Owner review of #82

The owner accepted the three proposals of the first version of this report, and asked for
one more change:

1. `PollAnswer.PollType` has the enum type `PollType`, with the values `oneOf` and
   `anyOf`.
2. `IndieAuthAccessToken.ExpiresIn` is a `database.Duration[config.Seconds]`. This new
   codec stores a `time.Duration` as an integer of seconds, as `config.Duration` reads one
   from `profile.toml`.
3. `OAuthClient.RedirectURIs` is a `[]string`. A nil slice is NULL and an empty slice is
   `[]`, as for `VotedForAnswers`. Row 528 changes to match.
4. The enums have no method for the value of a member. A constant holds the name of the
   member, which the database stores and the admin form sends. The original reads a value
   only in `boxes.py:59` (`notification_type.value`), which will lower-case the name. The
   `Value` method of `VisibilityEnum` (batch 6) goes, in #81. The rulebook rule for
   `enum.Enum` changes to match. An intermediate version, with constants that held the
   value and a codec to the name, is gone.

`OutboxObject.URL` took `PublicID[:7]`, which panics for an ID shorter than 7 bytes, and
Python's slice does not fail. The owner accepted the fix in the review of #81. It now
takes at most 7 bytes.

## Burndown and next

- **Done:** 20 of 58 units (34%).
- **Next (batch 9):** the next file of the cycle in rulebook §4, `app/actor.py`. Its batch
  also tests `RemoteObjectFromRawObject`, which batch 7 could not test.
- **Cost:** $29.95 in 73 active minutes (line `3-batch08` of `migration/cost-log.tsv`):
  $27.07 Opus, $2.88 Sonnet, and less than $0.01 Haiku, which the harness uses. The time
  includes #79. The Opus share is larger than in batch 7, because of the two Opus
  reviewers and the stack rebuilds. `session_cost.py` now has the rates of Sonnet 5.6, the
  same as Sonnet 5.5.
