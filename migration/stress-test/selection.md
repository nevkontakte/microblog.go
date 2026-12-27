# Stress test: file selection

Date: 2026-11-28. Prompt: `migration-kit/prompts/03-stress-test.md`, round 1.

## Criterion

Each file in `migration/manifest.tsv` scores its gap inventory rows plus 5 for each
rulebook section that those rows exercise. A file with many rows in many sections tests
the most rules at once. The top three are taken, as the prompt asks, with no choice by
taste.

| Rank | File               | Score | Inventory rows | Sections | Lines |
| ---: | ------------------ | ----: | -------------: | -------: | ----: |
|    1 | `app/boxes.py`     |   203 |            153 |       10 |  2761 |
|    2 | `app/admin.py`     |   133 |             78 |       11 |  1282 |
|    3 | `app/main.py`      |   131 |             66 |       13 |  1728 |
|    4 | `app/models.py`    |    92 |             67 |        5 |   656 |
|    5 | `app/actor.py`     |    64 |             29 |        7 |   455 |
|    6 | `app/ap_object.py` |    59 |             24 |        7 |   349 |
|    7 | `app/indieauth.py` |    58 |             28 |        6 |   552 |
|    8 | `app/httpsig.py`   |    55 |             20 |        7 |   353 |

The top three, `app/boxes.py`, `app/admin.py` and `app/main.py`, lead the fourth by 39
points or more. Together they have 5,771 lines and 297 inventory rows.

## Proof: the sections each file exercises

### `app/boxes.py` → `internal/app/boxes.go`

- **§2 Database (write-through):** 61 rows, for example `_handle_undo_activity`,
  `boxes.py:104`, `boxes.py:133`.
- **§2 HTTP (where a 500 is written):** 23 rows, for example `boxes.py:123`,
  `boxes.py:196`, `boxes.py:263`.
- **§2 Control flow and errors (panic):** 18 rows, for example `boxes.py:177`,
  `boxes.py:217`, `boxes.py:277`.
- **§2 Types and values:** 16 rows, for example `boxes.py:72`, `boxes.py:582`,
  `boxes.py:977`.
- **§2 Control flow and errors:** 16 rows, for example `boxes.py:508`, `boxes.py:515`,
  `boxes.py:832`.
- **§2 Datetime:** 8 rows, for example `send_create`, `send_create`, `boxes.py:779`.
- **§2 Control flow and errors (cancellation):** 4 rows, for example `boxes.py:615`,
  `boxes.py:2345`, `boxes.py:2356`.
- **§2 Text indexing:** 3 rows, for example `boxes.py:675`, `boxes.py:711`,
  `boxes.py:2552`.
- **§1 Libraries:** 2 rows, for example `boxes.py:600`, `boxes.py:847`.
- **UNKNOWN rows:** 2 rows, for example `boxes.py:1122`, `boxes.py:2480`.

### `app/admin.py` → `internal/web/admin.go`

- **§2 HTTP (FastAPI implicit behavior):** 29 rows, for example `login_validation`,
  `admin.py:92`, `admin.py:161`.
- **§2 Types and values:** 10 rows, for example `admin.py:48`, `admin.py:92`,
  `admin.py:161`.
- **§2 Database (write-through):** 9 rows, for example `admin.py:763`, `admin.py:889`,
  `admin.py:910`.
- **§2 HTTP (where a 500 is written):** 8 rows, for example `admin.py:187`,
  `admin.py:195`, `admin.py:880`.
- **§2 HTTP (ServerError):** 7 rows, for example `admin.py:70`, `admin.py:76`,
  `admin.py:80`.
- **§2 Control flow and errors:** 4 rows, for example `admin.py:103`, `admin.py:105`,
  `admin.py:107`.
- **§2 Exact output:** 3 rows, for example `login_validation`, `admin.py:73`,
  `admin.py:1281`.
- **§2 HTTP (middleware):** 3 rows, for example `admin.py:227`, `admin.py:429`,
  `admin.py:1277`.
- **§2 Dict order:** 2 rows, for example `admin_direct_messages`, `admin.py:219`.
- **§2 Control flow and errors (cancellation):** 2 rows, for example `admin.py:74`,
  `admin.py:109`.
- **§2 Control flow and errors (panic):** 1 rows, for example `admin.py:906`.

### `app/main.py` → `internal/web/main.go`

- **§2 HTTP (FastAPI implicit behavior):** 17 rows, for example `main.py:286`,
  `main.py:345`, `main.py:459`.
- **§2 HTTP (ServerError):** 15 rows, for example `main.py:190`, `main.py:493`,
  `main.py:557`.
- **§2 HTTP (middleware):** 12 rows, for example `main.py:592`, `main.py:679`,
  `main.py:988`.
- **§2 Types and values:** 6 rows, for example `main.py:286`, `main.py:345`,
  `main.py:389`.
- **§2 HTTP (where a 500 is written):** 3 rows, for example `main.py:669`, `main.py:1442`,
  `main.py:1686`.
- **§2 Control flow and errors:** 3 rows, for example `main.py:1086`, `main.py:1494`,
  `main.py:1522`.
- **§2 Dict order:** 2 rows, for example `main.py:1365`, `main.py:1370`.
- **§2 Control flow and errors (cancellation):** 2 rows, for example `main.py:1501`,
  `main.py:1527`.
- **§2 Control flow and errors (panic):** 2 rows, for example `main.py:1633`,
  `main.py:1682`.
- **§2 Exact output:** 1 rows, for example `_gen_rss_feed`.
- **§2 Datetime:** 1 rows, for example `json_feed`.
- **§2 Database (sessions):** 1 rows, for example `main.py:237`.
- **§2 Text indexing:** 1 rows, for example `main.py:843`.
