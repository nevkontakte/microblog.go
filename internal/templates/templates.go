// Translated from app/templates.py.

package templates

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/dustin/go-humanize"
	"github.com/microcosm-cc/bluemonday"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/nevkontakte/microblog.go/internal/app"
	"github.com/nevkontakte/microblog.go/internal/config"
	"github.com/nevkontakte/microblog.go/internal/database"
	"github.com/nevkontakte/microblog.go/internal/datetime"
	"github.com/nevkontakte/microblog.go/internal/highlight"
	"github.com/nevkontakte/microblog.go/internal/html2text"
	"github.com/nevkontakte/microblog.go/internal/lru"
	"github.com/nevkontakte/microblog.go/internal/media"
	"github.com/nevkontakte/microblog.go/internal/privacyreplace"
	"github.com/nevkontakte/microblog.go/internal/text"
)

// filterDomain returns the host name of the URL value, in lower case, without the port.
// It returns an error when value does not parse or has no host name.
func filterDomain(value string) (string, error) {
	u, err := url.Parse(value)
	if err != nil {
		return "", fmt.Errorf("parse the URL %q: %w", value, err)
	}
	hostname := text.PyLower(u.Hostname())
	if hostname == "" {
		return "", fmt.Errorf("No hostname for %s", value)
	}
	return hostname, nil
}

// mediaProxyURL returns the URL of the media proxy for rawURL, or the URL of the default
// picture when rawURL is "". A template gives "" for a value that is None in the original.
func mediaProxyURL(rawURL string) string {
	if rawURL == "" {
		return config.BaseURL + "/static/nopic.png"
	}
	return media.ProxiedMediaURL(rawURL)
}

// IsCurrentUserAdmin reports whether the request has a valid session cookie of a
// logged-in user. It logs an error when the cookie is not valid or is too old.
func IsCurrentUserAdmin(r *http.Request) bool {
	cookies := r.CookiesNamed("session")
	if len(cookies) == 0 {
		return false
	}
	// Starlette reads the cookies into a dict, so the last of two "session" cookies wins.
	sessionCookie := cookies[len(cookies)-1]
	if sessionCookie.Value == "" {
		return false
	}
	loadedSession, err := config.SessionSerializer.Loads(sessionCookie.Value, config.SessionTimeout)
	if err != nil {
		slog.Error("Failed to validate session timeout", "err", err)
		return false
	}
	// The cookie is signed, so its payload is an object that this server wrote.
	session, _ := loadedSession.(map[string]any)
	isLoggedIn, ok := session["is_logged_in"].(bool)
	return ok && isLoggedIn
}

// Layout holds what all pages share: the globals of the templates and the shared context
// of render_template in the original (ADR 0076). The data type of each page embeds it.
// A field of the page with the same name hides the field of Layout, as a key of
// template_args replaces a shared key in the original. NewLayout makes it.
//
// The shared keys visibility_enum and actor_types are not fields. The data types of the
// pages that read them do these tests as methods, with app.VisibilityPublic,
// app.VisibilityUnlisted and app.ActorTypes.
type Layout struct {
	// Request is the request that the page answers.
	Request *http.Request
	// Debug is the "debug" option of the configuration.
	Debug bool
	// MicroblogpubVersion is the version of the server, as "2.0.0+abc1234".
	MicroblogpubVersion string
	// IsAdmin reports whether the request is from the logged-in user.
	IsAdmin bool
	// CSRFToken is a new signed token for the forms of the page.
	CSRFToken string
	// HighlightCSS is the CSS of the highlighting theme, for a style element.
	HighlightCSS template.CSS
	// NotificationsCount is the number of new notifications. It is 0 when IsAdmin is
	// false.
	NotificationsCount int64
	// ArticlesCount is the number of public articles that the homepage can show.
	ArticlesCount int64
	// LocalActor is the actor of this server.
	LocalActor *app.RemoteActor
	// FollowersCount is the number of followers of the local actor.
	FollowersCount int64
	// FollowingCount is the number of actors that the local actor follows.
	FollowingCount int64
	// CustomFooter is the footer of the configuration as HTML, or nil when there is none.
	CustomFooter *string
	// JSHash changes when the JS changes. It is part of the URL of the JS.
	JSHash string
	// CSSHash changes when the CSS changes. It is part of the URL of the CSS.
	CSSHash string
	// BaseURL is the URL of this server, without a final "/".
	BaseURL string
	// HidesFollowers reports whether the list of followers is only for the admin.
	HidesFollowers bool
	// HidesFollowing reports whether the list of followed actors is only for the admin.
	HidesFollowing bool
	// NavBarItems has the paths and titles of the items of the navigation bar.
	NavBarItems config.NavBarItems
	// IconURL is the URL of the icon of the configuration, or nil when there is none.
	IconURL *string
}

