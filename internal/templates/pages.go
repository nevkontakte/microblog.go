// The data types of the pages (ADR 0076). No file of the original: they hold the
// arguments that the routes give to render_template.

package templates

import (
	"fmt"
	"html/template"
	"strings"
	"unicode"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/nevkontakte/microblog.go/internal/app"
	"github.com/nevkontakte/microblog.go/internal/html2text"
	"github.com/nevkontakte/microblog.go/internal/text"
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

// ObjectPage is the data of "object.html": the page of an object with the tree of its
// conversation.
type ObjectPage struct {
	Layout

	// RepliesTree is the tree of the conversation. It is never nil. The objects in it are as
	// ObjectBox.Object needs them. The node of the object of the page has IsRequested set.
	// The tree can have no such node: for a visitor who is not the admin, the tree has only
	// public and unlisted objects, also when the page shows an object for the followers. The
	// public pages also add the replies from Webmentions to the children of the root.
	RepliesTree *app.ReplyTreeNode
	// OutboxObject is the object of a public page. It is nil on the admin page of an object,
	// which then has no header and no metadata in its head.
	OutboxObject *app.OutboxObject
	// Likes and Shares are the faces of the actors that liked and shared the object of the
	// page. The admin page has none.
	Likes, Shares []*app.Face
	// Webmentions are the Webmentions of the object of the page that are not a like, a
	// reply or a repost. The admin page has none.
	Webmentions []*app.Webmention
}

// ObjectName is outbox_object.name: the name of OutboxObject, or "" when it has none.
// OutboxObject must not be nil. It returns the error of BaseObject.Name.
func (p ObjectPage) ObjectName() (string, error) {
	name, err := p.OutboxObject.Name()
	if err != nil {
		return "", fmt.Errorf("read the name of the object of the page: %w", err)
	}
	if name == nil {
		return "", nil
	}
	return *name, nil
}

// Excerpt is the variable excerpt of the original: the start of the text of OutboxObject,
// for the title and the description of the page. The text comes from the content of the
// object, or from its summary when the content is missing or "". OutboxObject must not
// be nil.
//
// It returns an error when the content is missing or "" and the summary is missing. It
// also returns the errors of BaseObject.Content and BaseObject.Summary.
func (p ObjectPage) Excerpt() (string, error) {
	source, err := p.OutboxObject.Content()
	if err != nil {
		return "", fmt.Errorf("read the content for the excerpt: %w", err)
	}
	if source == nil || *source == "" {
		source, err = p.OutboxObject.Summary()
		if err != nil {
			return "", fmt.Errorf("read the summary for the excerpt: %w", err)
		}
	}
	if source == nil {
		// BUG(port): as in the original, such an object gives a 500.
		return "", fmt.Errorf("make the excerpt of the object %s: it has no content and no summary",
			p.OutboxObject.APIDColumn)
	}
	return truncateWords(text.PyStrip(html2text.Convert(*source)), 50), nil
}

// ReplyNode is the data of the template "replies_tree", the macro display_replies_tree:
// one node of the tree of a conversation, with the nodes of its replies. ObjectPage.Replies
// makes it.
type ReplyNode struct {
	// Object is the box of the object of the node, or nil when the node is a reply from a
	// Webmention.
	Object *ObjectBox
	// WebmentionReply is the box of the reply from a Webmention, or nil.
	WebmentionReply *WebmentionReplyBox
	// IsRequested is true for the node of the object that the page shows.
	IsRequested bool
	// Children are the replies to the node, in the order of the tree.
	Children []ReplyNode
}

// Replies returns the data of RepliesTree, which must not be nil.
func (p ObjectPage) Replies() ReplyNode {
	return p.replyNode(p.RepliesTree)
}

// replyNode returns the data of node and of all the nodes below it.
func (p ObjectPage) replyNode(node *app.ReplyTreeNode) ReplyNode {
	data := ReplyNode{IsRequested: node.IsRequested}
	switch {
	case node.IsRequested:
		box := p.ObjectBox(node.APObject)
		box.Likes, box.Shares, box.Webmentions = p.Likes, p.Shares, p.Webmentions
		box.Expanded = !node.IsRoot
		box.IsObjectPage = true
		box.IsHEntry = false
		data.Object = &box
	case node.WmReply != nil:
		data.WebmentionReply = &WebmentionReplyBox{Layout: p.Layout, Reply: node.WmReply}
	default:
		box := p.ObjectBox(node.APObject)
		box.IsHEntry = false
		data.Object = &box
	}
	for _, child := range node.Children {
		data.Children = append(data.Children, p.replyNode(child))
	}
	return data
}

// FollowersPage is the data of "followers.html", the public list of the followers.
type FollowersPage struct {
	Layout

	// Followers are the newest followers, the newest first. The route gives 20 at most.
	// Each one must have its Actor loaded. It can be empty.
	Followers []*app.Follower
	// ActorsMetadata holds the relations of the actors of Followers, by the ID of the
	// actor. The route fills it only for the admin. It can be nil.
	ActorsMetadata app.ActorsMetadata
}

// More returns the number of followers that the page does not list: FollowersCount less
// the length of Followers. It can be 0 or negative, and the page says nothing then.
func (p FollowersPage) More() int64 { return p.FollowersCount - int64(len(p.Followers)) }

// FollowingPage is the data of "following.html", the public list of the followed actors.
type FollowingPage struct {
	Layout

	// Following are the newest followed actors, the newest first. The route gives 20 at
	// most. Each one must have its Actor loaded. It can be empty.
	Following []*app.Following
	// ActorsMetadata holds the relations of the actors of Following, by the ID of the
	// actor. The route fills it only for the admin. It can be nil.
	ActorsMetadata app.ActorsMetadata
}

// More returns the number of followed actors that the page does not list: FollowingCount
// less the length of Following. It can be 0 or negative, and the page says nothing then.
func (p FollowingPage) More() int64 { return p.FollowingCount - int64(len(p.Following)) }

// CustomPage is the data of "custom_page.html", a page that the admin wrote as an HTML
// file (app/customization.py).
type CustomPage struct {
	Layout

	// Title is the title of the document, as plain text.
	Title string
	// Content is the text of the HTML file of the admin. The page writes it as it is. It
	// can be empty.
	Content template.HTML
}

// IsHomepage reports whether the path of the request is "/". The page of this path also
// has the links and the metadata of the profile in its head.
func (p CustomPage) IsHomepage() bool { return p.Request.URL.Path == "/" }

// Description returns the summary of the local actor as text, without white space at the
// ends. It is "" when the actor has no summary.
func (p CustomPage) Description() string {
	// strip of Python also removes the four separators U+001C to U+001F.
	return strings.TrimFunc(html2text.Convert(p.LocalActor.Summary()), func(r rune) bool {
		return unicode.IsSpace(r) || (r >= 0x1c && r <= 0x1f)
	})
}

// RemoteFollowPage is the data of "remote_follow.html", the form where a visitor gives
// their handle to follow the local actor. It has only the values of Layout.
type RemoteFollowPage struct {
	Layout
}

// RemoteInteractPage is the data of "remote_interact.html", the form where a visitor
// gives their handle to interact with an object of this server.
type RemoteInteractPage struct {
	Layout

	// OutboxObject is the object. It is never nil, and it must have its attachments
	// loaded.
	OutboxObject *app.OutboxObject
}

// PORT STATUS: confidence=high todos=0
