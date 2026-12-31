// Translated from app/main.py.

// Package web serves the HTTP routes of the application. It is the port of the FastAPI
// app of app/main.py and of the routers of app/admin.py, app/indieauth.py,
// app/micropub.py and app/webmentions.py.
package web

import (
	"net/http"

	"github.com/nevkontakte/microblog.go/internal/templates"
)

// Server serves the routes. Each FastAPI route of the original is a method of Server with
// the type handlerFunc (rulebook §2, "HTTP").
//
// TODO(port): declaration. The port of app/main.py adds the other fields (ADR 0083).
type Server struct {
	// Templates is the template set of the pages.
	Templates *templates.Templates
}

// handlerFunc is the type of a route method. It writes the response and returns nil, or it
// writes nothing and returns an error. The handler wrapper writes an
// *httperror.ServerError and a *form.ValidationError as FastAPI does. Any other error is a
// defect, and the wrapper panics with it, so the client gets a 500.
type handlerFunc func(w http.ResponseWriter, r *http.Request) error

// handle is the handler wrapper (rulebook §2, "HTTP"). It returns an http.Handler that
// runs h and writes the error that h returns.
func (s *Server) handle(h handlerFunc) http.Handler {
	panic("TODO(port): declaration")
}

// PORT STATUS: confidence=medium todos=2
