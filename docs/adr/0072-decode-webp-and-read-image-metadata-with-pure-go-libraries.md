# 72. Decode WebP and read image metadata with pure-Go libraries

Date: 2026-12-27

## Status

Accepted

Amends [0020](0020-adopt-the-go-dependency-set.md)

## Context

`app/uploads.py` uses Pillow to decode an upload, to find its EXIF orientation and to make
a WebP thumbnail. The port does this in `internal/pillow`.

[ADR 0020](0020-adopt-the-go-dependency-set.md) chose `github.com/gen2brain/webp` for WebP
encoding. The first version of `internal/pillow` showed three problems with it:

- Its decoder gives colors that are premultiplied by alpha, so it loses the colors of
  transparent pixels. To get the colors of Pillow, the port decoded the chunks of the file
  again, in about 150 lines.
- Unless the build has the tag `nodynamic`, it opens the executable at start and loads the
  `libwebp` of the host when there is one. Then the output depends on the host.
- It panics for some files that are not valid.

No module of ADR 0020 reads the EXIF orientation. The first version read JPEG segments,
PNG chunks and TIFF tags by hand, in about 175 lines.

Two pure-Go modules do these jobs:

- `github.com/kolesa-team/go-webp/v2` is a port of libwebp to Go, without cgo. Its decoder
  gives the same pixels as libwebp 1.6, not premultiplied. It does not decode animated
  WebP. It needs Go 1.27.
- `github.com/bep/imagemeta` reads EXIF and XMP from JPEG, TIFF, PNG and WebP. Hugo uses
  it. It needs no cgo. It does not read some sources of Pillow: the PNG text "Raw profile
  type exif", XMP in a PNG `tEXt` or `zTXt` chunk, and a WebP EXIF chunk that starts with
  `Exif\0\0`.

## Decision

1. The port decodes and encodes WebP with `github.com/kolesa-team/go-webp/v2`, in place of
   `github.com/gen2brain/webp`. Of an animated WebP, the port decodes the first frame with
   its own code, as Pillow saves the first frame.
2. The port reads the EXIF orientation with `github.com/bep/imagemeta`. The two sources
   that it does not read get a `TODO(port)` marker.
3. The project needs Go 1.27.

## Consequences

- `internal/pillow` is about 150 lines shorter. The build needs no tag, and the output
  does not depend on the host.
- The WebP thumbnails are not the bytes of libwebp. ADR 0022 allows this for lossy images.
- A file whose orientation is only in the sources of item 2 keeps its stored size. The
  original turns it. Such files are rare.
- `gen2brain/webp` and its dependency `ebitengine/purego` leave `go.mod`.
