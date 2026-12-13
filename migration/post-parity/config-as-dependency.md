# Pass the configuration as a dependency

Status: open, for after parity. Asked by the owner in the review of batch 3
([#58](https://github.com/nevkontakte/microblog.go/pull/58)).

The original keeps its configuration in module-level variables of `app/config.py`, and the
port keeps them in package variables of `internal/config` (ADR 0009). Each package reads
them directly, and each test sets and restores them.

After parity, give each package the configuration that it needs as a value: a field of a
type, or a parameter of a constructor. Then the tests do not change global state, and they
can run in parallel.
