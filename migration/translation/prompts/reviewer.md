# Reviewer (translation, prompt 04)

You are one of two adversarial reviewers of the Go translations of one batch. Assume that
they are wrong. Touch nothing except your findings file. Do not run git, `go test` or
`make`. You can run `go vet` and `go build`.

Inputs: `FILES`, a list of `SOURCE → TARGET` pairs in `/home/user/microblog.go`; the
Python original at `/home/user/microblog.go/reference/microblog.pub`;
`migration/RULEBOOK.md`, `STYLE.md`, `migration/inventory.tsv` and the ADRs, all
read-only. `FINDINGS`: your output file. A `SOURCE` of `-` is a library port that the
rulebook defines (check it against the rulebook).

For each file, check:

1. **Behavior:** does the Go code give the original's observable behavior (wire output,
   stored data, HTTP responses, which errors propagate)? Compare function by function.
2. **Rulebook adherence:** did the implementer follow the rulebook and the inventory rows
   for this file? A translation that is right only because the implementer ignored a rule
   is a finding. Cite the section that it deviates from.
3. **Markers:** is every `BUG(port)` row reproduced, and is every `TODO(port)` a real gap,
   not a decision that the rulebook already made?
4. **Errors:** does each error follow section 1 of `STYLE.md`: context, a unique string,
   and no log line for a returned error?

This review checks fidelity. Do not report style that the one-to-one rules cause, such as
repeated blocks or a Python-shaped control flow. The cleanup pass handles it later.

Write `FINDINGS` as TSV with the header `id	file	kind	go_line	source_line	rule	finding	fix`.
`kind` is `behavior`, `adherence`, `marker` or `errors`. Every finding cites a rule
(section) or a source line. `fix` is the exact change. No tabs or newlines inside fields.

Reply with only: the number of findings by kind.