// NewLayout makes the Layout of the page that answers r. It reads the database with the
// session of ctx, which database.SessionMiddleware opens. It returns the errors of the
// database and of the CSRF token.
func NewLayout(ctx context.Context, r *http.Request) (Layout, error) {
	isAdmin := IsCurrentUserAdmin(r)

	csrfToken, err := config.GenerateCSRFToken()
	if err != nil {
		return Layout{}, fmt.Errorf("generate the CSRF token of the page: %w", err)
	}

	dbSession := database.SessionFromContext(ctx)
	var notificationsCount int64
	if isAdmin {
		err := dbSession.QueryRow(ctx, []any{&notificationsCount},
			`SELECT count(notifications.id) FROM notifications WHERE notifications.is_new IS 1`)
		if err != nil {
			return Layout{}, fmt.Errorf("count the new notifications: %w", err)
		}
	}
	var articlesCount int64
	err = dbSession.QueryRow(ctx, []any{&articlesCount},
		`SELECT count(outbox.id) FROM outbox
			WHERE outbox.visibility = ? AND outbox.is_deleted IS 0
			AND outbox.is_hidden_from_homepage IS 0 AND outbox.ap_type = ?`,
		app.VisibilityPublic, "Article")
	if err != nil {
		return Layout{}, fmt.Errorf("count the articles: %w", err)
	}
	var followersCount int64
	err = dbSession.QueryRow(ctx, []any{&followersCount},
		`SELECT count(follower.id) FROM follower`)
	if err != nil {
		return Layout{}, fmt.Errorf("count the followers: %w", err)
	}
	var followingCount int64
	err = dbSession.QueryRow(ctx, []any{&followingCount},
		`SELECT count(following.id) FROM following`)
	if err != nil {
		return Layout{}, fmt.Errorf("count the followed actors: %w", err)
	}

	return Layout{
		Request:             r,
		Debug:               config.Debug,
		MicroblogpubVersion: config.Version,
		IsAdmin:             isAdmin,
		CSRFToken:           csrfToken,
		HighlightCSS:        template.CSS(highlight.CSS),
		NotificationsCount:  notificationsCount,
		ArticlesCount:       articlesCount,
		LocalActor:          app.LocalActor,
		FollowersCount:      followersCount,
		FollowingCount:      followingCount,
		CustomFooter:        config.CustomFooter,
		JSHash:              config.JSHash,
		CSSHash:             config.CSSHash,
		BaseURL:             config.BaseURL,
		HidesFollowers:      config.HidesFollowers,
		HidesFollowing:      config.HidesFollowing,
		NavBarItems:         config.NavBar,
		IconURL:             config.Cfg.IconURL,
	}, nil
}

