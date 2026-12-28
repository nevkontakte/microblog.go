// Translated from app/templates.py.

package templates

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/dustin/go-humanize"

	"github.com/nevkontakte/microblog.go/internal/app"
	"github.com/nevkontakte/microblog.go/internal/config"
	"github.com/nevkontakte/microblog.go/internal/database"
	"github.com/nevkontakte/microblog.go/internal/datetime"
	"github.com/nevkontakte/microblog.go/internal/highlight"
	"github.com/nevkontakte/microblog.go/internal/html2text"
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
