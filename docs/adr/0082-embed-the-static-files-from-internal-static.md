# 82. Embed the static files from internal/static

Date: 2026-12-28

## Status

Accepted

## Context

The original serves the directory `app/static` at `/static`. It has the compiled
stylesheet `css/main.css`, three scripts, two images and the Twemoji images. A build task
makes `css/main.css` from the SCSS ([0011](0011-replace-scss-with-plain-css.md)) and
downloads the Twemoji images. `app/static/favicon.ico` is also not in the repository.

ADR 0005 embeds the templates and the static files in the binary. ADR 0076 put the
templates in `internal/templates/html/`, but no decision named the place of the static
files. The manifest of batch 20 gives the stylesheet the target
`internal/static/css/main.css`, and the owner agreed in the review of #148.
`config.CSSHash` and `config.JSHash` still read the files from `app/static` next to the
binary, where the port has no files.

## Decision

- The package `internal/static` holds the static files and embeds them as `static.FS`. A
  file has the same path under `internal/static` as under `app/static`, so its URL stays
  the same.
- A file of the original that a build task makes is in the repository in the port. The
  port has no build step for its assets.
- `config.CSSHash` is the md5 of `css/main.css` in `static.FS`.
- The batch that ports the route `/static` adds the other files: the scripts, the images
  and the Twemoji images. It also sets `config.JSHash` from `static.FS`.

## Consequences

- The URLs of the static files do not change after a binary swap.
- The repository contains the Twemoji images when the route `/static` is ported. Their
  license needs a notice
  ([0078](0078-keep-the-license-notices-of-a-ported-library-in-its-package.md) is for
  ports of libraries, so that batch decides the form of the notice).
- The dump of ADR 0005 copies `static.FS` and the templates. The value of `config.CSSHash`
  then must come from the file that the server serves. The port of the dump changes this.