// RenderTemplate writes the page name, as "login.html", as the response: statusCode, the
// Content-Type of HTML and headers. data is a value of the data type of the page. That
// type embeds Layout, and its own fields hide the fields of Layout, so there is no merge
// step for template_args of the original. A nil headers adds no header.
//
// RenderTemplate writes nothing to w when the template fails. It returns the errors of
// Execute, and an error when the write to w fails.
func (t *Templates) RenderTemplate(
	w http.ResponseWriter, name string, data any, statusCode int, headers map[string]string,
) error {
	var buf bytes.Buffer
	if err := t.Execute(&buf, name, data); err != nil {
		return fmt.Errorf("render the page %s: %w", name, err)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	for key, value := range headers {
		w.Header().Set(key, value)
	}
	w.WriteHeader(statusCode)
	if _, err := buf.WriteTo(w); err != nil {
		return fmt.Errorf("write the page %s: %w", name, err)
	}
	return nil
}

// HTML/templates helper

// allowedTags is ALLOWED_TAGS of the original.
var allowedTags = []string{
	"a", "abbr", "acronym", "b", "br", "blockquote", "code", "pre", "em", "i", "li", "ol",
	"strong", "sup", "sub", "del", "ul", "span", "div", "p", "h1", "h2", "h3", "h4", "h5",
	"h6", "table", "th", "tr", "td", "thead", "tbody", "tfoot", "colgroup", "caption",
	"img", "div", "span",
}

// bleachDefaultTags is the default list of tags of bleach 5.0.1, which _clean_html_wm
// uses.
var bleachDefaultTags = []string{
	"a", "abbr", "acronym", "b", "blockquote", "code", "em", "i", "li", "ol", "strong", "ul",
}

// allowedCSSClasses is ALLOWED_CSS_CLASSES of the original, and "chroma", the class of
// highlighted code (ADR 0043).
var allowedCSSClasses = []string{
	// microformats
	"h-card", "u-url", "mention",
	// code highlighting
	"highlight", "codehilite", "hll", "c", "err", "g", "k", "l", "n", "o", "x", "p", "ch",
	"cm", "cp", "cpf", "c1", "cs", "gd", "ge", "gr", "gh", "gi", "go", "gp", "gs", "gu",
	"gt", "kc", "kd", "kn", "kp", "kr", "kt", "ld", "m", "s", "na", "nb", "nc", "no", "nd",
	"ni", "ne", "nf", "nl", "nn", "nx", "py", "nt", "nv", "ow", "w", "mb", "mf", "mh", "mi",
	"mo", "sa", "sb", "sc", "dl", "sd", "s2", "se", "sh", "si", "sx", "sr", "s1", "ss",
	"bp", "fm", "vc", "vg", "vi", "vm", "il", "chroma",
}

// classPattern is _allow_class: it matches a whole "class" value that is one of
// allowedCSSClasses.
var classPattern = regexp.MustCompile(`^(?:` + strings.Join(allowedCSSClasses, "|") + `)$`)

// inlineImgPattern matches the only class of an image that _allow_img_attrs keeps.
var inlineImgPattern = regexp.MustCompile(`^inline-img$`)

// allowedAttributes is ALLOWED_ATTRIBUTES of the original. A nil value pattern allows each
// value.
var allowedAttributes = []struct {
	element string
	names   []string
	value   *regexp.Regexp
}{
	{"a", []string{"href", "title"}, nil},
	{"abbr", []string{"title"}, nil},
	{"acronym", []string{"title"}, nil},
	{"img", []string{"src", "alt", "title"}, nil},
	{"img", []string{"class"}, inlineImgPattern},
	{"div", []string{"class"}, classPattern},
	{"span", []string{"class"}, classPattern},
	{"code", []string{"class"}, classPattern},
	// The original has no entry for pre, because Pygments gives it no class. Chroma puts
	// the class "chroma" on it, and its CSS needs that class (ADR 0043).
	{"pre", []string{"class"}, regexp.MustCompile(`^chroma$`)},
}

// newPolicy makes a policy that keeps the elements of tags, with no attribute.
//
// The output of a policy is not the text that bleach writes, but it is the same document:
// a void element is "<br/>" and not "<br>", quotes in text are character references, and a
// character reference of the input becomes its character.
func newPolicy(tags []string) *bluemonday.Policy {
	p := bluemonday.NewPolicy()
	p.AllowElements(tags...)
	p.AllowNoAttrs().OnElements(tags...)
	return p
}

// newAllowedPolicy makes the policy of tags with the attributes of allowedAttributes.
func newAllowedPolicy(tags []string) *bluemonday.Policy {
	p := newPolicy(tags)
	for _, allowed := range allowedAttributes {
		// An attribute policy also allows its element, so skip the elements not in tags.
		if !slices.Contains(tags, allowed.element) {
			continue
		}
		attrs := p.AllowAttrs(allowed.names...)
		if allowed.value != nil {
			attrs = attrs.Matching(allowed.value)
		}
		attrs.OnElements(allowed.element)
	}
	return p
}

// The policies do not change after they are made, so all requests share them.
var (
	remoteNotePolicy = newAllowedPolicy(allowedTags)
	webmentionPolicy = newAllowedPolicy(bleachDefaultTags)
)

// uriAttributes are the attributes whose value bleach checks as a URI (attr_val_is_uri of
// html5lib). Those with a namespace are only in svg and math, which are not allowed.
var uriAttributes = map[string]bool{
	"action": true, "background": true, "cite": true, "datasrc": true, "dynsrc": true,
	"href": true, "longdesc": true, "lowsrc": true, "ping": true, "poster": true, "src": true,
}

var (
	// uriIgnored matches the characters that bleach removes from a URI before it reads
	// the scheme.
	uriIgnored = regexp.MustCompile("[`\\x{0}-\\x{20}\\x{7f}-\\x{a0}\\x{fffd}" + text.PySpace + "]+")
	uriScheme  = regexp.MustCompile(`^([a-z0-9+.-]+):`)
)

// isAllowedURI is sanitize_uri_value of bleach with its default protocols: it reports
// whether value has no scheme, or the scheme http, https or mailto. bluemonday has its own
// check of URLs, but that check rewrites the URL and refuses other values.
func isAllowedURI(value string) bool {
	normalized := strings.ToLower(uriIgnored.ReplaceAllString(value, ""))
	scheme, rest := "", normalized
	if match := uriScheme.FindStringSubmatch(normalized); match != nil {
		// The urlsplit of bleach reads "host:80" as a path, not as the scheme "host".
		after := normalized[len(match[0]):]
		isNotDigit := func(r rune) bool { return r < '0' || r > '9' }
		if match[1] == "http" || after == "" || strings.ContainsFunc(after, isNotDigit) {
			scheme, rest = match[1], after
		}
	}

	// The urlsplit of bleach fails for a host with only one of the two brackets, and bleach
	// refuses such a value. It does not check the address between the brackets.
	if netloc, ok := strings.CutPrefix(rest, "//"); ok {
		if end := strings.IndexAny(netloc, "/?#"); end >= 0 {
			netloc = netloc[:end]
		}
		if strings.Contains(netloc, "[") != strings.Contains(netloc, "]") {
			return false
		}
	}

	return scheme == "" || slices.Contains([]string{"http", "https", "mailto"}, scheme)
}

// replaceInvisible gives "?" for a control character that bleach replaces in text.
func replaceInvisible(r rune) rune {
	if r < 32 && r != '\t' && r != '\n' && r != '\r' {
		return '?'
	}
	return r
}

// blockElements are HTML_TAGS_BLOCK_LEVEL of bleach.
var blockElements = map[string]bool{
	"address": true, "article": true, "aside": true, "blockquote": true, "details": true,
	"dialog": true, "dd": true, "div": true, "dl": true, "dt": true, "fieldset": true,
	"figcaption": true, "figure": true, "footer": true, "form": true, "h1": true, "h2": true,
	"h3": true, "h4": true, "h5": true, "h6": true, "header": true, "hgroup": true, "hr": true,
	"li": true, "main": true, "nav": true, "ol": true, "p": true, "pre": true,
	"section": true, "table": true, "ul": true,
}

// terminatedReference matches a character reference that ends with ";".
var terminatedReference = regexp.MustCompile(`&(?:#[0-9]+|#[xX][0-9a-fA-F]+|[a-zA-Z][a-zA-Z0-9]*);`)

// decodeReference gives the characters of reference, a match of terminatedReference. It
// returns reference as it is when HTML has no character with that name.
func decodeReference(reference string) string {
	decoded := html.UnescapeString(reference)
	// For an unknown name, as "&copyx;", UnescapeString can decode a part without the ";",
	// and then it gives the same with and without the ";".
	if decoded == html.UnescapeString(strings.TrimSuffix(reference, ";"))+";" {
		return reference
	}
	return decoded
}

// stripTags is what bleach's tokenizer does with strip=True: it removes each tag that is
// not in tags, before the HTML5 parser builds the document. So the content of a script or
// of an iframe is read as ordinary markup and text. In place of the start of a block
// element it writes a newline, when a tag or a comment comes before it.
func stripTags(content string, tags []string) string {
	var b strings.Builder
	afterTag := false
	z := html.NewTokenizer(strings.NewReader(content))
	for {
		switch z.Next() {
		case html.ErrorToken:
			// The only error is the end of the content. bleach keeps a tag name that the
			// end cuts off, as text.
			rest := string(z.Raw())
			if len(rest) > 1 && rest[0] == '<' && !strings.ContainsAny(rest[1:], "</> \t\r\n\f") {
				b.WriteString(html.EscapeString(rest))
			}
			return b.String()
		case html.TextToken:
			// z.Text also decodes a reference without ";", which bleach keeps as text. So
			// decode the raw text here, with the newlines of HTML.
			raw := strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(string(z.Raw()))
			decoded := terminatedReference.ReplaceAllStringFunc(raw, decodeReference)
			// Escape the text again, so that it cannot join with other text to a tag.
			b.WriteString(html.EscapeString(decoded))
		case html.StartTagToken, html.SelfClosingTagToken:
			raw := string(z.Raw())
			name, _ := z.TagName()
			z.NextIsNotRawText()
			switch {
			case slices.Contains(tags, string(name)):
				b.WriteString(raw)
			case afterTag && blockElements[string(name)]:
				b.WriteString("\n")
			}
			afterTag = true
		case html.EndTagToken:
			raw := string(z.Raw())
			if name, _ := z.TagName(); slices.Contains(tags, string(name)) {
				b.WriteString(raw)
			}
			afterTag = true
		default:
			// bleach removes comments and doctypes. Its tokenizer does not count them as
			// tags.
		}
	}
}

// prepareForSanitizer does the parts of bleach.clean that a bluemonday policy cannot do.
// It removes the tags that are not in tags, as bleach's tokenizer does. Then it parses the
// content as an HTML5 fragment, as bleach does, so that elements are closed and nested
// correctly, and it checks the URIs. It returns the new HTML and the names of the
// attributes in it.
func prepareForSanitizer(content string, tags []string) (string, []string, error) {
	root := &html.Node{Type: html.ElementNode, Data: "div", DataAtom: atom.Div}
	nodes, err := html.ParseFragment(strings.NewReader(stripTags(content, tags)), root)
	if err != nil {
		return "", nil, fmt.Errorf("parse the content to sanitize as HTML: %w", err)
	}
	for _, node := range nodes {
		root.AppendChild(node)
	}

	attrNames := map[string]struct{}{}
	for node := range root.Descendants() {
		switch node.Type {
		case html.TextNode:
			node.Data = strings.Map(replaceInvisible, node.Data)
		case html.ElementNode:
			seen := map[string]struct{}{}
			kept := node.Attr[:0]
			for _, attr := range node.Attr {
				// html5lib keeps the first of two attributes with the same name.
				if _, ok := seen[attr.Key]; ok {
					continue
				}
				seen[attr.Key] = struct{}{}
				if uriAttributes[attr.Key] && !isAllowedURI(attr.Val) {
					continue
				}
				// bleach has no CSS sanitizer here, so it empties each style attribute.
				if attr.Key == "style" {
					attr.Val = ""
				}
				attrNames[attr.Key] = struct{}{}
				kept = append(kept, attr)
			}
			node.Attr = kept
		}
	}

	rendered, err := renderChildren(root)
	if err != nil {
		return "", nil, fmt.Errorf("render the content to sanitize: %w", err)
	}
	return rendered, slices.Sorted(maps.Keys(attrNames)), nil
}

// renderChildren gives the HTML of the children of node.
func renderChildren(node *html.Node) (string, error) {
	var b strings.Builder
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if err := html.Render(&b, child); err != nil {
			return "", fmt.Errorf("render a node as HTML: %w", err)
		}
	}
	return b.String(), nil
}

