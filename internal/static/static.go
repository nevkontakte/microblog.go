// Package static holds the static files that the server gives at /static (ADR 0082). A file
// has the same path here as under app/static in the original.
package static

import "embed"

// FS has the static files, as "css/main.css".
//
//go:embed css
var FS embed.FS
