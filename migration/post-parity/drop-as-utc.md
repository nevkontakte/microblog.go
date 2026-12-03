# Drop datetime.AsUTC

Status: open, for after parity. Asked by the owner in the review of batch 1
([#47](https://github.com/nevkontakte/microblog.go/pull/47)).

`datetime.AsUTC` is the port of `as_utc` in `app/utils/datetime.py`. It gives a time the
UTC zone and keeps its fields. Its two callers (`app/actor.py:251`, `app/boxes.py:2147`)
pass a time from the database. The Go database codec already reads these columns as UTC,
so `AsUTC` changes nothing in the port.

After parity, delete `AsUTC` and use the value directly at its call sites.