// inlineImgsCache keeps the results of updateInlineImgs, as @lru_cache(maxsize=256) does.
//
// TODO(port): global state from the original (the cache of _update_inline_imgs), for a
// change after parity.
var inlineImgsCache = lru.New[string, string](256)

// updateInlineImgs sends each image of the HTML content through the media proxy, 740
// pixels wide, and gives it the class "inline-img". It returns content as it is when it
// has no image.
func updateInlineImgs(content string) (string, error) {
	if result, ok := inlineImgsCache.Get(content); ok {
		return result, nil
	}

	doc, err := html.ParseWithOptions(strings.NewReader(content), html.ParseOptionEnableScripting(false))
	if err != nil {
		return "", fmt.Errorf("parse the content with inline images as HTML: %w", err)
	}
	var body *html.Node
	var imgs []*html.Node
	for n := range doc.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		if n.Data == "body" && body == nil {
			body = n
		}
		if n.Data == "img" {
			imgs = append(imgs, n)
		}
	}
	if len(imgs) == 0 {
		inlineImgsCache.Put(content, content)
		return content, nil
	}

	for _, img := range imgs {
		// Index gives the first of two "src" attributes, the one that html5lib keeps.
		src := slices.IndexFunc(img.Attr, func(a html.Attribute) bool { return a.Key == "src" })
		if src < 0 || img.Attr[src].Val == "" {
			continue
		}
		img.Attr[src].Val = mediaProxyURL(img.Attr[src].Val) + "/740"
		img.Attr = slices.DeleteFunc(img.Attr, func(a html.Attribute) bool { return a.Key == "class" })
		img.Attr = append(img.Attr, html.Attribute{Key: "class", Val: "inline-img"})
	}

	result, err := renderChildren(body)
	if err != nil {
		return "", fmt.Errorf("render the content with inline images: %w", err)
	}
	inlineImgsCache.Put(content, result)
	return result, nil
}

