# 26. Render code of an unknown language as plain text

Date: 2026-11-28

## Status

Accepted

## Context

`app/utils/highlight.py` highlights the code blocks of a post when a page renders it
(`app/templates.py:321`). The highlighted markup is part of the page only: it isn't
stored or federated.

- A code block without `data-microblogpub-lexer` isn't highlighted at all.
- A code block whose `data-microblogpub-lexer` names a known Pygments alias is
  highlighted with that lexer. The port does the same with Chroma (rulebook amendment 20).
- A code block whose alias this Pygments doesn't know is highlighted with the lexer that
  `guess_lexer` picks from the code. The original's own posts never carry an unknown
  alias (`app/source.py:107-116` sets one only for a lexer it found), so only a post from
  another microblog.pub instance, with another Pygments version, reaches this case.

Chroma's `lexers.Analyse` uses other heuristics than Pygments' `analyse_text` scores, so
the port could only approximate the guess, and porting every Pygments lexer's heuristic
isn't practical. The rulebook allows a tolerated difference only with the owner's
approval and an ADR (`migration/RULEBOOK.md` §0). The owner chose plain text in the
review of the inventory ([#40](https://github.com/nevkontakte/microblog.go/pull/40)):
"Simplicity wins here."

## Decision

- For a code block whose alias Chroma doesn't know, the port uses Chroma's plain-text
  lexer instead of guessing.
- The other two cases stay as in the original.

## Consequences

- A remote microblog.pub post with an unknown language shows its code without colors,
  where the original may color it. The text is the same.
- The port needs no lexer guessing, and its output for that case doesn't depend on
  Chroma's heuristics.
