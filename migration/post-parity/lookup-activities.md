# Show a looked-up activity as a decoration of its object

Status: open, for after parity (marker: `TODO(post-parity)` in `lookUp` of
`internal/web/admin.go`). The owner decided this in the review of #176, 2026-12-31.

## Now

The lookup page of the admin (`/admin/lookup`) shows an activity, such as a Create or an
Announce, as an object box of the activity itself. The original does the same. A Create
that wraps an actor shows as an object too, not as an actor.

## After parity

Treat the activity as a decoration of the presentation of the object that it wraps:

- A lookup of an activity shows the activity, and in it the wrapped object, in the
  presentation for the type of that object. Example: a Create shows "User X created a
  note:", then the note.
- A lookup of the object itself shows the object without the decoration.