// tagged is what clean_html reads from the object or the actor that holds the HTML: an
// app.BaseObject or an app.BaseActor.
type tagged interface {
	Tags() []app.RawObject
}

// cleanHTML makes the HTML content of note safe for a page, highlights its code, sends its
// images through the media proxy and shows its custom emoji. content is a string, a *string, or
// nil; nil and a nil *string are the None of the original. note is the app.BaseObject or
// the app.BaseActor that holds content. A note of this server keeps all attributes.
//
// A None content gives "" and an error log for an object, and an error for an actor. It
// returns an error for a content of another type or when note has no ID, and the errors of
// each step.
func cleanHTML(content any, note tagged) (string, error) {
	var source string
	isNone := false
	switch c := content.(type) {
	case string:
		source = c
	case *string:
		if c == nil {
			isNone = true
		} else {
			source = *c
		}
	case nil:
		isNone = true
	default:
		return "", fmt.Errorf("clean the HTML: the content is a %T, not a string", content)
	}

	var apID string
	switch n := note.(type) {
	case app.BaseActor:
		apID = n.APID()
		if isNone {
			// BUG(port): the log line of the original reads note.ap_object, which an actor
			// does not have, so it raises an AttributeError.
			return "", fmt.Errorf("clean the HTML of actor %s: the HTML is None", apID)
		}
	case app.BaseObject:
		id, err := n.APID()
		if err != nil {
			return "", fmt.Errorf("read the ID of the object of the HTML: %w", err)
		}
		apID = id
		if isNone {
			slog.Error(fmt.Sprintf("html=None for %s/%v", apID, n.APObject()))
			return "", nil
		}
	default:
		return "", fmt.Errorf("clean the HTML: %T is not an object or an actor", note)
	}

	highlighted, err := highlight.Highlight(source)
	if err != nil {
		return "", fmt.Errorf("highlight the HTML of %s: %w", apID, err)
	}
	withImgs, err := updateInlineImgs(highlighted)
	if err != nil {
		return "", fmt.Errorf("update the inline images of %s: %w", apID, err)
	}
	prepared, attrNames, err := prepareForSanitizer(
		privacyreplace.ReplaceContent(withImgs), allowedTags,
	)
	if err != nil {
		return "", fmt.Errorf("sanitize the HTML of %s: %w", apID, err)
	}
	policy := remoteNotePolicy
	if strings.HasPrefix(apID, config.ID) {
		// A policy cannot allow all attributes, so it allows the ones of this content.
		policy = newPolicy(allowedTags)
		policy.AllowAttrs(attrNames...).Globally()
	}
	withEmojis, err := replaceCustomEmojis(policy.Sanitize(prepared), note)
	if err != nil {
		return "", fmt.Errorf("replace the custom emoji of %s: %w", apID, err)
	}
	return withEmojis, nil
}

