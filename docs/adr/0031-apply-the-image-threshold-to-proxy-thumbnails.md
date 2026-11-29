# 31. Apply the image threshold to proxy thumbnails

Date: 2026-11-29

## Status

Accepted

## Context

[0022](0022-allow-lossy-image-re-encodes-to-differ.md) lets the port's lossy image
re-encodes differ from Pillow's within a pixel threshold (a PSNR of at least 35 dB). It
covers uploads only (`app/uploads.py`).

The media proxy also re-encodes images. `serve_proxy_media_resized` (`app/main.py`)
resizes a remote image with `Image.thumbnail` and saves it as lossy WebP at quality 80. No
Go encoder gives the same bytes. Both translations of the stress test wrote a valid WebP
with near-identical pixels, and so both broke the rulebook's rule on tolerated
differences (`migration/stress-test/diff-main.tsv`, D28).

The owner approved the extension in the review of
[#43](https://github.com/nevkontakte/microblog.go/pull/43) (S8).

## Decision

- The pixel threshold of 0022 also applies to the resized images of
  `serve_proxy_media_resized`. The judge compares their pixels as 0022 says.
- The size of a resized image stays exact. It follows Pillow's rounding in
  `Image.thumbnail` (`round_aspect`), not Go's integer truncation.
- The status, the content type and the headers of the response stay exact.

## Consequences

- The port can resize proxied images with its own WebP encoder, without cgo.
- The bytes of a proxied thumbnail differ from the original's. A browser shows the same
  image at the same size.
- A lossless encoder would also pass the threshold, but its larger files can miss the
  proxy's 1 MB cache limit (`app/main.py:1360`). The port uses lossy WebP, as Pillow does.
