# Stress test, round 2: file selection

Date: 2026-11-29. Prompt: `migration-kit/prompts/03-stress-test.md`, round 2.

## Criterion

Prompt 03 asks for fresh files, weighted toward the sections that round 1 changed. The
round-1 files (`app/boxes.py`, `app/admin.py`, `app/main.py`) are excluded. Each other
file of the manifest gets this score:

- 1 point for each inventory row of the file;
- 2 points for each site of a changed construct (the table below);
- 10 points for each group of changed constructs that the file has.

| Group                        | Amendment | Pattern in the Python file                                       |
| ---------------------------- | --------- | ---------------------------------------------------------------- |
| `urlparse(...).hostname`     | S4        | `.hostname`                                                      |
| `str.format`                 | S4        | `.format(`                                                       |
| `quote`                      | S4        | `quote(`                                                         |
| base64 decode                | S4        | `b64decode`                                                      |
| sort                         | S4        | `sorted(`, `.sort(`                                              |
| RawObject read and build     | S4, S6    | `.get("`, `"type": `                                             |
| values in log text           | S3        | `logger.<level>(f"`                                              |
| forms and query              | S7        | `Form(`, `Query(`, `UploadFile`, `request.form(`, `query_params` |
| HTTP errors and URLs         | S7        | `HTTPException`, `url_for(`, `StaticFiles`                       |
| comparison with another type | S5        | ` in {`, ` not in {`, ` in [`                                    |
| enum members                 | §4        | `Enum.<MEMBER>`                                                  |

## Result

| Rank | File                 | Score | Rows | Sites | Groups | Lines |
| ---: | -------------------- | ----: | ---: | ----: | -----: | ----: |
|    1 | `app/indieauth.py`   |   168 |   28 |    45 |      5 |   552 |
|    2 | `app/activitypub.py` |   136 |   18 |    34 |      5 |   408 |
|    3 | `app/httpsig.py`     |   132 |   20 |    26 |      6 |   353 |
|    4 | `app/actor.py`       |   131 |   29 |    31 |      4 |   455 |
|    5 | `app/ap_object.py`   |    96 |   24 |    31 |      1 |   349 |
|    6 | `app/webmentions.py` |    94 |   24 |    15 |      4 |   232 |
|    7 | `app/micropub.py`    |    94 |    4 |    15 |      6 |   168 |

The top three have 1,313 lines and 66 inventory rows.

- `app/indieauth.py`: forms and query (14 sites), HTTP errors and `url_for` (9), RawObject
  reads (18), log values (3), one membership test.
- `app/activitypub.py`: enum members (8, `FetchErrorTypeEnum` and `VisibilityEnum`),
  membership tests (8), RawObject reads and builds (15), one `str.format`, log values (2).
  It is the first file of import cycle 1 (S1), so it uses 4 of the 7 declared names.
- `app/httpsig.py`: log values (13), base64 decode (2), `urlparse(...).hostname` (1), HTTP
  errors (5), membership tests (3). It is in cycle 1 too.

The rulebook makes `app/indieauth.py` and `app/httpsig.py` protocol files, so their
reviewers, judge and inspector run on Opus. The others run on Sonnet, per the model plan.