// cleanHTMLWM makes the HTML content of a Webmention safe for a page.
func cleanHTMLWM(content string) (string, error) {
	prepared, _, err := prepareForSanitizer(content, bleachDefaultTags)
	if err != nil {
		return "", fmt.Errorf("sanitize the HTML of the Webmention: %w", err)
	}
	return webmentionPolicy.Sanitize(prepared), nil
}

// timeago gives the time from originalDT to now in words, as "2 hours ago" or "3 days
// from now". The words are those of go-humanize, not those of humanize.naturaltime of the
// original (rulebook §1): "1 minute ago" and not "a minute ago", weeks, and no months
// after one year.
func timeago(originalDT time.Time) string {
	return humanize.RelTime(originalDT, datetime.Now(), "ago", "from now")
}

// hasMediaType reports whether the media type of attachment starts with mediaTypePrefix.
// It is false for an attachment without a media type.
func hasMediaType(attachment app.Attachment, mediaTypePrefix string) bool {
	if attachment.MediaType != nil && *attachment.MediaType != "" {
		return strings.HasPrefix(*attachment.MediaType, mediaTypePrefix)
	}
	return false
}

// formatDate gives dt as "Jan 02, 2006, 15:04", in the zone of dt.
func formatDate(dt time.Time) string {
	return dt.Format("Jan 02, 2006, 15:04")
}

