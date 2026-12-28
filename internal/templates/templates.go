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
	isAdmin := false
	cookies := r.CookiesNamed("session")
	if len(cookies) == 0 {
		return isAdmin
	}
	// Starlette reads the cookies into a dict, so the last of two "session" cookies wins.
	sessionCookie := cookies[len(cookies)-1]
	if sessionCookie.Value == "" {
		return isAdmin
	}
	loadedSession, err := config.SessionSerializer.Loads(sessionCookie.Value, config.SessionTimeout)
	if err != nil {
		slog.Error("Failed to validate session timeout", "err", err)
		return isAdmin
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
// from now".
func timeago(originalDT time.Time) string {
	return naturaltime(originalDT, datetime.Now())
}

// naturaltime is humanize.naturaltime of humanize 4.7.0 with its default arguments.
// go-humanize's Time and RelTime give other words ("1 minute ago", weeks), and its custom
// magnitudes cannot give "1 year, 2 months".
func naturaltime(value, when time.Time) string {
	future := value.After(when)
	earlier, later := value, when
	if future {
		earlier, later = when, value
	}
	// time.Time.Sub cannot hold more than 292 years, so count the whole seconds.
	seconds := later.Unix() - earlier.Unix()
	if later.Nanosecond() < earlier.Nanosecond() {
		seconds--
	}

	delta := naturaldelta(seconds)
	switch {
	case delta == "a moment":
		return "now"
	case future:
		return delta + " from now"
	default:
		return delta + " ago"
	}
}

// naturaldelta is humanize.naturaldelta of humanize 4.7.0 with its default arguments, for
// a duration of totalSeconds, which is not negative.
func naturaldelta(totalSeconds int64) string {
	seconds := totalSeconds % 86400
	days := totalSeconds / 86400
	years := days / 365
	days %= 365
	months := int64(float64(days) / 30.5)

	switch {
	case years == 0 && days < 1:
		switch {
		case seconds == 0:
			return "a moment"
		case seconds == 1:
			return "a second"
		case seconds < 60:
			return fmt.Sprintf("%d seconds", seconds)
		case seconds < 120:
			return "a minute"
		case seconds < 3600:
			return fmt.Sprintf("%d minutes", seconds/60)
		case seconds < 2*3600:
			return "an hour"
		default:
			return fmt.Sprintf("%d hours", seconds/3600)
		}
	case years == 0:
		switch {
		case days == 1:
			return "a day"
		case months == 0:
			return fmt.Sprintf("%d days", days)
		case months == 1:
			return "a month"
		default:
			return fmt.Sprintf("%d months", months)
		}
	case years == 1:
		switch {
		case months == 0 && days == 0:
			return "a year"
		case days == 1:
			return "1 year, 1 day"
		case months == 0:
			return fmt.Sprintf("1 year, %d days", days)
		case months == 1:
			return "1 year, 1 month"
		default:
			return fmt.Sprintf("1 year, %d months", months)
		}
	default:
		return humanize.Comma(years) + " years"
	}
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
// or an offset "+02:00". A time without a zone gets UTC, with the same clock. It returns
// an error for another form.
func parseDatetime(dt string) (time.Time, error) {
	// TODO(port): confirm that no other Event time form (date only) occurs.
	t, err := time.Parse(time.RFC3339, dt)
	if err == nil {
		return t, nil
	}
	t, localErr := time.Parse("2006-01-02T15:04:05", dt)
	if localErr != nil {
		return time.Time{}, fmt.Errorf("parse the time %q: %w", dt, errors.Join(err, localErr))
	}
	return t, nil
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
