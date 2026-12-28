# 78. Keep the license notices of a ported library in its package

Date: 2026-12-28

## Status

Accepted

## Context

The repository is licensed under AGPL-3.0 ([0008](0008-license-under-agpl-3.0.md)). Some
of its code is not a translation of microblog.pub, but of a Python library that
microblog.pub uses: html2text, emoji, humanize, bleach, cachetools, Pygments, FastAPI,
Starlette and mf2py. These libraries have their own licenses:

- MIT, BSD, the Unicode License v3, Apache-2.0 and PSF-2.0 are permissive. Code under
  these licenses can become part of an AGPL-3.0 work. Each license requires that a copy of
  the code, or of a substantial part of it, keeps the copyright notice and the license
  text. Apache-2.0 and PSF-2.0 also require a statement that we changed the code.
- html2text is licensed under GPL-3.0. A work based on GPL-3.0 code must be licensed under
  GPL-3.0 as a whole (GPL-3.0 §5(c)). Section 13 of GPL-3.0 and of AGPL-3.0 lets one
  program combine GPL-3.0 code and AGPL-3.0 code. Each part keeps its license.

In the review of #137, the owner decided these points. The ports are parts of this
project, licensed under AGPL-3.0 where the license of the original allows it. The
repository acknowledges the origin of each port to the extent that its license requires.
The notice of a port is in the directory of its package. The owner can rewrite a port in
any way, so a notice must not need an update when the code changes.

## Decision

- Each port of a library is its own Go package under `internal/`. The package has the name
  of the library where possible, such as `internal/html2text`. Code of the application
  does not contain a port.
- The directory of the package has a plain-text file `NOTICE`, in this order:
  1. The license of the package. This is AGPL-3.0, the license of the repository, when the
     license of the original allows it.
  2. The name and the version of the original, and its copyright holders or authors.
  3. This fixed statement: "Translated into Go in 2026 and changed since then. The history
     of this repository records each change." It meets the requirements of Apache-2.0
     §4(b), PSF-2.0 §3 and GPL-3.0 §5(a). No log of changes is necessary.
  4. The license text of the original, which is an attribution. It does not give the
     package that license.
- A port of a GPL-3.0 library is licensed under GPL-3.0: `internal/html2text`. Its
  directory also has the GPL-3.0 text in a file `LICENSE`, and each Go file starts with
  `// SPDX-License-Identifier: GPL-3.0-only`.
- When no code of the original stays in a package, its notice can go.

## Consequences

- A reader finds the origin and the license of a port next to its code.
- The owner can change or rewrite a port without an update to its notice.
- `internal/html2text` stays under GPL-3.0. To make it AGPL-3.0, it must be written again
  without the code of html2text.
- A release of a binary must include the `NOTICE` files and the `LICENSE` of
  `internal/html2text`. The BSD license of emoji requires this for a binary.
- The ports that are on `main` before this record get their own packages and notices in a
  separate PR.
- This record is not legal advice.