// pluralize returns plural when count is more than 1, and singular otherwise. The defaults
// of the original are "" for singular and "s" for plural, and a template gives them.
func pluralize(count int64, singular, plural string) string {
	if count > 1 {
		return plural
	}
	return singular
}

// replaceCustomEmojis replaces each name of a custom emoji of note in content with its
// image. note is the object or the actor that holds content. It skips, with a warning, an
// Emoji tag without a name or an icon URL. It returns an error when such a value has
// another type.
func replaceCustomEmojis(content string, note tagged) (string, error) {
	type customEmoji struct {
		name, url string
	}
	// The names keep the order of their first tag, as the keys of a dict.
	var idx []customEmoji
	positions := map[string]int{}
	for _, tag := range note.Tags() {
		if tagType, _ := tag["type"].(string); tagType != "Emoji" {
			continue
		}
		icon, hasIcon := tag["icon"]
		if !hasIcon {
			slog.Warn(fmt.Sprintf("Failed to parse custom emoji tag=%v", tag))
			continue
		}
		iconObject, ok := icon.(map[string]any)
		if !ok {
			rawObject, isRawObject := icon.(app.RawObject)
			if !isRawObject {
				// BUG(port): the original catches only KeyError, so this fails the page.
				return "", fmt.Errorf("read the custom emoji %v: icon is not an object", tag)
			}
			iconObject = rawObject
		}
		iconURL, hasURL := iconObject["url"]
		if !hasURL {
			slog.Warn(fmt.Sprintf("Failed to parse custom emoji tag=%v", tag))
			continue
		}
		emojiURL, ok := iconURL.(string)
		if !ok {
			// BUG(port): the original catches only KeyError, so this fails the page.
			return "", fmt.Errorf("read the custom emoji %v: url is not a string", tag)
		}
		emojiURL = media.ProxiedMediaURL(emojiURL)
		rawName, hasName := tag["name"]
		if !hasName {
			slog.Warn(fmt.Sprintf("Failed to parse custom emoji tag=%v", tag))
			continue
		}
		name, ok := rawName.(string)
		if !ok {
			// BUG(port): the original catches only KeyError, so this fails the page.
			return "", fmt.Errorf("read the custom emoji %v: name is not a string", tag)
		}
		if i, seen := positions[name]; seen {
			idx[i].url = emojiURL
			continue
		}
		positions[name] = len(idx)
		idx = append(idx, customEmoji{name, emojiURL})
	}

	for _, emoji := range idx {
		// BUG(port): the name and the URL come from the tag of a remote server, and go into
		// the HTML without escapes, after the sanitizer. So a remote server can add any
		// HTML, also a script, to the page.
		content = strings.ReplaceAll(content, emoji.name,
			`<img class="custom-emoji" src="`+emoji.url+`" title="`+emoji.name+`" alt="`+emoji.name+`">`)
	}

	return content, nil
}

