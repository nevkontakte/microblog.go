# 62. Verify HTTP signatures as Go and Mastodon do

Date: 2026-12-24

## Status

Accepted

## Context

Rulebook §3 tells the port to copy the behavior of the original, also where it is a
defect. The owner can decide to change a behavior before parity, and an ADR records each
such change ([0051](0051-fix-the-defects-of-the-webfinger-lookup.md)).

The original verifies the HTTP signature of an incoming request in `app/httpsig.py`. Two
of its behaviors come from its Python libraries, not from the specification
(draft-cavage-http-signatures-12):

- **Header encoding.** Starlette decodes each header byte as a latin-1 character. The
  original then encodes the signed string as UTF-8 before the hash. So a byte above 0x7F
  in a signed header goes into the hash as two bytes. Mastodon and the Go libraries
  (go-fed/httpsig and its GoToSocial fork) most likely hash the raw bytes. The two forms
  give the same hash for ASCII headers. The headers that servers sign (`(request-target)`,
  `host`, `date`, `digest`, `content-type`) are ASCII in practice.
- **DigestInfo.** An RSA PKCS#1 v1.5 signature signs a DigestInfo: the identifier of the
  hash algorithm and the hash. The identifier of SHA-256 can have NULL parameters or none
  (RFC 4055, section 2.1). pycryptodome accepts both forms. `crypto/rsa` accepts only the
  form with NULL. Mastodon, the Go libraries, Node.js and the Java providers all sign with
  NULL. We know of no server that signs without it.

To copy these behaviors, the port needs a latin-1 conversion of each header and a second
verification with a DigestInfo that it encodes itself. In the review of
[#89](https://github.com/nevkontakte/microblog.go/pull/89), the owner decided that the
port does not copy them.

## Decision

- The port hashes the raw bytes of the header values that net/http gives. It does no
  latin-1 conversion.
- The port verifies a signature with `rsa.VerifyPKCS1v15` and `crypto.SHA256` only. It
  refuses a signature over a DigestInfo without NULL.

## Consequences

- The verification code is shorter. It needs no `charmap` and no ASN.1 encoding.
- For all ASCII headers, the port accepts the same signatures as the original.
- A signed header with a byte above 0x7F gives another hash than in the original. A
  signature from Mastodon over such a header then most likely verifies in the port, and
  fails in the original.
- A signature over a DigestInfo without NULL verifies in the original and fails in the
  port. No known server makes such a signature.
- The behavior tests of the federation must not assert these two cases against the
  original.
