// Port of the form validation of FastAPI and of the file cleanup of Starlette (rulebook §2,
// "Forms"). No file of the original.

// Package form holds the 422 error of a form field that is missing or invalid, and the
// middleware that removes the temporary files of a multipart form.
package form

import (
	"fmt"
	"log/slog"
	"net/http"
)

// MaxMemory is the argument of r.ParseMultipartForm: the part of a multipart body that it
// keeps in memory, in bytes. It writes the rest to temporary files. It is
// UploadFile.spool_max_size of Starlette.
const MaxMemory = 1 << 20

// RemoveFiles returns a handler that calls next, then removes the temporary files of the
// multipart form that next parsed with r.ParseMultipartForm. Starlette removes them when
// it closes the request.
//
// net/http removes these files only for the request that it gave to the server's handler.
// A middleware that passes a copy of the request to its next handler (r.WithContext), such
// as database.SessionMiddleware, hides the form of the copy from net/http. So wrap each
// route in RemoveFiles inside all such middlewares, where next gets the same request.
func RemoveFiles(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if r.MultipartForm == nil {
				return
			}
			if err := r.MultipartForm.RemoveAll(); err != nil {
				// The response is already decided, so the error can only be logged.
				slog.ErrorContext(
					r.Context(), "remove the temporary files of a multipart form", "err", err)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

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