// parseDatetime parses the time of an Event, as "2006-01-02T15:04:05Z" or with a fraction
// or an offset "+02:00". A time without a zone gets UTC, with the same clock. A date
// without a time gets 00:00 UTC. It returns an error for another form.
func parseDatetime(dt string) (time.Time, error) {
	// The original reads almost all forms with dateutil. The port reads the forms of
	// ActivityStreams, and a date only, as the owner decided in the review of #146.
	layouts := []string{time.RFC3339, "2006-01-02T15:04:05", time.DateOnly}
	var errs []error
	for _, layout := range layouts {
		t, err := time.Parse(layout, dt)
		if err == nil {
			return t, nil
		}
		errs = append(errs, err)
	}
	return time.Time{}, fmt.Errorf("parse the time %q: %w", dt, errors.Join(errs...))
}

// pollItemPct gives the part of the voters of a poll who chose item, in percent, rounded
// down. item is an item of the poll, with the count in item["replies"]["totalItems"]. It
// returns 0 when votersCount is 0, and an error when item has no count.
func pollItemPct(item app.RawObject, votersCount int) (int, error) {
	if votersCount == 0 {
		return 0, nil
	}

	replies, ok := item["replies"].(map[string]any)
	if !ok {
		rawObject, isRawObject := item["replies"].(app.RawObject)
		if !isRawObject {
			return 0, fmt.Errorf("read the replies of the poll item %v: not an object", item)
		}
		replies = rawObject
	}
	totalItems, ok := replies["totalItems"].(float64)
	if !ok {
		return 0, fmt.Errorf("read the totalItems of the poll item %v: not a number", item)
	}
	return int(totalItems * 100 / float64(votersCount)), nil
}

// safe is the Jinja filter "safe": it marks value as HTML that needs no escapes.
func safe(value string) template.HTML {
	return template.HTML(value)
}

// Funcs returns the functions of the templates, for Load: the filters of the original,
// with their Jinja names, and the Jinja filter "safe". emojify is left out: a Unicode
// emoji stays a character (ADR 0079). A function takes its arguments in the order of the
// Jinja filter, with the filtered value first. So a template calls a function with more
// than one argument as {{ pluralize .Count "reply" "replies" }}, not with a pipeline.
func Funcs() template.FuncMap {
	return template.FuncMap{
		"domain":              filterDomain,
		"media_proxy_url":     mediaProxyURL,
		"clean_html":          cleanHTML,
		"clean_html_wm":       cleanHTMLWM,
		"timeago":             timeago,
		"format_date":         formatDate,
		"has_media_type":      hasMediaType,
		"html2text":           html2text.Convert,
		"pluralize":           pluralize,
		"parse_datetime":      parseDatetime,
		"poll_item_pct":       pollItemPct,
		"privacy_replace_url": privacyreplace.ReplaceURL,
		"safe":                safe,
	}
}

// PORT STATUS: confidence=medium todos=2
