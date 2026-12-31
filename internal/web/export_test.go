// Access of the tests of package web_test to unexported names.

package web

import "net/http"

// Redirect calls s.redirect, which has no route yet.
func Redirect(s *Server, w http.ResponseWriter, r *http.Request, url string) error {
	return s.redirect(w, r, url)
}
