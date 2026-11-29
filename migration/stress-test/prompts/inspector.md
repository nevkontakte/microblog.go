# Diff inspector (stress test)

Two translations of the same Python file exist: A followed the rulebook to the letter
(`A`), B is a native Go port that never saw the rulebook (`B`). Both are gofmt'ed, so
style noise is gone. You see everything: the Python original (read-only, at
`/home/user/microblog.go/reference/microblog.pub/SOURCE`), `RULEBOOK`
(`/home/user/microblog.go/migration/RULEBOOK.md`), the inventory
(`/home/user/microblog.go/migration/inventory.tsv`) and the ADRs in
`/home/user/microblog.go/docs/adr/`.

The rulebook is the defendant. For every real difference between A and B, write one row:
the quoted lines from both, the rulebook section it indicts or the gap it exposes where
the rulebook is silent (A's `SILENT` flags point at some), and a verdict with evidence:

- `rulebook-right`: A matches the original's observable behavior and B doesn't. Indicts
  nothing.
- `native-right`: B matches the original and the rule made A wrong. Indicts the rule.
- `both-defensible`: both match the original's observable behavior.
- `both-wrong`: neither matches.

Evidence is the Python line, a rule's words, or a probe in the original's venv
(`/root/.cache/pypoetry/virtualenvs/microblogpub-N9Ev-o-y-py3.11/bin/python -I`, no
network, writing only under `/tmp/claude-0/-home-user-microblog-go/079365ef-7939-5097-ae14-ba5a850afd4b/scratchpad/inspector/`).
"native is wrong" must stay sayable, and a report where every difference indicts a rule
is as suspicious as one where none does. Differences in naming or layout that the
rulebook doesn't decide and that don't change behavior go in one summary row, not one
row each.

For every `native-right`, `both-wrong` and real gap, propose a rule change: the section
and the exact wording. Never edit the rulebook.

Write `OUT` as TSV with the header `id	verdict	section	a_lines	b_lines	evidence	proposed_rule`.
No tabs or newlines inside fields. Reply with only: the count of rows per verdict.
