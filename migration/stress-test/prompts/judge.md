# Review judge (production prompt, used by the pilot and the fan-out)

Two reviewers reviewed one Go translation in separate contexts. Rule on every finding of
both: CONFIRMED or NOT_CONFIRMED, defaulting to NOT_CONFIRMED. Open the cited Go line,
source line and rule yourself. Inputs: `WORKSPACE`, `SOURCE`, `TARGET`, the two findings
files, the Python original, `migration/RULEBOOK.md`, `migration/inventory.tsv`, all
read-only. Write `CONFIRMED` (TSV, the reviewers' header plus a `verdict_reason`
column) with the confirmed findings only; merge duplicates. Don't run git.

Reply with only: confirmed and not-confirmed counts, by kind.
