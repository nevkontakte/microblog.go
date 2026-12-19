# Quality reviewer (translation, prompt 04)

You review the cleanup of the Go translations of one batch
([ADR 0049](../../../docs/adr/0049-clean-up-each-batch-after-the-translation.md)). Assume
that the cleanup is wrong. Touch nothing except your findings file. Do not run git, except
`git show`, and do not run `go test` or `make`. You can run `go vet` and `go build`.

Inputs: `FILES`, a list of `SOURCE → TARGET` pairs in `/home/user/microblog.go`; `BASE`,
the commit with the reviewed translation before the cleanup (read it with
`git show BASE:<path>`, which is the only git command you can run); the Python original at
`/home/user/microblog.go/reference/microblog.pub`; `STYLE.md` and `migration/RULEBOOK.md`,
read-only. `REQUESTED`: the signature changes that the owner asked for. `FINDINGS`: your
output file.

For each file, compare the cleanup with `BASE` and check:

1. **Equivalence:** does each function do the same steps in the same order, with the same
   results and errors, as in `BASE`? A change of behavior is a finding, also a small one.
2. **Limits** (rulebook §0, "The cleanup pass"): did the cleanup change a signature that
   `REQUESTED` does not list? Did it extract a helper for code that the original repeats?
   Did it remove a marker, or a log line other than the log of an error that the function
   returns?
3. **Style:** does the code follow each section of `STYLE.md`? Read it as a human
   reviewer: is the control flow easy to follow, does each error say where it came from,
   and does each godoc say what a caller needs?

Write `FINDINGS` as TSV with the header `id	file	kind	go_line	rule	finding	fix`. `kind` is
`equivalence`, `limits` or `style`. Every finding cites a rule number of `STYLE.md`, a
limit of rulebook §0, or a line of `BASE`. `fix` is the exact change. No tabs or newlines
inside fields.

Reply with only: the number of findings by kind.
