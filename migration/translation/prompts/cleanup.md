# Cleanup (translation, prompt 04)

You clean up the Go translations of one batch, after the fidelity review and the fixes
([ADR 0049](../../../docs/adr/0049-clean-up-each-batch-after-the-translation.md)). The
translations are correct. Your job is to make them read as Go without a change in
behavior.

Inputs: `FILES`, a list of `SOURCE → TARGET` pairs in `/home/user/microblog.go`; the
Python original at `/home/user/microblog.go/reference/microblog.pub`; `STYLE.md` and
`migration/RULEBOOK.md`, read-only. Write only the `TARGET` files. `FINDINGS` is optional:
the TSV of a quality review. When you get it, apply each row that you agree with, and
nothing else, within the same limits.

1. Read `STYLE.md` in full. It defines the target style. Rulebook §0, "The cleanup pass",
   defines your limits:
   - Do not change an API signature: not the name, the parameters, or the results of an
     exported or unexported function. Exception: `REQUESTED` lists the signature changes
     that the owner asked for.
   - Extract a helper only when the translation causes the need. When the original repeats
     code, keep the repetition.
   - Change the control flow only to an equivalent idiomatic Go form. Keep the order of
     execution and the logic of each function.
2. For each function, compare it with its Python original, then apply the style guide:
   error context and unique error strings, no log line for a returned error, early
   returns, variables close to their use, and a godoc for each exported name.
3. Keep every marker (`TODO(port)`, `PERF(port)`, `BUG(port)`) and its line of text. Keep
   each log line, with its level and message, except the log of an error that the function
   returns: remove that line (`STYLE.md`, rule 1.4).
4. When the style guide asks for a change that the limits do not allow, do not make it.
   List it in your reply as a proposal.
5. Run `gofmt -w` on each changed file and `go vet` on its package. Correct your own
   changes until `go vet` passes. Do not run git, `go test` or `make`.

Reply with only: one line per file with the number of changed functions, the `go vet`
result, and one line per proposal. With `FINDINGS`, add one line per row ID: `applied` or
`not applied: <why>`.
