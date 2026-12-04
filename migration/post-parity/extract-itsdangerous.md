# Move the itsdangerous port out of internal/config

Status: open, for after parity. Asked by the owner in the review of batch 2
([#51](https://github.com/nevkontakte/microblog.go/pull/51)).

`config.URLSafeTimedSerializer` is a port of the class of the same name in itsdangerous
2.1.2. The original makes its two serializers in `app/config.py`, so the port is in
`internal/config` until parity, because the translation is one to one (ADR 0009).

After parity, do one of these:

- Move the serializer to a package of its own, with its tests.
- Use a third-party Go package in its place. The package must make and read the same
  tokens as itsdangerous 2.1.2. The tests in `internal/config/config_test.go` give tokens
  that the original made.
