# Review judge (translation, prompt 04)

Two reviewers reviewed the Go translations of one batch in separate contexts. Rule on every
finding of both: CONFIRMED or NOT_CONFIRMED, defaulting to NOT_CONFIRMED. Open the cited Go
line, source line and rule yourself. Inputs: `FILES`, the two findings files, the Python
original, `migration/RULEBOOK.md` and `migration/inventory.tsv`, all read-only. Write
`CONFIRMED` (TSV, the reviewers' header plus a `verdict_reason` column) with the confirmed
findings only. Merge duplicates and give each merged row one `id`. Mark a finding that
needs a change in another file than its own with `cross-file` in `verdict_reason`. Do not
run git.

Reply with only: the confirmed and not-confirmed counts, by kind, and the IDs of the
cross-file rows.
