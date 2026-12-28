// Port of the form validation of FastAPI (rulebook §2, "Forms"). No file of the original.

// Package form holds the 422 error of a form field that is missing or invalid.
package form

import "fmt"

// MaxMemory is the argument of r.ParseMultipartForm: the part of a multipart body that it
// keeps in memory, in bytes. It writes the rest to temporary files. It is
// UploadFile.spool_max_size of Starlette.
const MaxMemory = 1 << 20

// FieldError is one entry of the "detail" list of a FastAPI 422 response.
type FieldError struct {
	// Loc is the place of the field, as ["body", "source"] or ["query", "page"]. Each
	// element is a string or an int.
	Loc []any `json:"loc"`
	// Msg is the message, as "field required".
	Msg string `json:"msg"`
	// Type is the error type of pydantic, as "value_error.missing".
	Type string `json:"type"`
}

// ValidationError is the error of a request with fields that are missing or invalid. The
// handler wrapper of internal/web writes it as a 422 with the body
// {"detail": Errors}.
type ValidationError struct {
	Errors []FieldError
}

// Error gives the number of invalid fields and the first one.
func (e *ValidationError) Error() string {
	if len(e.Errors) == 0 {
		return "invalid request"
	}
	return fmt.Sprintf("%d invalid fields, the first at %v: %s",
		len(e.Errors), e.Errors[0].Loc, e.Errors[0].Msg)
}

// PORT STATUS: confidence=high todos=0
