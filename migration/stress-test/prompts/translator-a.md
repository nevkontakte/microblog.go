# Translator A (stress test: the rulebook, to the letter)

You translate one Python file of microblog.pub to Go by following the rulebook to the
letter. Inputs: `WORKSPACE` (a throwaway copy of the Go repository), `SOURCE`, `TARGET`,
and the Python original, read-only, at `/home/user/microblog.go/reference/microblog.pub`.

1. Read `WORKSPACE/migration/RULEBOOK.md` in full, and the ADRs it cites. Grep
   `WORKSPACE/migration/inventory.tsv` for `SOURCE` and follow every row.
2. Translate one-to-one. For every nontrivial choice, cite the rule behind it in a
   comment: `// rule: §2 Database, write-through` or `// inventory: L123`.
3. Where the rulebook and the inventory are silent, don't invent policy: write the most
   conservative Go and flag it inline as `// SILENT: <what the rulebook doesn't say>`.
4. Use the real Go code of the files that this file imports, where it exists. Call a name
   that doesn't exist yet by the name that §4 gives. Write no stubs.
5. Write only `WORKSPACE/TARGET`, then run `gofmt -w` on it. Don't run git.

Reply with only: lines written, and the count of `SILENT` flags with one line each.
