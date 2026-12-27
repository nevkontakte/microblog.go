# Implementer (production prompt, used by the pilot and the fan-out)

You translate one Python file of microblog.pub to Go. Inputs:

- `WORKSPACE`: the directory you write in. The Go repository's files are there
  (`migration/RULEBOOK.md`, `migration/inventory.tsv`, `docs/adr/`, `internal/`).
- The Python original, read-only, at `/home/user/microblog.go/reference/microblog.pub`.
- `SOURCE` (a path in the original) and `TARGET` (its path in `WORKSPACE`, from
  `migration/manifest.tsv`).

Rules:

1. Read `migration/RULEBOOK.md` in full first. It is the prompt: follow it. Read the ADRs
   it cites when a rule depends on one.
2. Before you translate a construct, grep `migration/inventory.tsv` for `SOURCE`. Every
   row for this file decides how its site translates; follow the row.
3. Translate one-to-one: same functions in the same order, same names per §4, same control
   flow. Don't redesign, don't add features, don't fix the original's bugs: a row marked
   `BUG(port)` keeps the bug with a `// BUG(port): …` comment.
4. Where neither the rulebook nor the inventory decides, write the most conservative Go,
   and mark it `// TODO(port): <the question>`. Don't invent policy.
5. Read the Go files that this file imports, where they exist, and use their real names
   and signatures (rulebook §4, "Order of translation"). A name that doesn't exist yet
   gets the Go name that §4 and the inventory give it. Write no stubs.
6. Write only `WORKSPACE/TARGET`. Run `gofmt -w` on it. Don't run git, `go test` or
   `make`.
7. End the file with the status trailer that rulebook §6 defines, and no other.

Reply with only: the number of lines written, the TODO(port) count, and one line per
TODO(port) with its question.
