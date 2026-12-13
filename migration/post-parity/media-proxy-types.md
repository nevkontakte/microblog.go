# Give the media proxy types of its own

Status: open, for after parity. Asked by the owner in the review of batch 3
([#58](https://github.com/nevkontakte/microblog.go/pull/58)).

`internal/media` translates `app/media.py` one to one (ADR 0009): free functions that take
and give strings. After parity, refactor it into types with methods:

- `MediaProxy`, which holds what the functions now read from `internal/config` (the base
  URL and the secret) and the clock.
- `ProxiedMediaURL`, which holds the expiry, the signature, the remote URL and the size.
  It writes the URL of the proxy, and parses and verifies a URL that the proxy routes get.

The URLs and signatures must stay the same bytes: links in cached and federated HTML
depend on them. The tests in `internal/media/media_test.go` give values that the original
made.
