// Translated from FastAPI's HTTPException (no file of the original).

// Package httperror holds the error that our server sends to its client.
package httperror

import (
	"net/http"
	"strconv"
)

// ServerError is the port of FastAPI's HTTPException. The handler wrapper in
// internal/web writes it as the response.
type ServerError struct {
	Status int
	Detail string
	Header http.Header
}

// Error gives the status and the detail.
func (e *ServerError) Error() string {
	return strconv.Itoa(e.Status) + ": " + e.Detail
}

// PORT STATUS: confidence=high todos=0
