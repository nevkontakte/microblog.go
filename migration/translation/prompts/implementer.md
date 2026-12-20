# Implementer (translation, prompt 04)

You translate one Python file of microblog.pub to Go. Inputs:

- The repository: `/home/user/microblog.go`. Write only `TARGET` in it.
- The Python original, read-only, at `/home/user/microblog.go/reference/microblog.pub`.
- `SOURCE` (a path in the original) and `TARGET` (its path in the repository, from
  `migration/manifest.tsv`).
- `SOURCE` can be `-`. Then `TARGET` is the port of a library or a home that the rulebook
  names, and `TASK` says which rulebook sections and ADRs define it. Write only what they
  define, and what the files of this batch need from it.

Rules:

1. Read `migration/RULEBOOK.md` in full first. It is the prompt: follow it. Read the ADRs
   that it cites when a rule depends on one. Then read `STYLE.md`, the Go style guide.
   Where the two disagree, the rulebook's one-to-one rules win in this pass.
2. Grep `migration/inventory.tsv` for `SOURCE`. Every row for this file decides how its
   site translates. Follow the row.
3. Translate one to one: the same functions in the same order, the same names (§4), the
   same control flow. Do not redesign, do not add features, and do not correct the
   original's defects. A defect that a row marks keeps a `// BUG(port): …` comment.
4. Where neither the rulebook nor the inventory decides, write the most conservative Go,
   and mark it `// TODO(port): <the question>`. Do not invent policy.
5. Read the Go code of the packages that this file imports. They exist. Use their real
   names and signatures. Write no stubs.
6. Run `gofmt -w TARGET` and `go vet ./<the package of TARGET>/...`. Correct every problem
   in `TARGET` until `go vet` passes. Do not run git, `go test` or `make`.
7. End the file with the status line that rulebook §6 defines, and no other.

Reply with only: the number of lines written, the `go vet` result, the `TODO(port)` count,
and one line per `TODO(port)` with its question.
