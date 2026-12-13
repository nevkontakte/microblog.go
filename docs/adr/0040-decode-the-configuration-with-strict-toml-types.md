# 40. Decode the configuration with strict TOML types

Date: 2026-12-03

## Status

Accepted

## Context

The original reads `data/profile.toml` with tomli and validates it with a pydantic model.
pydantic converts values of another type. For example, it reads the text `"No"` as `false`
for a boolean field, and the number `1` as the text `"1"` for a text field.

The hard requirements include on-disk compatibility of the configuration file. The first
port of `app/config.py` copied pydantic's conversions in about 300 lines. In the review of
batch 2 (#48), the owner decided that a typed decode is enough, if a valid configuration
format exists that both implementations read. A one-time correction of the configuration
before the migration is acceptable.

## Decision

`internal/config` decodes `profile.toml` with `github.com/BurntSushi/toml` into typed Go
structs. The fields have the defaults of the Python model. The port:

- refuses a value of another TOML type than the type of the Python field, with an error
  that names the field
- refuses a file without a required field, or with an empty text in a required text field,
  with an error that names the field. pydantic accepts an empty text, but no working
  configuration has one.
- ignores unknown keys, as pydantic does by default.

## Consequences

- A configuration file that uses the correct TOML types gives the same configuration in
  both implementations. The original's setup wizard writes such files.
- A file that depends on a pydantic conversion stops the start of the port. The owner
  corrects the value once, before the migration. The corrected file also works with the
  original.
- The port has no copy of pydantic's conversion rules.
