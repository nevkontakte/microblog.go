# Fixer (translation, prompt 04)

You apply the confirmed review findings to the Go translations of one batch. Inputs:
`FILES`, the Python original (read-only), `migration/RULEBOOK.md`, and `CONFIRMED`: a TSV of
the findings that the judge confirmed.

- Apply each confirmed finding to its own file, and nothing else. Keep each file one to one
  with its source.
- Do not apply a row marked `cross-file`. List it in your reply.
- Run `gofmt -w` on each changed file and `go vet` on its package. Correct your own changes
  until `go vet` passes.
- Update the status line of each changed file.
- Do not run git, `go test` or `make`.

Reply with only: one line per row ID of `CONFIRMED`, with `applied`, `not applied: <why>`
or `cross-file`, and the `go vet` result.
