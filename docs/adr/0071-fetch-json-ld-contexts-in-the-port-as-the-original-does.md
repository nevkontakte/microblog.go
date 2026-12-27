# 71. Fetch JSON-LD contexts in the port as the original does

Date: 2026-12-27

## Status

Accepted

Amends [0015](0015-use-json-gold-for-ld-signatures.md)

## Context

[ADR 0015](0015-use-json-gold-for-ld-signatures.md) chose json-gold for LD signatures, in
the judge and later in the port. Its decision also says that json-gold never fetches
contexts from the web, and loads the captured copies in `internal/judge/testdata/jsonld`.
The purpose of the captured copies is to make the tests of the judge hermetic: each run
computes the signatures from the same bytes, without the network.

The original (`app/ldsig.py`) fetches each context of a document from the web, with PyLD's
`requests` loader, at each normalization and without a cache. It changes one URL,
`https://w3id.org/identity/v1`, to a copy on `raw.githubusercontent.com`, and it asks for
`application/ld+json`.

A port that only reads captured copies cannot verify a forwarded activity whose context is
not one of the four copies. For example, Pleroma and Akkoma name a context on each
instance, `…/schemas/litepub-0.1.jsonld`. The original fetches it and can verify the
activity.

## Decision

1. The rule of ADR 0015 that json-gold never fetches contexts applies to the judge and to
   the tests only.
2. In production, the port loads JSON-LD contexts as the original does: it fetches each
   context from the web, through `internal/httpclient`, with the header
   `Accept: application/ld+json`, without a cache, and with the same change of the URL of
   `https://w3id.org/identity/v1`.
3. A test of the port can give `internal/app` a loader that reads the captured copies, so
   that the test stays hermetic.

## Consequences

- The port verifies and makes LD signatures for the same documents as the original.
- Each verification and each signature fetches its contexts, as in the original. A context
  host that is down makes the verification fail, as in the original.
- The document loader is global state, as `set_document_loader` in the original. It gets a
  `TODO(port)` marker for a change after parity, for example a cache.
