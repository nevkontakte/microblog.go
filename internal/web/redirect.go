// Translated from app/redirect.py.

package web

import (
	"fmt"
	"net/http"

	"github.com/nevkontakte/microblog.go/internal/templates"
)

// redirect is similar to RedirectResponse, but it uses a 200 response with HTML. It
// writes the page "redirect.html", which links to url, with the header
// "Refresh: 0;url=<url>". The port does not validate url.
//
// Remote redirects on form submission endpoints need this, because our CSP policy does
// not allow a remote form submission.
// https://github.com/w3c/webappsec-csp/issues/8#issuecomment-810108984
//
// It returns the errors of the layout of the page and of its rendering.
func (s *Server) redirect(w http.ResponseWriter, r *http.Request, url string) error {
	layout, err := templates.NewLayout(r.Context(), r)
	if err != nil {
		return fmt.Errorf("make the layout of the redirect page: %w", err)
	}
	// TODO(port): Starlette encodes a header value as Latin-1, and gives a 500 for a url
	// with a character that Latin-1 does not have. Go sends the UTF-8 bytes. Must the port
	// do as Starlette does?
	err = s.Templates.RenderTemplate(w, "redirect.html", templates.RedirectPage{
		Layout: layout,
		URL:    url,
	}, http.StatusOK, map[string]string{"Refresh": "0;url=" + url})
	if err != nil {
		return fmt.Errorf("answer with the redirect page: %w", err)
	}
	return nil
}

// PORT STATUS: confidence=high todos=1
