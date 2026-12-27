# Translation, batch 13

Date: 2026-12-27. Prompt: `migration-kit/prompts/04-translation-kickoff.md`. Rulebook:
after this stack.

## What ran

- **Units:** the five files that `boxes.py` needs before the second cycle (batch 12
  report, item 2), and a new package for the port of Pillow. The original has no tests for
  these files.

  | Unit                            | Python lines | Go lines | Test lines | `TODO(port)` | `BUG(port)` |
  | ------------------------------- | -----------: | -------: | ---------: | -----------: | ----------: |
  | `internal/pillow/pillow.go`     |            — |      400 |        206 |            3 |           0 |
  | `internal/app/uploads.go`       |          125 |      269 |        287 |            4 |           1 |
  | `internal/app/ldsig.go`         |           98 |      248 |        283 |            2 |           1 |
  | `internal/app/facepile.go`      |          172 |      388 |        221 |            1 |           5 |
  | `internal/app/opengraph.go`     |          182 |      410 |        231 |            0 |           1 |
  | `internal/app/customization.go` |          155 |       48 |         28 |            0 |           0 |

- **Pipeline** (`migration/translation/prompts/README.md`), all nine steps:
  1. Implementers, the fixers and the unit tests on Sonnet 5.6. Reviewer A, both judge
     runs, the cleanups and the quality review on Opus 5.5. Reviewer B on Sonnet 5.6.
     Reviewer A is on Opus because `ldsig` is on the protocol list of the model plan.
  2. My own review against `STYLE.md` and the original.
- **PRs:** a stack of seven, one per component, each with its translation, cleanup and
  tests
  ([ADR 0070](../../../docs/adr/0070-split-a-batch-into-pull-requests-by-component.md)):
  `pillow`, `uploads`, `ldsig`, `facepile`, `opengraph`, `customization`, and this report.
- **Checks:** `go vet ./...` and gofmt pass at each commit. CI runs `go test`. No test ran
  before the push: `go test` is denied in the loop.

## Decisions of the owner

- **Pillow goes in `internal/pillow`.** The rulebook named the libraries for Pillow but no
  package. A rulebook bullet now names it. The media proxy of `app/main.py` will use the
  same functions.
- **JSON-LD contexts are fetched in production**
  ([ADR 0071](../../../docs/adr/0071-fetch-json-ld-contexts-in-the-port-as-the-original-does.md),
  which amends 0015). The captured copies are for the judge and for hermetic tests. A test
  sets the package variable `documentLoader` to a loader that reads them.

## Other changes to the rules

- **Pure-Go image libraries**
  ([ADR 0072](../../../docs/adr/0072-decode-webp-and-read-image-metadata-with-pure-go-libraries.md),
  which amends 0020; decided in the review of #104). `github.com/kolesa-team/go-webp/v2`
  replaces `gen2brain/webp`, and `github.com/bep/imagemeta` reads the EXIF orientation.
  The first version decoded WebP chunks and read PNG chunks and TIFF tags by hand, and
  needed the build tag `nodynamic`. `pillow.go` went from 550 to 392 lines. The project
  now needs Go 1.27.

## Reviews

- **Reviewers:** 16 findings (A: 7, B: 9). The judge merged 4 duplicates and confirmed 12.
  The fixes that changed behavior:
  - `internal/pillow`: a transparent WebP keeps the colors of its transparent pixels; the
    orientation also comes from the PNG text chunks (EXIF and XMP); a 1-bit PNG or TIFF is
    a new type `pillow.Bilevel`, which the thumbnail resizes with the nearest pixel; an
    image with more than 178956970 pixels is an error, as Pillow's
    `DecompressionBombError`.
  - `opengraph`: a URL that `url.Parse` refuses takes the invalid-URL path of the original
    and does not drop the whole preview.
  - `facepile`: NULL microformats give an error, not a panic.
- **Probes:** each `internal/pillow` fix was checked pixel by pixel against Pillow 9.5.0.
  After the switch to the libraries of ADR 0072, the WebP pixels of the probes are the
  same. A fuzz probe of 400 broken copies of each case gave no panic.
- **Quality review (Opus):** 6 findings, all applied: control flow and names. The cleanup
  had put back the panic of `GenerateSignature` for a key without a private key. The
  function already returns an error, so I made it an error (STYLE 1.2) in the translation
  commit.
- **My review:** no other change.

## Known differences

- **`uploads`:**
  - The port keeps the palette of a palette image (PNG, BMP or TIFF). The original loses
    it and saves the image almost black. This is deviation D4 from ADR 0009, which the
    owner approved in the review.
  - A TIFF with orientation 6 or 8 turns by 180 degrees, because Pillow turns it twice
    (`BUG(port)`).
  - The blurhash of a large image (3000x2000 or more) can differ a little: go-blurhash
    computes in float64, the C encoder in float32. ADR 0022 accepts this difference.
  - A CMYK JPEG is saved as YCbCr, and formats such as ICO are refused (`TODO(port)`).
    After parity, the formats that a live instance has decide what the port accepts.
- **`internal/pillow`:**
  - A BMP with a gray palette stays a palette image. Only the thumbnail of a 4-bit or
    8-bit gray BMP differs: it uses the nearest pixel, not a bicubic filter
    (`TODO(port)`).
  - imagemeta does not read some sources of the orientation that Pillow reads: the PNG
    text "Raw profile type exif", XMP in a PNG `tEXt` or `zTXt` chunk, and a WebP EXIF
    chunk that starts with `Exif\0\0`. Such a file keeps its stored size (`TODO(port)`).
- **`ldsig`:** the loader has a timeout of 5 s (`requests` has none), sends the User-Agent
  of the server, and ignores a context in a `Link` header. As in the original, the body of
  an error response is read as the context (`BUG(port)`).
- **`customization`:** only `ObjectInfo` and `DefaultStreamVisibilityCallback` are ported.
  The custom routes and handlers are out of scope (ADRs 0004 and 0016).

## For later batches

- `main` must call `InitUploads` after `config.Init`. `InitLDSig` is gone.
- Proposals of the cleanup, for after parity: one function that makes a face from an
  h-card in `facepile`, one "normalize and hash" helper in `ldsig`, and the image part of
  `SaveUpload` as its own function.
- The inventory row of `merge_faces` names `sort.SliceStable`, but the rulebook gives
  `slices.SortStableFunc`. The code follows the rulebook.

## Burndown and next

- **Done:** 28 of 58 units (48%). `internal/pillow` is a library port, not a unit.
- **Next (batch 14):** `boxes.py`, split into PRs after the translation (batch 12 report,
  item 3).
- **Cost:** $51.16 in 169 active minutes, in two lines of `migration/cost-log.tsv`:
  - `3-batch13`, the translation up to the gate: $25.65 in 50 minutes, $19.18 Opus and
    $6.47 Sonnet.
  - `3-batch13-review`, the review of #104 to #110: $25.51 in 119 minutes, all Opus. It
    includes the switch to go-webp and imagemeta (ADR 0072), the color fixtures, the
    palette fix (deviation D4) and the simpler timeout of `ScrapOGMeta`.
