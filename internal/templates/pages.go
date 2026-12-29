// The data types of the pages (ADR 0076). No file of the original: they hold the
// arguments that the routes give to render_template.

package templates

import (
	"fmt"
	"html/template"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// ErrorPage is the data of "error.html", the page of an HTTP error.
type ErrorPage struct {
	Layout

	// Title is the detail of the HTTP error, or a fixed text for the statuses 404 and 500.
	// It is the title of the document, as plain text, and the heading of the page, as HTML
	// that the page does not escape. For an expired CSRF token the detail holds HTML with
	// the value redirect_url of the request, which is not escaped (see
	// config.VerifyCSRFToken).
	Title string
}

// RedirectPage is the data of "redirect.html" and "redirect_to_remote_instance.html".
// These pages are the fallback of a redirect by the response header
// "Refresh: 0;url=<URL>", as in app/redirect.py of the original. The route must give this
// header to RenderTemplate. The link of the page is for a browser that does not follow it.
type RedirectPage struct {
	Layout

	// URL is the target of the redirect. It is not validated and can be any string. For
	// "redirect.html" it is the redirect_uri of an IndieAuth client with
	// "?code=…&state=…&iss=…" (app/indieauth.py). For "redirect_to_remote_instance.html"
	// it is a URL from the WebFinger template of a remote server.
	URL string
}

// Link returns the <a> element of the page, with URL as its href and as its text. It
// returns an error when the element cannot be rendered.
//
// The href must have the same bytes as in the original, because the client of an IndieAuth
// native app receives them. html/template would percent-encode them in an attribute of a
// template. html.Render only escapes HTML.
func (p RedirectPage) Link() (template.HTML, error) {
	// BUG(port): as in the original, a "javascript:" URL is linked. Only the
	// Content-Security-Policy of the server stops its script.
	link := &html.Node{
		Type: html.ElementNode, Data: "a", DataAtom: atom.A,
		Attr: []html.Attribute{{Key: "href", Val: p.URL}},
	}
	link.AppendChild(&html.Node{Type: html.TextNode, Data: p.URL})
	var b strings.Builder
	if err := html.Render(&b, link); err != nil {
		return "", fmt.Errorf("render the link to %q as HTML: %w", p.URL, err)
	}
	return template.HTML(b.String()), nil
}

// LoginPage is the data of "login.html", the page with the password form.
//
// The original gives the page a csrf_token of its own, a new token as the shared one. So
// the page has no field for it and writes Layout.CSRFToken.
type LoginPage struct {
	Layout

	// Error says why the last login failed, as "Invalid password", or is "" when there was
	// none. The page does not write the text: for any value but "" it writes its own
	// message.
	Error string
	// Redirect is where the browser goes after the login, a URL or a path. It is the
	// "redirect" query parameter of the request, also for POST /admin/login, and not the
	// form field. It is "" for the default page.
	Redirect string
}

// PORT STATUS: confidence=high todos=0
