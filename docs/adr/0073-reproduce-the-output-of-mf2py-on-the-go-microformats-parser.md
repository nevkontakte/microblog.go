# 73. Reproduce the output of mf2py on the Go microformats parser

Date: 2026-12-28

## Status

Accepted

## Context

The original parses microformats2 with `mf2py` 1.1.3. Rulebook §1 replaces `mf2py` with
`willnorris.com/go/microformats`. A probe of both parsers in batch 16 found that their
output is different.

The two parsers follow different versions of the microformats2 spec, and `mf2py` adds
output that the spec does not have:

1. **Photo with an alt text.** The spec added the form `{"value": ..., "alt": ...}`
   in 2018. `mf2py` 1.1.3 gives this form only with its option `img_with_alt`, which the
   original does not set. Thus the original gets the URL as a string. `mf2py` 2.0 removed
   the option and always gives the new form. The Go library also gives the new form.
2. **`dt-*` values.** The spec normalizes a time, for example `3:04 pm` to `15:04`, only
   in the value-class pattern. The Go library does the same. `mf2py` normalizes each
   `dt-*` value that is a full date and time.
3. **`alternates`.** The spec replaced this key with `rel-urls` in 2016. `mf2py` still
   writes it. The Go library writes only `rel-urls`.
4. **Relative URLs.** The spec resolves each URL against the base URL of the page. The
   original gives `mf2py` no base URL, so `mf2py` keeps `photo.jpg` as it is. The Go
   library resolves it against an empty URL, which gives `/photo.jpg`.

The application reads these parts. The webmentions code (`app/webmentions.py`) and the
facepile read the photo as a string, and `parse_isoformat` reads the published time.
`app/lookup.py` reads `alternates`. The webmentions code also stores the parser output in
the database, in `webmention.source_microformats` (`app/models.py` line 522). So the rows
that the Python version wrote have the form of `mf2py` 1.1.3, and the port must read them
after a binary swap.

For the relative URLs, the original resolves each URL later with `make_abs`
(`app/utils/url.py`). `make_abs` puts the value in place of the whole path of the page
URL. Thus `photo.jpg` on `https://host/posts/1` becomes `https://host/photo.jpg`, and not
`https://host/posts/photo.jpg` as the spec says. `make_abs` also makes a wrong URL from
`../p.jpg` and from a protocol-relative URL such as `//cdn.example/p.jpg`, and it ignores
`<base href>`.

The other differences between the parsers, such as white space in text values and the
implied name, have no effect that the probe found in the application.

## Decision

1. `internal/microformats` has a function `Parse` that changes the output of the Go
   library to the form of `mf2py` 1.1.3 in three ways:

   - A photo with an alt text is its URL as a string.
   - Each `dt-*` value that is a full date and time is normalized as `normalize_datetime`
     of `mf2py` does it.
   - The result has the key `alternates`, as `mf2py` makes it.

   `FetchAndParse` and `lookup.Lookup` use `Parse`, and not the library directly.

2. `FetchAndParse` gives the parser the URL of the page after the redirects as the base
   URL. Thus each URL in its result is absolute, and `make_abs` keeps it as it is. This is
   a change from the original, made on purpose. `lookup.Lookup` gives no base URL, as the
   original does.

3. The port does not reproduce the other differences of the parsers. The godoc of `Parse`
   lists them.

## Consequences

- The webmentions, the facepile and the lookup get the values that they read in the
  original form. Rows that the Python version wrote and rows that the port writes have the
  same form for these parts.
- New rows have absolute URLs where the Python version wrote relative ones. The code reads
  both, because `make_abs` keeps an absolute URL and resolves a relative one as before.
- For a page in a directory, for `../` paths, for protocol-relative URLs and for pages
  with `<base href>`, the port gives the correct URL and the original a wrong one.
- The Go library does not tell which property comes from a `dt-*` class. `Parse` finds the
  names of the `dt-*` properties in the HTML. A property name that a page uses with `dt-*`
  and also with another prefix is normalized in both places. A `TODO(port)` marks this.
- `Parse` must change when the port updates the Go library, if the library changes its
  output.
- Inventory rows 535, 600, 601, 604 and 645 expect the photo as a dict. They need an
  amendment, because the photo is a string.
