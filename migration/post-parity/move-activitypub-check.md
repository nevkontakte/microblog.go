# Move IsActivityPubRequested out of internal/config

Status: open, for after parity. Asked by the owner in the review of batch 2
([#50](https://github.com/nevkontakte/microblog.go/pull/50)).

`config.IsActivityPubRequested` is the port of `is_activitypub_requested` in
`app/config.py`. It reads the `Accept` header of a request. This is content negotiation,
not configuration. The port keeps it in `internal/config` until parity, because the
translation is one to one (ADR 0009).

After parity, move the function to the package of the HTTP handlers and update its
callers.
