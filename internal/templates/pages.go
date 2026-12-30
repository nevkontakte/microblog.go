// The data types of the pages (ADR 0076). No file of the original: they hold the
// arguments that the routes give to render_template.

package templates

import (
	"fmt"
	"html/template"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/nevkontakte/microblog.go/internal/app"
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

// IndexPage is the data of "index.html", the homepage and the page of a tag.
type IndexPage struct {
	Layout

	// Objects are the posts of the page, in the order of the page. The page shows the
	// types "Note", "Video", "Question" and "Announce", and skips the others. Each object
	// must have its attachments loaded. An "Announce" must have the object that it shares
	// loaded: an inbox object with its actor, or an outbox object with its attachments.
	// When Objects is empty, the page says that there is nothing to see.
	Objects []*app.OutboxObject
	// CurrentPage is the number of the page of the homepage, from the "page" query
	// parameter. The first page is 1. The route gives 1 when the request has no "page" or
	// has page=0. Any other number of the client stays, also a negative one. It is 0 only
	// on the page of a tag, which has no pages.
	CurrentPage int
	// HasNextPage reports whether the homepage has posts after this page. It is false on
	// the page of a tag.
	HasNextPage bool
	// HasPreviousPage reports whether CurrentPage is more than 1. It is false on the page
	// of a tag.
	HasPreviousPage bool
}

// PreviousPage returns the number of the page before CurrentPage.
func (p IndexPage) PreviousPage() int {
	return p.CurrentPage - 1
}

// NextPage returns the number of the page after CurrentPage.
func (p IndexPage) NextPage() int {
	return p.CurrentPage + 1
}

// SharedBox returns the box of the object that the activity announce shares, without the
// class h-entry. announce is a share of the local actor, so it is always an object of the
// outbox. The object that it shares can be an *app.InboxObject, for a post of a remote
// actor, or an *app.OutboxObject, for a post of the local actor. SharedBox returns nil
// when announce has no such object, or when the object is not loaded. Then the page shows
// no box, as in the original.
func (p IndexPage) SharedBox(announce *app.OutboxObject) *ObjectBox {
	shared := announce.RelatesToAnyboxObject()
	if shared == nil {
		return nil
	}
	box := p.ObjectBox(shared)
	box.IsHEntry = false
	return &box
}

// ArticlesPage is the data of "articles.html", the list of the articles.
type ArticlesPage struct {
	Layout

	// Objects are the public articles, the newest first. It can be empty.
	Objects []*app.OutboxObject
}

// PORT STATUS: confidence=high todos=0
