# Pass the database as a dependency

Status: open, for after parity. Asked by the owner in the review of batch 3
([#60](https://github.com/nevkontakte/microblog.go/pull/60)).

The original keeps its database engine in a module-level variable of `app/database.py`
(`async_engine`), and the port keeps the connection pool in the package variable
`database.DB` (ADR 0009). `NewSession` and `ExecNoTx` read it directly, and each test
replaces it.

After parity, give each user of the database the pool as a value: a field of a type, or a
parameter of a constructor. Then the tests do not change global state, and they can run in
parallel. Do this together with [config-as-dependency.md](config-as-dependency.md),
because `database.Init` reads `config.DBPath`.
