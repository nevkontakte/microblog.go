# 50. Keep the Go style guide in STYLE.md

Date: 2026-12-19

## Status

Accepted

## Context

The owner gave style rules in reviews: error context, unique error strings, test messages,
tables of tests, and more. The sessions wrote these rules into `migration/RULEBOOK.md`,
§0, among the translation rules.

The rulebook is long, and its purpose is the translation. An agent reads the style rules
there as rules for translated files only, and weighs them against the fidelity rules next
to them. In batch 4, agents and the orchestrator applied the style rules inconsistently,
and a rule that the owner gave in a review was not recorded at all.

## Decision

1. The Go style guide is the file `STYLE.md` at the root of the repository. The name says
   that the file holds only style rules. `CLAUDE.md` imports it, so each session loads it.
2. It applies to all Go code: translations, tests, tools and fixes.
3. Rulebook §0 keeps only the rules that decide how Python becomes Go. It refers to
   `STYLE.md` for style.
4. When the owner gives a style rule in a review, the session adds it to `STYLE.md` in the
   PR that applies it.
5. The prompts of the agents tell them to read `STYLE.md`, because a subagent can get a
   prompt without the project instructions.

## Consequences

- The style rules are in one short file that is always in context.
- A style rule changes without a rulebook amendment. An amendment of `STYLE.md` still goes
  through a PR, and it applies from the next batch.
- The rulebook is shorter, and its §0 is about the translation only.
