// Translated from app/admin.py.

package web

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/nevkontakte/microblog.go/internal/app"
	"github.com/nevkontakte/microblog.go/internal/config"
	"github.com/nevkontakte/microblog.go/internal/database"
	"github.com/nevkontakte/microblog.go/internal/emoji"
	"github.com/nevkontakte/microblog.go/internal/form"
	"github.com/nevkontakte/microblog.go/internal/httperror"
	"github.com/nevkontakte/microblog.go/internal/lookup"
	"github.com/nevkontakte/microblog.go/internal/pagination"
	"github.com/nevkontakte/microblog.go/internal/response"
	"github.com/nevkontakte/microblog.go/internal/route"
	"github.com/nevkontakte/microblog.go/internal/templates"
)

// UserSessionOrRedirect is the dependency user_session_or_redirect. It accepts a request
// whose cookie "session" is a valid session of a logged-in admin, and returns nil.
//
// For all other requests, it returns an *httperror.ServerError with the status 302. Its
// header Location is the login page, with the query parameter "redirect". For a POST,
// "redirect" is the form field "redirect_url", or the URL of the admin stream when the
// request has no such field. For another method, it is the URL of r.
//
// For a POST, it parses the body of r. When the body does not parse, it returns the
// *httperror.ServerError of form.Parse.
func UserSessionOrRedirect(r *http.Request) error {
	ctx := r.Context()

	var redirectURL string
	if r.Method == http.MethodPost {
		// FastAPI parses the body of a route with form fields before it runs the
		// dependencies. So the original gives this 400 also without a session.
		if err := form.Parse(r); err != nil {
			return fmt.Errorf("parse the form to find the redirect URL: %w", err)
		}
		if values := r.PostForm["redirect_url"]; len(values) > 0 {
			redirectURL = values[len(values)-1]
		} else {
			redirectURL = route.URL(r, route.AdminStream)
		}
	} else {
		redirectURL = route.RequestURL(r)
	}

	redirectToLoginPage := &httperror.ServerError{
		Status: http.StatusFound,
		Detail: http.StatusText(http.StatusFound),
		Header: http.Header{
			"Location": {route.URL(r, route.Login) + "?redirect=" + url.QueryEscape(redirectURL)},
		},
	}

	// The last of two "session" cookies wins, as in Starlette.
	var session string
	if cookies := r.CookiesNamed("session"); len(cookies) > 0 {
		session = cookies[len(cookies)-1].Value
	}
	if session == "" {
		slog.InfoContext(ctx, "No existing admin session")
		return redirectToLoginPage
	}

	loadedSession, err := config.SessionSerializer.Loads(session, config.SessionTimeout)
	if err != nil {
		slog.ErrorContext(ctx, "Failed to validate admin session", "err", err)
		return redirectToLoginPage
	}

	// The cookie is signed, so its payload is an object that this server wrote.
	sessionData, _ := loadedSession.(map[string]any)
	if isLoggedIn, ok := sessionData["is_logged_in"].(bool); !ok || !isLoggedIn {
		slog.InfoContext(ctx, fmt.Sprintf("Admin session invalidated: %v", loadedSession))
		return redirectToLoginPage
	}

	return nil
}

// UserSessionMiddleware returns the middleware of UserSessionOrRedirect. It passes a
// request of a logged-in admin to next. For all other requests, it writes the redirect or
// the error. The middleware parses the form of a POST. So form.RemoveFiles must wrap it.
func (s *Server) UserSessionMiddleware(next http.Handler) http.Handler {
	return s.handle(func(w http.ResponseWriter, r *http.Request) error {
		if err := UserSessionOrRedirect(r); err != nil {
			return fmt.Errorf("check the admin session: %w", err)
		}
		next.ServeHTTP(w, r)
		return nil
	})
}

// GetLookup serves GET /admin/lookup. It finds the actor or the object that the query
// parameter "query" names, which is a URL or the handle of an account. Without a query,
// it shows the empty form.
//
// It redirects to the admin profile of a saved actor, and to the admin page of a saved
// object. It shows all other results on the page. A failed lookup also gives the page,
// with the kind of the failure.
//
// It returns the errors of the database, of the templates and of the context. It also
// returns an error when the check of a found actor fails, for example for the local
// actor. A found object without an ID is an error too.
func (s *Server) GetLookup(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	dbSession := database.SessionFromContext(ctx)

	page := &templates.LookupPage{Query: form.Last(r.URL.Query(), "query")}
	if page.Query != "" {
		redirectURL, err := lookUp(ctx, dbSession, r, page)
		if err != nil {
			return fmt.Errorf("look up %s: %w", page.Query, err)
		}
		if redirectURL != "" {
			response.Redirect(w, redirectURL, http.StatusFound)
			return nil
		}
	}
	if err := s.Templates.RenderPage(w, r, "lookup.html", page, http.StatusOK); err != nil {
		return fmt.Errorf("render the lookup page: %w", err)
	}
	return nil
}

// lookUp finds the actor or the object of page.Query for GetLookup, and sets the fields of
// page with the result. It returns the URL of the admin page of a saved actor or object,
// or "" when the result is not saved. A failed lookup sets page.Error and gives no error.
func lookUp(
	ctx context.Context, dbSession *database.Session, r *http.Request, page *templates.LookupPage,
) (string, error) {
	actor, object, err := lookup.Lookup(ctx, dbSession, page.Query)
	if err != nil {
		netErr, isNetErr := errors.AsType[net.Error](err)
		switch {
		case ctx.Err() != nil:
			return "", fmt.Errorf("run the lookup: %w", err)
		// A DNS error of urlcheck.CheckURL is not a timeout of an HTTP request. An HTTP
		// request wraps its error in a *url.Error.
		case isNetErr && netErr.Timeout() &&
			(errors.As(err, new(*url.Error)) || !errors.As(err, new(*net.DNSError))):
			page.Error = app.FetchErrorTypeTimeout
		case errors.As(err, new(*app.ObjectNotFoundError)),
			errors.As(err, new(*app.ObjectIsGoneError)):
			page.Error = app.FetchErrorTypeNotFound
		case errors.As(err, new(*app.ObjectUnavailableError)):
			page.Error = app.FetchErrorTypeUnauthorized
		default:
			slog.ErrorContext(ctx, "Failed to lookup "+page.Query, "err", err)
			page.Error = app.FetchErrorTypeInternalError
		}
		return "", nil
	}

	if actor != nil {
		// BUG(port): the lookup of the local actor gives a 500, because FetchActor
		// refuses its ID.
		_, err := app.FetchActor(ctx, dbSession, actor.APID(), false)
		switch {
		case errors.As(err, new(*app.ObjectNotFoundError)):
		case err != nil:
			return "", fmt.Errorf("check for the saved actor %s: %w", actor.APID(), err)
		default:
			return route.URL(r, route.AdminProfile) + "?actor_id=" + actor.APID(), nil
		}
		page.Actor = actor
		page.ActorsMetadata, err = app.GetActorsMetadata(ctx, dbSession, []app.BaseActor{actor})
		if err != nil {
			return "", fmt.Errorf("get the metadata of the actor %s: %w", actor.APID(), err)
		}
		return "", nil
	}

	// A Create activity can wrap an actor that has "attributedTo" or "actor". Then
	// lookup.Lookup gives the actor as an object, and the original tests its type.
	isActor, err := hasActorType(object)
	if err != nil {
		return "", fmt.Errorf("check the type of the found object: %w", err)
	}
	if isActor {
		apID, err := object.APID()
		if err != nil {
			return "", fmt.Errorf("read the ID of the wrapped actor: %w", err)
		}
		_, err = app.FetchActor(ctx, dbSession, apID, false)
		switch {
		case errors.As(err, new(*app.ObjectNotFoundError)):
			// BUG(port): the original shows the object with display_actor, which reads
			// display_name. A RemoteObject has no display_name, so the page is a 500.
			return "", fmt.Errorf("show the wrapped actor %s: the object is not an actor", apID)
		case err != nil:
			return "", fmt.Errorf("check for the saved wrapped actor %s: %w", apID, err)
		}
		return route.URL(r, route.AdminProfile) + "?actor_id=" + apID, nil
	}

	// Check if the object is in the inbox
	// BUG(port): an object without an "id" is a KeyError in the original.
	apID, err := object.APID()
	if err != nil {
		return "", fmt.Errorf("read the ID of the found object: %w", err)
	}
	requestedObject, err := app.GetAnyboxObjectByAPID(ctx, dbSession, apID)
	if err != nil {
		return "", fmt.Errorf("look up the saved object %s: %w", apID, err)
	}
	if requestedObject != nil {
		permalinkID, err := requestedObject.PermalinkID()
		if err != nil {
			return "", fmt.Errorf("make the permalink ID of the object %s: %w", apID, err)
		}
		return route.URL(r, route.AdminObject) + "?ap_id=" + apID + "#" + permalinkID, nil
	}
	// TODO(post-parity): show an activity as a decoration of the object that it wraps
	// (migration/post-parity/lookup-activities.md).
	page.Object = object
	page.ActorsMetadata, err = app.GetActorsMetadata(
		ctx, dbSession, []app.BaseActor{object.Actor()})
	if err != nil {
		return "", fmt.Errorf("get the metadata of the actor of %s: %w", apID, err)
	}
	return "", nil
}

// hasActorType reports whether the first type of object is the type of an actor. It
// returns an error when object has no "type" or an empty list of types, as the original
// does.
func hasActorType(object *app.RemoteObject) (bool, error) {
	rawType, ok := object.ObjectData["type"]
	if !ok {
		return false, fmt.Errorf("no type in %v", app.RawObject(object.ObjectData))
	}
	apTypes := app.AsList(rawType)
	if len(apTypes) == 0 {
		return false, fmt.Errorf("empty type list in %v", app.RawObject(object.ObjectData))
	}
	// A first type that is not a string is equal to no name of a type.
	apType, _ := apTypes[0].(string)
	return slices.Contains(app.ActorTypes, apType), nil
}

// AdminNew serves GET /admin/new, the page where the admin writes a post. It reads these
// query parameters:
//
//   - "in_reply_to" is the ID of the object that the post answers. AdminNew fetches and
//     saves an unknown object. It puts the handles of the author and of the mentioned
//     actors in the content, and copies the content warning.
//   - "with_content" is the first text of a post that is not a reply.
//   - "with_visibility" is the name of the selected visibility.
//
// The original also accepts "query", which it does not read.
//
// It returns an error when the object to answer cannot be fetched, saved or found, and
// when its summary is not a string. It also returns an error when a mention has no name,
// and when the fetch of the first mentioned actor fails. The errors of the database and of the templates come back too.
func (s *Server) AdminNew(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	dbSession := database.SessionFromContext(ctx)

	query := r.URL.Query()
	inReplyTo := form.Last(query, "in_reply_to")
	withContent := form.Last(query, "with_content")
	withVisibility := form.Last(query, "with_visibility")

	content := ""
	contentWarning := ""
	var inReplyToObject app.AnyboxObject
	if inReplyTo != "" {
		var err error
		inReplyToObject, err = app.GetAnyboxObjectByAPID(ctx, dbSession, inReplyTo)
		if err != nil {
			return fmt.Errorf("look up the object to answer %s: %w", inReplyTo, err)
		}
		if inReplyToObject == nil {
			slog.InfoContext(ctx, "Saving unknwown object "+inReplyTo)
			rawObject, err := app.Fetch(ctx, inReplyTo, nil, false)
			if err != nil {
				return fmt.Errorf("fetch the object to answer %s: %w", inReplyTo, err)
			}
			if _, err := app.SaveObjectToInbox(ctx, dbSession, rawObject); err != nil {
				return fmt.Errorf("save the object to answer %s: %w", inReplyTo, err)
			}
			if err := dbSession.Commit(ctx); err != nil {
				return fmt.Errorf("commit the object to answer %s: %w", inReplyTo, err)
			}
			inReplyToObject, err = app.GetAnyboxObjectByAPID(ctx, dbSession, inReplyTo)
			if err != nil {
				return fmt.Errorf("load the saved object to answer %s: %w", inReplyTo, err)
			}
		}

		// Add mentions to the initial note content
		if inReplyToObject == nil {
			// BUG(port): when the ID of the fetched object is not inReplyTo, the saved
			// object is not found, and the client gets a 500.
			return fmt.Errorf("Unknown object in_reply_to=%q", inReplyTo)
		}
		if inReplyToObject.Actor().APID() != app.LocalActor.APID() {
			content += inReplyToObject.Actor().Handle() + " "
		}
		var mentionedActor *app.Actor
		for _, tag := range inReplyToObject.Tags() {
			if tag["type"] != "Mention" {
				continue
			}
			name, ok := tag["name"]
			if !ok {
				// BUG(port): a mention without a "name" is a KeyError in the original.
				return fmt.Errorf("read the name of a mention of %s: no name in %v", inReplyTo, tag)
			}
			if name == app.LocalActor.Handle() {
				continue
			}
			var actor *app.Actor
			var err error
			if href, ok := tag["href"].(string); ok {
				actor, err = app.FetchActor(ctx, dbSession, href, true)
			} else {
				err = fmt.Errorf("read the href of a mention: %v is not a string", tag["href"])
			}
			if err != nil {
				// BUG(port): the log line of the original names the actor of the mention
				// before. Without such an actor, the log line fails, and the client gets
				// a 500.
				if ctx.Err() != nil || mentionedActor == nil {
					return fmt.Errorf("look up the mentioned actor %v: %w", tag["href"], err)
				}
				slog.ErrorContext(ctx, "Failed to lookup "+mentionedActor.APID(), "err", err)
				continue
			}
			mentionedActor = actor
			content += mentionedActor.Handle() + " "
		}

		// Copy the content warning if any
		if inReplyToObject.APObject().Truthy("summary") {
			summary, err := inReplyToObject.Summary()
			if err != nil {
				return fmt.Errorf("read the content warning of %s: %w", inReplyTo, err)
			}
			contentWarning = *summary
		}
	} else if withContent != "" {
		content += withContent + " "
	}

	visibilityChoices := []templates.VisibilityChoice{}
	for _, v := range []app.VisibilityEnum{
		app.VisibilityPublic, app.VisibilityUnlisted, app.VisibilityFollowersOnly,
		app.VisibilityDirect,
	} {
		visibilityChoices = append(visibilityChoices,
			templates.VisibilityChoice{Name: v, DisplayName: v.GetDisplayName()})
	}
	customEmojis := []templates.CustomEmoji{}
	for _, dat := range emoji.EmojisByName {
		name, nameOK := dat["name"].(string)
		icon, _ := dat["icon"].(map[string]any)
		iconURL, urlOK := icon["url"].(string)
		if !nameOK || !urlOK {
			return fmt.Errorf("read the custom emoji %v: no name or no icon URL", dat)
		}
		customEmojis = append(customEmojis, templates.CustomEmoji{Name: name, URL: iconURL})
	}
	slices.SortStableFunc(customEmojis, func(a, b templates.CustomEmoji) int {
		return strings.Compare(a.Name, b.Name)
	})

	err := s.Templates.RenderPage(w, r, "admin_new.html", &templates.AdminNewPage{
		InReplyToObject:   inReplyToObject,
		Content:           content,
		ContentWarning:    contentWarning,
		VisibilityChoices: visibilityChoices,
		Visibility:        withVisibility,
		Emojis:            strings.Split(config.Emojis, " "),
		CustomEmojis:      customEmojis,
	}, http.StatusOK)
	if err != nil {
		return fmt.Errorf("render the new post page: %w", err)
	}
	return nil
}

// AdminBookmarks serves GET /admin/bookmarks. It shows the 20 newest bookmarked objects
// of the inbox that are not deleted. It reads nothing from the request. It returns the
// errors of the database and of the templates.
func (s *Server) AdminBookmarks(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	dbSession := database.SessionFromContext(ctx)

	// TODO: support pagination
	stream, err := app.ScanInboxObjects(dbSession.Query(ctx,
		app.SelectInboxObject+`WHERE inbox.ap_type IN (SELECT value FROM json_each(?))
			AND inbox.is_bookmarked IS 1 AND inbox.is_deleted IS 0
			ORDER BY inbox.ap_published_at DESC LIMIT 20`,
		[]string{"Note", "Article", "Video", "Announce"}))
	if err != nil {
		return fmt.Errorf("query the bookmarked objects: %w", err)
	}
	if err := loadInboxObjectsForPage(ctx, dbSession, stream); err != nil {
		return fmt.Errorf("load the relations of the bookmarks: %w", err)
	}
	err = s.Templates.RenderPage(w, r, "admin_stream.html",
		&templates.AdminStreamPage{Stream: stream}, http.StatusOK)
	if err != nil {
		return fmt.Errorf("render the bookmarks page: %w", err)
	}
	return nil
}

// loadInboxObjectsForPage loads the relations that a page shows for each object of
// inboxObjects: the relations of LoadInboxObjectRelations, the actor of a shared object
// of the inbox, and the attachments of a shared object of the outbox.
//
// PERF(port): load the relations in the query of the objects, as the joinedload of the
// original does.
func loadInboxObjectsForPage(
	ctx context.Context, dbSession *database.Session, inboxObjects []*app.InboxObject,
) error {
	for _, inboxObject := range inboxObjects {
		if err := app.LoadInboxObjectRelations(ctx, dbSession, inboxObject); err != nil {
			return fmt.Errorf("load the relations of %s: %w", inboxObject.APIDColumn, err)
		}
		if related := inboxObject.RelatesToInboxObject; related != nil {
			var err error
			related.ActorRelation, err = app.ActorByID(ctx, dbSession, related.ActorID)
			if err != nil {
				return fmt.Errorf("load the actor of the object that %s shares: %w",
					inboxObject.APIDColumn, err)
			}
		}
		if related := inboxObject.RelatesToOutboxObject; related != nil {
			if err := app.LoadOutboxObjectAttachments(ctx, dbSession, related); err != nil {
				return fmt.Errorf("load the attachments of the object that %s shares: %w",
					inboxObject.APIDColumn, err)
			}
		}
	}
	return nil
}

// AdminStream serves GET /admin/stream. It shows the newest 20 objects of the inbox that
// are not deleted and not hidden from the stream. The "cursor" query parameter selects
// the objects that are older than its time. An empty or missing cursor selects the newest
// objects.
//
// It returns an error when the cursor does not decode. It also returns the errors of the
// database and of the template. It panics when an actor of a "Follow" has no ID.
func (s *Server) AdminStream(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	dbSession := database.SessionFromContext(ctx)

	publishedBefore, err := cursorTime(r)
	if err != nil {
		return fmt.Errorf("read the cursor of the stream: %w", err)
	}
	const where = `WHERE inbox.is_hidden_from_stream IS 0 AND inbox.is_deleted IS 0
		AND inbox.ap_published_at < ?`
	var remainingCount int64
	err = dbSession.QueryRow(ctx, []any{&remainingCount},
		"SELECT count(inbox.id) FROM inbox "+where, publishedBefore)
	if err != nil {
		return fmt.Errorf("count the objects of the stream: %w", err)
	}
	inbox, err := app.ScanInboxObjects(dbSession.Query(ctx,
		app.SelectInboxObject+where+" ORDER BY inbox.ap_published_at DESC LIMIT ?",
		publishedBefore, inboxPageSize))
	if err != nil {
		return fmt.Errorf("select the objects of the stream: %w", err)
	}
	if err := s.renderInboxPage(w, r, inbox, remainingCount, false); err != nil {
		return fmt.Errorf("render the stream: %w", err)
	}
	return nil
}

// AdminInbox serves GET /admin/inbox. It shows the newest 20 activities and objects of
// the inbox that are not deleted and not transient. It leaves out the types of activity
// that only change another object, such as "Accept" and "Delete".
//
// The "filter_by" query parameter selects one type, and it can be any string. The
// "cursor" query parameter selects the rows that are older than its time. An empty value
// of these parameters is the same as a missing one.
//
// It returns an error when the cursor does not decode. It also returns the errors of the
// database and of the template. It panics when an actor of a "Follow" has no ID.
func (s *Server) AdminInbox(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	dbSession := database.SessionFromContext(ctx)

	publishedBefore, err := cursorTime(r)
	if err != nil {
		return fmt.Errorf("read the cursor of the inbox: %w", err)
	}
	// The filter is part of the constant query (ADR 0044), and "" selects all types.
	const where = `WHERE inbox.ap_type NOT IN (SELECT value FROM json_each(?))
			AND inbox.is_deleted IS 0 AND inbox.is_transient IS 0
			AND (? = '' OR inbox.ap_type = ?)
			AND inbox.ap_published_at < ?`
	filterBy := form.Last(r.URL.Query(), "filter_by")
	args := []any{
		[]string{
			"Accept",
			"Delete",
			"Create",
			"Update",
			"Undo",
			"Read",
			"Reject",
			"Add",
			"Remove",
			"EmojiReact",
		},
		filterBy, filterBy,
		publishedBefore,
	}
	var remainingCount int64
	err = dbSession.QueryRow(ctx, []any{&remainingCount},
		"SELECT count(inbox.id) FROM inbox "+where, args...)
	if err != nil {
		return fmt.Errorf("count the rows of the inbox: %w", err)
	}
	inbox, err := app.ScanInboxObjects(dbSession.Query(ctx,
		app.SelectInboxObject+where+" ORDER BY inbox.ap_published_at DESC LIMIT ?",
		append(args, inboxPageSize)...))
	if err != nil {
		return fmt.Errorf("select the rows of the inbox: %w", err)
	}
	if err := s.renderInboxPage(w, r, inbox, remainingCount, true); err != nil {
		return fmt.Errorf("render the inbox: %w", err)
	}
	return nil
}

// inboxPageSize is the count of rows on a page of AdminStream and AdminInbox.
const inboxPageSize = 20

// renderInboxPage writes the page admin_inbox.html for AdminStream and AdminInbox. inbox
// are the rows of the page, the newest first. remainingCount is the count of the rows
// from the first row of the page to the end. showFilters shows the links that filter the
// rows by type. renderInboxPage loads the relations of the rows that the page shows.
//
// It returns the errors of the database and of the template. It panics when an actor of
// a "Follow" has no ID.
func (s *Server) renderInboxPage(
	w http.ResponseWriter, r *http.Request, inbox []*app.InboxObject, remainingCount int64,
	showFilters bool,
) error {
	ctx := r.Context()
	dbSession := database.SessionFromContext(ctx)

	if err := loadInboxObjectsForPage(ctx, dbSession, inbox); err != nil {
		return fmt.Errorf("load the relations of the rows: %w", err)
	}
	page := &templates.AdminInboxPage{Inbox: inbox, ShowFilters: showFilters}
	if len(inbox) > 0 && remainingCount > inboxPageSize {
		page.NextCursor = pagination.EncodeCursor(inbox[len(inbox)-1].APPublishedAtColumn)
	}
	followActors := []app.BaseActor{}
	for _, inboxObject := range inbox {
		if inboxObject.APTypeColumn == "Follow" {
			followActors = append(followActors, inboxObject.Actor())
		}
	}
	var err error
	page.ActorsMetadata, err = app.GetActorsMetadata(ctx, dbSession, followActors)
	if err != nil {
		return fmt.Errorf("get the metadata of the actors of the rows: %w", err)
	}
	if err := s.Templates.RenderPage(w, r, "admin_inbox.html", page, http.StatusOK); err != nil {
		return fmt.Errorf("write the page of the rows: %w", err)
	}
	return nil
}

// cursorTime returns the time of the "cursor" query parameter of r. A page shows the rows
// that are older than this time. Without a cursor, it returns the last time that a
// datetime of Python can hold, which is after the time of each row. So the query of the
// first page is the same as the query of the next pages.
//
// It returns an error when the cursor does not decode.
//
// BUG(port): as in the original, a bad cursor gives a 500.
func cursorTime(r *http.Request) (time.Time, error) {
	cursor := form.Last(r.URL.Query(), "cursor")
	if cursor == "" {
		return time.Date(9999, time.December, 31, 23, 59, 59, 999999000, time.UTC), nil
	}
	t, err := pagination.DecodeCursor(cursor)
	if err != nil {
		return time.Time{}, fmt.Errorf("decode the cursor %q: %w", cursor, err)
	}
	return t, nil
}

// AdminDirectMessages serves GET /admin/direct_messages. It shows each thread of direct
// messages with its last message and its actors, the newest thread first. A thread holds
// the direct messages of the inbox and of the outbox that have the same context. The route
// shows all threads on one page, and ignores the "cursor" query parameter.
//
// It returns the errors of the database and of the template. When it reads the mentions of
// a message, a tag without "type" is also an error. A mention without "href" is an error
// too.
func (s *Server) AdminDirectMessages(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	dbSession := database.SessionFromContext(ctx)

	// The process to build the threads of direct messages is complex in terms of queries.
	// But it does not need more tables to index and manage the threads.

	// A conversation is the data of one thread. The dates are the text of the database,
	// which has one fixed width. So the order of the text is the order of the time, and
	// "" is before each date (datetime.min in the original).
	type conversation struct {
		actorIDs             []int64
		count                int64
		mostRecentFromInbox  string
		mostRecentFromOutbox string
	}
	// Build a "threads index" by combining objects from the inbox and outbox.
	convos := map[string]*conversation{}
	convoOf := func(apContext string) *conversation {
		if convos[apContext] == nil {
			convos[apContext] = &conversation{}
		}
		return convos[apContext]
	}

	inboxConvos, err := dbSession.Query(ctx,
		`SELECT inbox.ap_context, inbox.actor_id, count(1), max(inbox.ap_published_at)
		FROM inbox
		WHERE inbox.visibility = ? AND inbox.ap_context IS NOT NULL
			-- Skip transient objects, such as replies to a poll.
			AND inbox.is_transient IS 0
			AND inbox.is_deleted IS 0
		GROUP BY inbox.ap_context, inbox.actor_id`, app.VisibilityDirect)
	if err != nil {
		return fmt.Errorf("query the threads of the inbox: %w", err)
	}
	defer inboxConvos.Close()
	for inboxConvos.Next() {
		var apContext, mostRecentDate string
		var actorID, count int64
		if err := inboxConvos.Scan(&apContext, &actorID, &count, &mostRecentDate); err != nil {
			return fmt.Errorf("scan a thread of the inbox: %w", err)
		}
		convo := convoOf(apContext)
		// The GROUP BY gives each actor one time, so the slice is a set.
		convo.actorIDs = append(convo.actorIDs, actorID)
		convo.count += count
		convo.mostRecentFromInbox = max(mostRecentDate, convo.mostRecentFromInbox)
	}
	if err := inboxConvos.Err(); err != nil {
		return fmt.Errorf("read the threads of the inbox: %w", err)
	}
	if err := inboxConvos.Close(); err != nil {
		return fmt.Errorf("close the query of the threads of the inbox: %w", err)
	}

	outboxConvos, err := dbSession.Query(ctx,
		`SELECT outbox.ap_context, count(1), max(outbox.ap_published_at) FROM outbox
		WHERE outbox.visibility = ? AND outbox.ap_context IS NOT NULL
			-- Skip transient objects, such as replies to a poll.
			AND outbox.is_transient IS 0
			AND outbox.is_deleted IS 0
		GROUP BY outbox.ap_context`, app.VisibilityDirect)
	if err != nil {
		return fmt.Errorf("query the threads of the outbox: %w", err)
	}
	defer outboxConvos.Close()
	for outboxConvos.Next() {
		var apContext, mostRecentDate string
		var count int64
		if err := outboxConvos.Scan(&apContext, &count, &mostRecentDate); err != nil {
			return fmt.Errorf("scan a thread of the outbox: %w", err)
		}
		convo := convoOf(apContext)
		convo.count += count
		convo.mostRecentFromOutbox = max(mostRecentDate, convo.mostRecentFromOutbox)
	}
	if err := outboxConvos.Err(); err != nil {
		return fmt.Errorf("read the threads of the outbox: %w", err)
	}
	if err := outboxConvos.Close(); err != nil {
		return fmt.Errorf("close the query of the threads of the outbox: %w", err)
	}

	// Fetch the latest object of each thread. Each condition is a pair of a context and a
	// date.
	convosWithLastFromInbox := [][]string{}
	convosWithLastFromOutbox := [][]string{}
	for apContext, convo := range convos {
		if convo.mostRecentFromInbox > convo.mostRecentFromOutbox {
			convosWithLastFromInbox = append(convosWithLastFromInbox,
				[]string{apContext, convo.mostRecentFromInbox})
		} else {
			convosWithLastFromOutbox = append(convosWithLastFromOutbox,
				[]string{apContext, convo.mostRecentFromOutbox})
		}
	}
	lastFromInbox := []*app.InboxObject{}
	if len(convosWithLastFromInbox) > 0 {
		lastFromInbox, err = app.ScanInboxObjects(dbSession.Query(ctx,
			app.SelectInboxObject+`WHERE (inbox.ap_context, inbox.ap_published_at) IN
				(SELECT value ->> 0, value ->> 1 FROM json_each(?))`,
			convosWithLastFromInbox))
		if err != nil {
			return fmt.Errorf("select the last messages of the inbox: %w", err)
		}
		for _, inboxObject := range lastFromInbox {
			// PERF(port): join the actor in the query of the messages, as the joinedload does.
			inboxObject.ActorRelation, err = app.ActorByID(ctx, dbSession, inboxObject.ActorID)
			if err != nil {
				return fmt.Errorf("load the actor of the message %s: %w",
					inboxObject.APIDColumn, err)
			}
		}
	}
	lastFromOutbox := []*app.OutboxObject{}
	if len(convosWithLastFromOutbox) > 0 {
		lastFromOutbox, err = app.ScanOutboxObjects(dbSession.Query(ctx,
			app.SelectOutboxObject+`WHERE (outbox.ap_context, outbox.ap_published_at) IN
				(SELECT value ->> 0, value ->> 1 FROM json_each(?))`,
			convosWithLastFromOutbox))
		if err != nil {
			return fmt.Errorf("select the last messages of the outbox: %w", err)
		}
		for _, outboxObject := range lastFromOutbox {
			if err := app.LoadOutboxObjectAttachments(ctx, dbSession, outboxObject); err != nil {
				return fmt.Errorf("load the attachments of the message %s: %w",
					outboxObject.APIDColumn, err)
			}
		}
	}

	// Build the template response.
	anyboxObjects := []app.AnyboxObject{}
	for _, inboxObject := range lastFromInbox {
		anyboxObjects = append(anyboxObjects, inboxObject)
	}
	for _, outboxObject := range lastFromOutbox {
		anyboxObjects = append(anyboxObjects, outboxObject)
	}
	slices.SortStableFunc(anyboxObjects, func(a, b app.AnyboxObject) int {
		// A saved object reads the time from its column, so there is no error.
		aPublishedAt, _, _ := a.APPublishedAt()
		bPublishedAt, _, _ := b.APPublishedAt()
		return bPublishedAt.Compare(aPublishedAt)
	})
	threads := []templates.DirectMessageThread{}
	for _, anyboxObject := range anyboxObjects {
		// A saved object reads the context from its column, so there is no error. The
		// queries select no object without a context.
		apContext, _ := anyboxObject.APContext()
		convo := convos[*apContext]

		// The order of the IDs is the order of the rows of the query of the original.
		slices.Sort(convo.actorIDs)
		actors := []*app.Actor{}
		for _, actorID := range convo.actorIDs {
			// PERF(port): select all the actors of the thread in one query.
			actor, err := app.ActorByID(ctx, dbSession, actorID)
			if err != nil {
				return fmt.Errorf("select the actor %d of the thread %s: %w",
					actorID, *apContext, err)
			}
			if actor != nil {
				actors = append(actors, actor)
			}
		}
		// If this message from the outbox starts a thread with no replies, look at the
		// mentions.
		if len(actors) == 0 && anyboxObject.IsFromOutbox() {
			mentionIDs := []string{}
			for _, mention := range anyboxObject.Tags() {
				// BUG(port): as in the original, a tag without "type" gives a 500.
				tagType, ok := mention["type"]
				if !ok {
					return fmt.Errorf("read a tag of the thread %s: no type", *apContext)
				}
				if tagType != "Mention" {
					continue
				}
				// BUG(port): as in the original, a mention without "href" gives a 500.
				rawHref, ok := mention["href"]
				if !ok {
					return fmt.Errorf("read a mention of the thread %s: no href", *apContext)
				}
				// An href that is not a string matches no actor in the original.
				if href, ok := rawHref.(string); ok {
					mentionIDs = append(mentionIDs, href)
				}
			}
			// The query of the original gives each actor one time, in the order of its
			// ap_id.
			slices.Sort(mentionIDs)
			for _, mentionID := range slices.Compact(mentionIDs) {
				// PERF(port): select all the mentioned actors in one query.
				actor, err := app.OneActorOrNil(dbSession.Query(ctx,
					app.SelectActor+"WHERE actor.ap_id = ?", mentionID))
				if err != nil {
					return fmt.Errorf("select the mentioned actor %s: %w", mentionID, err)
				}
				if actor != nil {
					actors = append(actors, actor)
				}
			}
		}
		threads = append(threads, templates.DirectMessageThread{
			Object: anyboxObject,
			Actors: actors,
		})
	}

	err = s.Templates.RenderPage(w, r, "admin_direct_messages.html",
		&templates.AdminDirectMessagesPage{Threads: threads}, http.StatusOK)
	if err != nil {
		return fmt.Errorf("render the direct messages: %w", err)
	}
	return nil
}

// AdminOutbox serves GET /admin/outbox. It shows 20 activities and objects of the local
// actor at most, the newest first. It does not show an "Accept", a "Delete", an "Update",
// a deleted object or a transient object.
//
// The query parameter "filter_by" keeps one ap_type only. The query parameter "cursor"
// keeps the rows that are older than the cursor. An empty value of these parameters is
// the same as a missing value. It returns an error when "cursor" does not decode, when
// the page does not render, and the errors of the database.
func (s *Server) AdminOutbox(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	dbSession := database.SessionFromContext(ctx)

	publishedBefore, err := cursorTime(r)
	if err != nil {
		return fmt.Errorf("read the cursor of the outbox page: %w", err)
	}
	// The filter is part of the constant query (ADR 0044), and "" selects all types.
	const where = `WHERE outbox.ap_type NOT IN ('Accept', 'Delete', 'Update')
			AND outbox.is_deleted IS 0 AND outbox.is_transient IS 0
			AND (? = '' OR outbox.ap_type = ?)
			AND outbox.ap_published_at < ?`
	filterBy := form.Last(r.URL.Query(), "filter_by")
	var remainingCount int64
	err = dbSession.QueryRow(ctx, []any{&remainingCount},
		"SELECT count(outbox.id) FROM outbox "+where, filterBy, filterBy, publishedBefore)
	if err != nil {
		return fmt.Errorf("count the rows of the outbox page: %w", err)
	}
	const pageSize = 20
	outbox, err := app.ScanOutboxObjects(dbSession.Query(ctx,
		app.SelectOutboxObject+where+" ORDER BY outbox.ap_published_at DESC LIMIT ?",
		filterBy, filterBy, publishedBefore, pageSize))
	if err != nil {
		return fmt.Errorf("load the rows of the outbox page: %w", err)
	}

	// PERF(port): load the relations in the query of the rows, as the joinedload of the
	// original does.
	for _, outboxObject := range outbox {
		if outboxObject.RelatesToInboxObjectID != nil {
			related, err := app.ScanInboxObjects(dbSession.Query(ctx,
				app.SelectInboxObject+"WHERE inbox.id = ?", outboxObject.RelatesToInboxObjectID))
			if err != nil {
				return fmt.Errorf("load the related inbox object of the outbox row %d: %w",
					outboxObject.ID, err)
			}
			if len(related) > 0 {
				outboxObject.RelatesToInboxObject = related[0]
				related[0].ActorRelation, err = app.ActorByID(ctx, dbSession, related[0].ActorID)
				if err != nil {
					return fmt.Errorf("load the actor of the related object of the outbox row %d: %w",
						outboxObject.ID, err)
				}
			}
		}
		if outboxObject.RelatesToOutboxObjectID != nil {
			related, err := app.ScanOutboxObjects(dbSession.Query(ctx,
				app.SelectOutboxObject+"WHERE outbox.id = ?", outboxObject.RelatesToOutboxObjectID))
			if err != nil {
				return fmt.Errorf("load the related outbox object of the outbox row %d: %w",
					outboxObject.ID, err)
			}
			if len(related) > 0 {
				outboxObject.RelatesToOutboxObject = related[0]
				if err := app.LoadOutboxObjectAttachments(ctx, dbSession, related[0]); err != nil {
					return fmt.Errorf("load the attachments of the related object of the outbox "+
						"row %d: %w", outboxObject.ID, err)
				}
			}
		}
		if outboxObject.RelatesToActorID != nil {
			outboxObject.RelatesToActor, err = app.ActorByID(ctx, dbSession,
				*outboxObject.RelatesToActorID)
			if err != nil {
				return fmt.Errorf("load the related actor of the outbox row %d: %w",
					outboxObject.ID, err)
			}
		}
		if err := app.LoadOutboxObjectAttachments(ctx, dbSession, outboxObject); err != nil {
			return fmt.Errorf("load the attachments of the outbox row %d: %w",
				outboxObject.ID, err)
		}
	}

	page := &templates.AdminOutboxPage{Outbox: outbox}
	if len(outbox) > 0 && remainingCount > pageSize {
		page.NextCursor = pagination.EncodeCursor(outbox[len(outbox)-1].APPublishedAtColumn)
	}
	relatedActors := []app.BaseActor{}
	for _, outboxObject := range outbox {
		if outboxObject.RelatesToActor != nil {
			relatedActors = append(relatedActors, outboxObject.RelatesToActor)
		}
	}
	page.ActorsMetadata, err = app.GetActorsMetadata(ctx, dbSession, relatedActors)
	if err != nil {
		return fmt.Errorf("get the metadata of the actors of the outbox page: %w", err)
	}
	if err := s.Templates.RenderPage(w, r, "admin_outbox.html", page, http.StatusOK); err != nil {
		return fmt.Errorf("render the outbox page: %w", err)
	}
	return nil
}

// GetNotifications serves GET /admin/notifications. It shows 20 notifications at most,
// the newest first. After it renders the page, it marks the notifications of the page as
// not new and commits. Then it writes the page.
//
// The query parameter "cursor" keeps the notifications that are older than the cursor. An
// empty value is the same as a missing value. It returns an error when "cursor" does not
// decode, when the page does not render, and the errors of the database.
func (s *Server) GetNotifications(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	dbSession := database.SessionFromContext(ctx)

	createdBefore, err := cursorTime(r)
	if err != nil {
		return fmt.Errorf("read the cursor of the notifications page: %w", err)
	}
	var remainingCount int64
	err = dbSession.QueryRow(ctx, []any{&remainingCount},
		`SELECT count(notifications.id) FROM notifications
		WHERE notifications.created_at < ?`, createdBefore)
	if err != nil {
		return fmt.Errorf("count the notifications of the page: %w", err)
	}
	const pageSize = 20
	rows, err := dbSession.Query(ctx,
		`SELECT notifications.id, notifications.created_at,
			notifications.notification_type, notifications.is_new, notifications.actor_id,
			notifications.outbox_object_id, notifications.inbox_object_id,
			notifications.webmention_id, notifications.is_accepted, notifications.is_rejected
		FROM notifications
		WHERE notifications.created_at < ?
		ORDER BY notifications.created_at DESC LIMIT ?`, createdBefore, pageSize)
	if err != nil {
		return fmt.Errorf("query the notifications of the page: %w", err)
	}
	defer rows.Close()
	notifications := []*app.Notification{}
	for rows.Next() {
		notif := &app.Notification{}
		err := rows.Scan(
			&notif.ID, database.Time(&notif.CreatedAt), &notif.NotificationType, &notif.IsNew,
			&notif.ActorID, &notif.OutboxObjectID, &notif.InboxObjectID, &notif.WebmentionID,
			&notif.IsAccepted, &notif.IsRejected,
		)
		if err != nil {
			return fmt.Errorf("scan a notification of the page: %w", err)
		}
		notifications = append(notifications, notif)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read the notifications of the page: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close the query of the notifications of the page: %w", err)
	}

	// PERF(port): load the relations in the query of the notifications, as the joinedload
	// of the original does.
	for _, notif := range notifications {
		if notif.ActorID != nil {
			notif.Actor, err = app.ActorByID(ctx, dbSession, *notif.ActorID)
			if err != nil {
				return fmt.Errorf("load the actor of the notification %d: %w", notif.ID, err)
			}
		}
		if notif.InboxObjectID != nil {
			inboxObjects, err := app.ScanInboxObjects(dbSession.Query(ctx,
				app.SelectInboxObject+"WHERE inbox.id = ?", notif.InboxObjectID))
			if err != nil {
				return fmt.Errorf("load the inbox object of the notification %d: %w",
					notif.ID, err)
			}
			if len(inboxObjects) > 0 {
				notif.InboxObject = inboxObjects[0]
				notif.InboxObject.ActorRelation, err = app.ActorByID(ctx, dbSession,
					notif.InboxObject.ActorID)
				if err != nil {
					return fmt.Errorf("load the actor of the object of the notification %d: %w",
						notif.ID, err)
				}
			}
		}
		if notif.OutboxObjectID != nil {
			outboxObjects, err := app.ScanOutboxObjects(dbSession.Query(ctx,
				app.SelectOutboxObject+"WHERE outbox.id = ?", notif.OutboxObjectID))
			if err != nil {
				return fmt.Errorf("load the outbox object of the notification %d: %w",
					notif.ID, err)
			}
			if len(outboxObjects) > 0 {
				notif.OutboxObject = outboxObjects[0]
				err := app.LoadOutboxObjectAttachments(ctx, dbSession, notif.OutboxObject)
				if err != nil {
					return fmt.Errorf("load the attachments of the notification %d: %w",
						notif.ID, err)
				}
			}
		}
		if notif.WebmentionID != nil {
			notif.Webmention, err = app.GetWebmentionByID(ctx, dbSession, *notif.WebmentionID)
			if err != nil {
				return fmt.Errorf("load the Webmention of the notification %d: %w", notif.ID, err)
			}
		}
	}

	actors := []app.BaseActor{}
	for _, notif := range notifications {
		if notif.Actor != nil {
			actors = append(actors, notif.Actor)
		}
	}
	actorsMetadata, err := app.GetActorsMetadata(ctx, dbSession, actors)
	if err != nil {
		return fmt.Errorf("get the metadata of the actors of the notifications page: %w", err)
	}
	var moreUnreadCount int64
	var nextCursor string

	if len(notifications) > 0 && remainingCount > pageSize {
		decodedNextCursor := notifications[len(notifications)-1].CreatedAt
		nextCursor = pagination.EncodeCursor(decodedNextCursor)

		// The page shows the number of unread notifications of the next pages next to
		// the link to them.
		err := dbSession.QueryRow(ctx, []any{&moreUnreadCount},
			`SELECT count(notifications.id) FROM notifications
				WHERE notifications.is_new IS 1 AND notifications.created_at < ?`,
			decodedNextCursor)
		if err != nil {
			return fmt.Errorf("count the unread notifications of the next pages: %w", err)
		}
	}

	// Render the template before we change the new flag on notifications. The original
	// sends the page after the commit, so a failed commit gives a 500.
	layout, err := templates.NewLayout(ctx, r)
	if err != nil {
		return fmt.Errorf("make the layout of the notifications page: %w", err)
	}
	var page bytes.Buffer
	err = s.Templates.Execute(&page, "notifications.html", templates.NotificationsPage{
		Layout:          layout,
		Notifications:   notifications,
		ActorsMetadata:  actorsMetadata,
		NextCursor:      nextCursor,
		MoreUnreadCount: moreUnreadCount,
	})
	if err != nil {
		return fmt.Errorf("render the notifications page: %w", err)
	}

	if slices.ContainsFunc(notifications, func(n *app.Notification) bool { return n.IsNew }) {
		for _, notif := range notifications {
			// SQLAlchemy writes only the rows that change.
			if !notif.IsNew {
				continue
			}
			notif.IsNew = false
			if err := dbSession.Update(ctx, notif, "is_new"); err != nil {
				return fmt.Errorf("mark the notification %d as not new: %w", notif.ID, err)
			}
		}
		if err := dbSession.Commit(ctx); err != nil {
			return fmt.Errorf("commit the new flags of the notifications: %w", err)
		}
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if _, err := page.WriteTo(w); err != nil {
		return fmt.Errorf("write the notifications page: %w", err)
	}
	return nil
}

// AdminObject serves GET /admin/object. It shows the saved object whose ActivityPub ID is
// the query parameter "ap_id", with the tree of its conversation.
//
// It returns a *form.ValidationError when the request has no "ap_id". It returns an
// *httperror.ServerError with the status 404 when there is no such object or the object is
// deleted. It also returns an error when the tree cannot be built or the page does not
// render, and the errors of the database.
func (s *Server) AdminObject(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	dbSession := database.SessionFromContext(ctx)

	apIDs := r.URL.Query()["ap_id"]
	if len(apIDs) == 0 {
		return &form.ValidationError{Errors: []form.FieldError{{
			Loc: []any{"query", "ap_id"}, Msg: "field required", Type: "value_error.missing",
		}}}
	}
	apID := apIDs[len(apIDs)-1]

	requestedObject, err := app.GetAnyboxObjectByAPID(ctx, dbSession, apID)
	if err != nil {
		return fmt.Errorf("get the object %s of the object page: %w", apID, err)
	}
	var isDeleted bool
	switch o := requestedObject.(type) {
	case *app.InboxObject:
		isDeleted = o.IsDeleted
	case *app.OutboxObject:
		isDeleted = o.IsDeleted
	}
	if requestedObject == nil || isDeleted {
		return &httperror.ServerError{
			Status: http.StatusNotFound, Detail: http.StatusText(http.StatusNotFound),
		}
	}

	repliesTree, err := app.GetRepliesTree(ctx, dbSession, requestedObject, true)
	if err != nil {
		return fmt.Errorf("get the replies tree of %s: %w", apID, err)
	}

	err = s.Templates.RenderPage(w, r, "object.html",
		&templates.ObjectPage{RepliesTree: repliesTree}, http.StatusOK)
	if err != nil {
		return fmt.Errorf("render the object page of %s: %w", apID, err)
	}
	return nil
}

// AdminProfile serves GET /admin/profile. It shows the saved actor whose ActivityPub ID
// is the query parameter "actor_id", with 20 of their posts and shares at most, the
// newest first. It does not show a deleted post.
//
// The query parameter "cursor" keeps the posts that are older than the cursor. An empty
// value is the same as a missing value. It returns a *form.ValidationError when the
// request has no "actor_id", and an *httperror.ServerError with the status 404 when no
// saved actor has this ID. It also returns an error when "cursor" does not decode or the
// page does not render, and the errors of the database.
func (s *Server) AdminProfile(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	dbSession := database.SessionFromContext(ctx)

	actorIDs := r.URL.Query()["actor_id"]
	if len(actorIDs) == 0 {
		return &form.ValidationError{Errors: []form.FieldError{{
			Loc: []any{"query", "actor_id"}, Msg: "field required", Type: "value_error.missing",
		}}}
	}
	actorID := actorIDs[len(actorIDs)-1]
	// TODO: show featured/pinned
	actor, err := app.OneActorOrNil(dbSession.Query(ctx,
		app.SelectActor+"WHERE actor.ap_id = ?", actorID))
	if err != nil {
		return fmt.Errorf("get the actor %s of the profile page: %w", actorID, err)
	}
	if actor == nil {
		return &httperror.ServerError{
			Status: http.StatusNotFound, Detail: http.StatusText(http.StatusNotFound),
		}
	}

	actorsMetadata, err := app.GetActorsMetadata(ctx, dbSession, []app.BaseActor{actor})
	if err != nil {
		return fmt.Errorf("get the metadata of the profile of %s: %w", actorID, err)
	}

	publishedBefore, err := cursorTime(r)
	if err != nil {
		return fmt.Errorf("read the cursor of the profile page: %w", err)
	}
	const where = `WHERE inbox.is_deleted IS 0 AND inbox.actor_id = ?
			AND inbox.ap_type IN ('Note', 'Article', 'Video', 'Page', 'Announce')
			AND inbox.ap_published_at < ?`
	var remainingCount int64
	err = dbSession.QueryRow(ctx, []any{&remainingCount},
		"SELECT count(inbox.id) FROM inbox "+where, actor.ID, publishedBefore)
	if err != nil {
		return fmt.Errorf("count the objects of the actor %s: %w", actorID, err)
	}
	const pageSize = 20
	inboxObjects, err := app.ScanInboxObjects(dbSession.Query(ctx,
		app.SelectInboxObject+where+" ORDER BY inbox.ap_published_at DESC LIMIT ?",
		actor.ID, publishedBefore, pageSize))
	if err != nil {
		return fmt.Errorf("load the objects of the actor %s: %w", actorID, err)
	}
	if err := loadInboxObjectsForPage(ctx, dbSession, inboxObjects); err != nil {
		return fmt.Errorf("load the relations of the objects of the actor %s: %w", actorID, err)
	}

	page := &templates.AdminProfilePage{
		ActorsMetadata: actorsMetadata,
		Actor:          actor,
		InboxObjects:   inboxObjects,
	}
	if len(inboxObjects) > 0 && remainingCount > pageSize {
		// BUG(port): the cursor holds created_at, but the query filters and sorts by
		// ap_published_at. The next page can skip rows or show them again.
		page.NextCursor = pagination.EncodeCursor(inboxObjects[len(inboxObjects)-1].CreatedAt)
	}
	if err := s.Templates.RenderPage(w, r, "admin_profile.html", page, http.StatusOK); err != nil {
		return fmt.Errorf("render the profile page of %s: %w", actorID, err)
	}
	return nil
}

// redirectAfterAction serves an action of the admin that takes one ID. It reads the
// required form fields field and "redirect_url", in this order. Then it runs action with
// the value of field, and redirects to "redirect_url" with the status 302.
//
// It returns the *httperror.ServerError of a body that does not parse, the
// *form.ValidationError of a missing field, and the error of action.
func redirectAfterAction(
	w http.ResponseWriter, r *http.Request, field string,
	action func(ctx context.Context, dbSession *database.Session, id string) error,
) error {
	fields := form.ParseFields(r)
	id := fields.Required(field)
	redirectURL := fields.Required("redirect_url")
	if err := fields.Err(); err != nil {
		return fmt.Errorf("read the form of %s: %w", r.URL.Path, err)
	}
	if err := action(r.Context(), database.SessionFromContext(r.Context()), id); err != nil {
		return fmt.Errorf("run %s for %s: %w", r.URL.Path, id, err)
	}
	response.Redirect(w, redirectURL, http.StatusFound)
	return nil
}

// AdminActionsForceDelete serves POST /admin/actions/force_delete. It marks an inbox
// object as deleted and undoes its side effects. It reads the form fields "ap_object_id"
// and "redirect_url", then redirects to redirect_url. It returns a *form.ValidationError
// for a missing or empty field. It returns an *httperror.ServerError with the status 400
// for a body that does not parse. It also returns an error when the inbox does not have
// the object. It returns the errors of app.RevertSideEffectForDeletedObject and of the
// database.
func (s *Server) AdminActionsForceDelete(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	dbSession := database.SessionFromContext(ctx)

	fields := form.ParseFields(r)
	apObjectID := fields.Required("ap_object_id")
	redirectURL := fields.Required("redirect_url")
	if err := fields.Err(); err != nil {
		return fmt.Errorf("read the form of /admin/actions/force_delete: %w", err)
	}

	apObjectToDelete, err := app.GetInboxObjectByAPID(ctx, dbSession, apObjectID)
	if err != nil {
		return fmt.Errorf("get the object %s to delete: %w", apObjectID, err)
	}
	if apObjectToDelete == nil {
		// BUG(port): an unknown ap_object_id gives a 500.
		return fmt.Errorf("Cannot find %s", apObjectID)
	}

	slog.InfoContext(ctx, fmt.Sprintf("Deleting %s/%s",
		apObjectToDelete.APTypeColumn, apObjectToDelete.APIDColumn))
	if err := app.RevertSideEffectForDeletedObject(
		ctx, dbSession, nil, apObjectToDelete, nil,
	); err != nil {
		return fmt.Errorf("revert the side effects of %s: %w", apObjectID, err)
	}
	apObjectToDelete.IsDeleted = true
	if err := dbSession.Update(ctx, apObjectToDelete, "is_deleted"); err != nil {
		return fmt.Errorf("mark %s as deleted by the admin: %w", apObjectID, err)
	}
	if err := dbSession.Commit(ctx); err != nil {
		return fmt.Errorf("commit the forced delete of %s: %w", apObjectID, err)
	}
	response.Redirect(w, redirectURL, http.StatusFound)
	return nil
}

// AdminActionsForceDeleteWebmention serves POST /admin/actions/force_delete_webmention.
// It marks a Webmention as deleted, and deletes its notifications. It counts again the
// Webmentions, the likes, the shares or the replies of the object that it mentions. It reads the form fields "webmention_id", an integer, and
// "redirect_url", then redirects to redirect_url. It returns a *form.ValidationError for
// a missing or empty field. It returns an *httperror.ServerError with the status 400 for
// a body that does not parse. It also returns a *form.ValidationError for a webmention_id
// that is not an integer. It returns an error when there is no such Webmention or it has
// no outbox object. It also returns the errors of handleWebmentionSideEffects, for example
// for a Webmention without a type, and the errors of the database.
func (s *Server) AdminActionsForceDeleteWebmention(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	dbSession := database.SessionFromContext(ctx)

	fields := form.ParseFields(r)
	webmentionID := fields.RequiredInt("webmention_id")
	redirectURL := fields.Required("redirect_url")
	if err := fields.Err(); err != nil {
		return fmt.Errorf("read the form of /admin/actions/force_delete_webmention: %w", err)
	}

	webmention, err := app.GetWebmentionByID(ctx, dbSession, webmentionID)
	if err != nil {
		return fmt.Errorf("get the Webmention %d to delete: %w", webmentionID, err)
	}
	if webmention == nil {
		// BUG(port): an unknown webmention_id gives a 500.
		return fmt.Errorf("Cannot find %d", webmentionID)
	}
	if webmention.OutboxObject == nil {
		return fmt.Errorf("Missing related outbox object for %d", webmentionID)
	}

	// TODO: move this
	slog.InfoContext(ctx, fmt.Sprintf("Deleting %d", webmentionID))
	webmention.IsDeleted = true
	if err := dbSession.Update(ctx, webmention, "is_deleted"); err != nil {
		return fmt.Errorf("mark the Webmention %d as deleted: %w", webmentionID, err)
	}

	if err := handleWebmentionSideEffects(
		ctx, dbSession, webmention, webmention.OutboxObject,
	); err != nil {
		return fmt.Errorf("revert the side effects of the Webmention %d: %w", webmentionID, err)
	}
	// Delete related notifications
	notifDeletionResult, err := dbSession.Exec(ctx,
		"DELETE FROM notifications WHERE notifications.webmention_id = ?", webmention.ID)
	if err != nil {
		return fmt.Errorf("delete the notifications of the Webmention %d: %w", webmentionID, err)
	}
	deletedCount, err := notifDeletionResult.RowsAffected()
	if err != nil {
		return fmt.Errorf("count the deleted notifications of the Webmention %d: %w",
			webmentionID, err)
	}
	slog.InfoContext(ctx, fmt.Sprintf("Deleted %d notifications", deletedCount))
	if err := dbSession.Commit(ctx); err != nil {
		return fmt.Errorf("commit the forced delete of the Webmention %d: %w", webmentionID, err)
	}
	response.Redirect(w, redirectURL, http.StatusFound)
	return nil
}

// AdminActionsFollow serves POST /admin/actions/follow. It sends a Follow to an actor. It
// reads the form fields "ap_actor_id" and "redirect_url", then redirects to redirect_url.
// It returns a *form.ValidationError for a missing or empty field. It returns an
// *httperror.ServerError with the status 400 for a body that does not parse. It also
// returns the errors of app.SendFollow.
func (s *Server) AdminActionsFollow(w http.ResponseWriter, r *http.Request) error {
	return redirectAfterAction(w, r, "ap_actor_id",
		func(ctx context.Context, dbSession *database.Session, apActorID string) error {
			slog.InfoContext(ctx, "Following "+apActorID)
			return app.SendFollow(ctx, dbSession, apActorID)
		})
}

// AdminActionsBlock serves POST /admin/actions/block. It blocks an actor. It reads the
// form fields "ap_actor_id" and "redirect_url", then redirects to redirect_url. It
// returns a *form.ValidationError for a missing or empty field. It returns an
// *httperror.ServerError with the status 400 for a body that does not parse. It also
// returns the errors of app.SendBlock.
func (s *Server) AdminActionsBlock(w http.ResponseWriter, r *http.Request) error {
	return redirectAfterAction(w, r, "ap_actor_id", app.SendBlock)
}

// AdminActionsUnblock serves POST /admin/actions/unblock. It removes the block of an
// actor. It reads the form fields "ap_actor_id" and "redirect_url", then redirects to
// redirect_url. It returns a *form.ValidationError for a missing or empty field. It
// returns an *httperror.ServerError with the status 400 for a body that does not parse.
// It also returns the errors of app.SendUnblock.
func (s *Server) AdminActionsUnblock(w http.ResponseWriter, r *http.Request) error {
	return redirectAfterAction(w, r, "ap_actor_id",
		func(ctx context.Context, dbSession *database.Session, apActorID string) error {
			slog.InfoContext(ctx, "Unblocking "+apActorID)
			return app.SendUnblock(ctx, dbSession, apActorID)
		})
}

// AdminActionsHideAnnounces serves POST /admin/actions/hide_announces. It hides the
// shares of an actor from the stream. It reads the form fields "ap_actor_id" and
// "redirect_url", then redirects to redirect_url. It returns a *form.ValidationError for
// a missing or empty field. It returns an *httperror.ServerError with the status 400 for
// a body that does not parse. It also returns the errors of app.FetchActor and of the
// database.
func (s *Server) AdminActionsHideAnnounces(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	dbSession := database.SessionFromContext(ctx)

	fields := form.ParseFields(r)
	apActorID := fields.Required("ap_actor_id")
	redirectURL := fields.Required("redirect_url")
	if err := fields.Err(); err != nil {
		return fmt.Errorf("read the form of /admin/actions/hide_announces: %w", err)
	}

	actor, err := app.FetchActor(ctx, dbSession, apActorID, true)
	if err != nil {
		return fmt.Errorf("fetch the actor %s to hide its shares: %w", apActorID, err)
	}
	actor.AreAnnouncesHiddenFromStream = true
	if err := dbSession.Update(ctx, actor, "are_announces_hidden_from_stream"); err != nil {
		return fmt.Errorf("hide the shares of %s: %w", apActorID, err)
	}
	if err := dbSession.Commit(ctx); err != nil {
		return fmt.Errorf("commit the hide of the shares of %s: %w", apActorID, err)
	}
	response.Redirect(w, redirectURL, http.StatusFound)
	return nil
}

// AdminActionsShowAnnounces serves POST /admin/actions/show_announces. It shows the
// shares of an actor in the stream again. It reads the form fields "ap_actor_id" and
// "redirect_url", then redirects to redirect_url. It returns a *form.ValidationError for
// a missing or empty field. It returns an *httperror.ServerError with the status 400 for
// a body that does not parse. It also returns the errors of app.FetchActor and of the
// database.
func (s *Server) AdminActionsShowAnnounces(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	dbSession := database.SessionFromContext(ctx)

	fields := form.ParseFields(r)
	apActorID := fields.Required("ap_actor_id")
	redirectURL := fields.Required("redirect_url")
	if err := fields.Err(); err != nil {
		return fmt.Errorf("read the form of /admin/actions/show_announces: %w", err)
	}

	actor, err := app.FetchActor(ctx, dbSession, apActorID, true)
	if err != nil {
		return fmt.Errorf("fetch the actor %s to show its shares: %w", apActorID, err)
	}
	actor.AreAnnouncesHiddenFromStream = false
	if err := dbSession.Update(ctx, actor, "are_announces_hidden_from_stream"); err != nil {
		return fmt.Errorf("show the shares of %s: %w", apActorID, err)
	}
	if err := dbSession.Commit(ctx); err != nil {
		return fmt.Errorf("commit the show of the shares of %s: %w", apActorID, err)
	}
	response.Redirect(w, redirectURL, http.StatusFound)
	return nil
}

// AdminActionsDelete serves POST /admin/actions/delete. It deletes a local object and
// sends a Delete. It reads the form fields "ap_object_id" and "redirect_url", then
// redirects to redirect_url. It returns a *form.ValidationError for a missing or empty
// field. It returns an *httperror.ServerError with the status 400 for a body that does
// not parse. It also returns the errors of app.SendDelete.
func (s *Server) AdminActionsDelete(w http.ResponseWriter, r *http.Request) error {
	return redirectAfterAction(w, r, "ap_object_id", app.SendDelete)
}

// AdminActionsAcceptIncomingFollow serves POST /admin/actions/accept_incoming_follow. It
// accepts the follow request of a notification. It reads the form fields
// "notification_id", an integer, and "redirect_url", then redirects to redirect_url. It
// returns a *form.ValidationError for a missing or empty field. It returns an
// *httperror.ServerError with the status 400 for a body that does not parse. It also
// returns a *form.ValidationError for a notification_id that is not an integer. It also
// returns the errors of app.SendAccept.
func (s *Server) AdminActionsAcceptIncomingFollow(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	dbSession := database.SessionFromContext(ctx)

	fields := form.ParseFields(r)
	notificationID := fields.RequiredInt("notification_id")
	redirectURL := fields.Required("redirect_url")
	if err := fields.Err(); err != nil {
		return fmt.Errorf("read the form of /admin/actions/accept_incoming_follow: %w", err)
	}

	if err := app.SendAccept(ctx, dbSession, notificationID); err != nil {
		return fmt.Errorf("accept the follow request of the notification %d: %w",
			notificationID, err)
	}
	response.Redirect(w, redirectURL, http.StatusFound)
	return nil
}

// AdminActionsRejectIncomingFollow serves POST /admin/actions/reject_incoming_follow. It
// rejects the follow request of a notification. It reads the form fields
// "notification_id", an integer, and "redirect_url", then redirects to redirect_url. It
// returns a *form.ValidationError for a missing or empty field. It returns an
// *httperror.ServerError with the status 400 for a body that does not parse. It also
// returns a *form.ValidationError for a notification_id that is not an integer. It also
// returns the errors of app.SendReject.
func (s *Server) AdminActionsRejectIncomingFollow(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	dbSession := database.SessionFromContext(ctx)

	fields := form.ParseFields(r)
	notificationID := fields.RequiredInt("notification_id")
	redirectURL := fields.Required("redirect_url")
	if err := fields.Err(); err != nil {
		return fmt.Errorf("read the form of /admin/actions/reject_incoming_follow: %w", err)
	}

	if err := app.SendReject(ctx, dbSession, notificationID); err != nil {
		return fmt.Errorf("reject the follow request of the notification %d: %w",
			notificationID, err)
	}
	response.Redirect(w, redirectURL, http.StatusFound)
	return nil
}

// AdminActionsLike serves POST /admin/actions/like. It likes an object. It reads the form
// fields "ap_object_id" and "redirect_url", then redirects to redirect_url. It returns a
// *form.ValidationError for a missing or empty field. It returns an
// *httperror.ServerError with the status 400 for a body that does not parse. It also
// returns the errors of app.SendLike.
func (s *Server) AdminActionsLike(w http.ResponseWriter, r *http.Request) error {
	return redirectAfterAction(w, r, "ap_object_id", app.SendLike)
}

// AdminActionsUndo serves POST /admin/actions/undo. It undoes a Follow, Like, Announce or
// Block. It reads the form fields "ap_object_id" and "redirect_url", then redirects to
// redirect_url. It returns a *form.ValidationError for a missing or empty field. It
// returns an *httperror.ServerError with the status 400 for a body that does not parse.
// It also returns the errors of app.SendUndo.
func (s *Server) AdminActionsUndo(w http.ResponseWriter, r *http.Request) error {
	return redirectAfterAction(w, r, "ap_object_id", app.SendUndo)
}

// AdminActionsAnnounce serves POST /admin/actions/announce. It shares an object with the
// followers. It reads the form fields "ap_object_id" and "redirect_url", then redirects
// to redirect_url. It returns a *form.ValidationError for a missing or empty field. It
// returns an *httperror.ServerError with the status 400 for a body that does not parse.
// It also returns the errors of app.SendAnnounce.
func (s *Server) AdminActionsAnnounce(w http.ResponseWriter, r *http.Request) error {
	return redirectAfterAction(w, r, "ap_object_id", app.SendAnnounce)
}

// AdminActionsBookmark serves POST /admin/actions/bookmark. It bookmarks an object. When
// the inbox does not have the object, it first fetches and saves it. It reads the form
// fields "ap_object_id" and "redirect_url", then redirects to redirect_url. It returns a
// *form.ValidationError for a missing or empty field. It returns an
// *httperror.ServerError with the status 400 for a body that does not parse. It also
// returns the errors of the fetch, of the save and of the database.
func (s *Server) AdminActionsBookmark(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	dbSession := database.SessionFromContext(ctx)

	fields := form.ParseFields(r)
	apObjectID := fields.Required("ap_object_id")
	redirectURL := fields.Required("redirect_url")
	if err := fields.Err(); err != nil {
		return fmt.Errorf("read the form of /admin/actions/bookmark: %w", err)
	}

	inboxObject, err := app.GetInboxObjectByAPID(ctx, dbSession, apObjectID)
	if err != nil {
		return fmt.Errorf("get the object %s to bookmark: %w", apObjectID, err)
	}
	if inboxObject == nil {
		slog.InfoContext(ctx, "Saving unknwown object "+apObjectID)
		rawObject, err := app.Fetch(ctx, apObjectID, nil, false)
		if err != nil {
			return fmt.Errorf("fetch the object %s to bookmark: %w", apObjectID, err)
		}
		inboxObject, err = app.SaveObjectToInbox(ctx, dbSession, rawObject)
		if err != nil {
			return fmt.Errorf("save the object %s to bookmark: %w", apObjectID, err)
		}
	}
	inboxObject.IsBookmarked = true
	if err := dbSession.Update(ctx, inboxObject, "is_bookmarked"); err != nil {
		return fmt.Errorf("bookmark %s: %w", apObjectID, err)
	}
	if err := dbSession.Commit(ctx); err != nil {
		return fmt.Errorf("commit the bookmark of %s: %w", apObjectID, err)
	}
	response.Redirect(w, redirectURL, http.StatusFound)
	return nil
}

// AdminActionsUnbookmark serves POST /admin/actions/unbookmark. It removes the bookmark
// of an inbox object. It reads the form fields "ap_object_id" and "redirect_url", then
// redirects to redirect_url. It returns a *form.ValidationError for a missing or empty
// field. It returns an *httperror.ServerError with the status 400 for a body that does
// not parse. It also returns an error when the inbox does not have the object, and the
// errors of the database.
func (s *Server) AdminActionsUnbookmark(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	dbSession := database.SessionFromContext(ctx)

	fields := form.ParseFields(r)
	apObjectID := fields.Required("ap_object_id")
	redirectURL := fields.Required("redirect_url")
	if err := fields.Err(); err != nil {
		return fmt.Errorf("read the form of /admin/actions/unbookmark: %w", err)
	}

	inboxObject, err := app.GetInboxObjectByAPID(ctx, dbSession, apObjectID)
	if err != nil {
		return fmt.Errorf("get the object %s to unbookmark: %w", apObjectID, err)
	}
	if inboxObject == nil {
		// BUG(port): an unknown ap_object_id gives a 500.
		return fmt.Errorf("Should never happen: unbookmark %s", apObjectID)
	}
	inboxObject.IsBookmarked = false
	if err := dbSession.Update(ctx, inboxObject, "is_bookmarked"); err != nil {
		return fmt.Errorf("unbookmark %s: %w", apObjectID, err)
	}
	if err := dbSession.Commit(ctx); err != nil {
		return fmt.Errorf("commit the unbookmark of %s: %w", apObjectID, err)
	}
	response.Redirect(w, redirectURL, http.StatusFound)
	return nil
}

// AdminActionsPin serves POST /admin/actions/pin. It pins a local object. It reads the
// form fields "ap_object_id" and "redirect_url", then redirects to redirect_url. It
// returns a *form.ValidationError for a missing or empty field. It returns an
// *httperror.ServerError with the status 400 for a body that does not parse. It also
// returns an error when the outbox does not have the object, and the errors of the
// database.
func (s *Server) AdminActionsPin(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	dbSession := database.SessionFromContext(ctx)

	fields := form.ParseFields(r)
	apObjectID := fields.Required("ap_object_id")
	redirectURL := fields.Required("redirect_url")
	if err := fields.Err(); err != nil {
		return fmt.Errorf("read the form of /admin/actions/pin: %w", err)
	}

	outboxObject, err := app.GetOutboxObjectByAPID(ctx, dbSession, apObjectID)
	if err != nil {
		return fmt.Errorf("get the object %s to pin: %w", apObjectID, err)
	}
	if outboxObject == nil {
		// BUG(port): an unknown ap_object_id gives a 500.
		return fmt.Errorf("Should never happen: pin %s", apObjectID)
	}
	outboxObject.IsPinned = true
	if err := dbSession.Update(ctx, outboxObject, "is_pinned"); err != nil {
		return fmt.Errorf("pin %s: %w", apObjectID, err)
	}
	if err := dbSession.Commit(ctx); err != nil {
		return fmt.Errorf("commit the pin of %s: %w", apObjectID, err)
	}
	response.Redirect(w, redirectURL, http.StatusFound)
	return nil
}

// AdminActionsUnpin serves POST /admin/actions/unpin. It removes the pin of a local
// object. It reads the form fields "ap_object_id" and "redirect_url", then redirects to
// redirect_url. It returns a *form.ValidationError for a missing or empty field. It
// returns an *httperror.ServerError with the status 400 for a body that does not parse.
// It also returns an error when the outbox does not have the object, and the errors of
// the database.
func (s *Server) AdminActionsUnpin(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	dbSession := database.SessionFromContext(ctx)

	fields := form.ParseFields(r)
	apObjectID := fields.Required("ap_object_id")
	redirectURL := fields.Required("redirect_url")
	if err := fields.Err(); err != nil {
		return fmt.Errorf("read the form of /admin/actions/unpin: %w", err)
	}

	outboxObject, err := app.GetOutboxObjectByAPID(ctx, dbSession, apObjectID)
	if err != nil {
		return fmt.Errorf("get the object %s to unpin: %w", apObjectID, err)
	}
	if outboxObject == nil {
		// BUG(port): an unknown ap_object_id gives a 500.
		return fmt.Errorf("Should never happen: unpin %s", apObjectID)
	}
	outboxObject.IsPinned = false
	if err := dbSession.Update(ctx, outboxObject, "is_pinned"); err != nil {
		return fmt.Errorf("unpin %s: %w", apObjectID, err)
	}
	if err := dbSession.Commit(ctx); err != nil {
		return fmt.Errorf("commit the unpin of %s: %w", apObjectID, err)
	}
	response.Redirect(w, redirectURL, http.StatusFound)
	return nil
}

// AdminActionsNew serves POST /admin/actions/new. It saves the uploads, publishes a new
// Note, Article or Question, and redirects to the page of the new object.
//
// It reads these form fields:
//   - "redirect_url" (required). The route does not use its value.
//   - "visibility" (required), the name of an app.VisibilityEnum.
//   - "content", "content_warning" and "in_reply_to" (optional text).
//   - "name" (optional text), which makes an Article.
//   - "is_sensitive" (optional boolean).
//   - "files" (optional uploads).
//   - "alt_<file name>", the alternative text of a file.
//   - "poll_type" (optional), which makes a Question.
//   - "poll_answer_1" to "poll_answer_4" and "poll_duration" (minutes), for a Question.
//
// It returns an *httperror.ServerError with the status 400 for a body that does not parse,
// and with the status 422 for an object without content. It returns a
// *form.ValidationError for a missing or invalid field.
//
// It returns another error for an unknown visibility. It also does so for a Question with
// fewer than 2 answers or without a valid duration. The failures of the uploads and of
// app.SendCreate give an error too.
func (s *Server) AdminActionsNew(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	dbSession := database.SessionFromContext(ctx)

	parseErr := r.ParseMultipartForm(form.MaxMemory)
	if parseErr != nil && !errors.Is(parseErr, http.ErrNotMultipart) {
		return &httperror.ServerError{
			Status: http.StatusBadRequest,
			Detail: "There was an error parsing the body",
		}
	}
	// Starlette gives the last value of a repeated field.
	formData := map[string]string{}
	for key, values := range r.PostForm {
		formData[key] = values[len(values)-1]
	}
	var files []*multipart.FileHeader
	if r.MultipartForm != nil {
		files = r.MultipartForm.File["files"]
	}

	var fieldErrors []form.FieldError
	// A part with an empty file name is in PostForm as "". It is an empty upload, not a
	// text value.
	for i, value := range r.PostForm["files"] {
		if value != "" || r.MultipartForm == nil {
			fieldErrors = append(fieldErrors, form.FieldError{
				Loc:  []any{"body", "files", i},
				Msg:  "Expected UploadFile, received: <class 'str'>",
				Type: "value_error",
			})
		}
	}
	redirectURL := formData["redirect_url"]
	if redirectURL == "" {
		fieldErrors = append(fieldErrors, form.FieldError{
			Loc: []any{"body", "redirect_url"}, Msg: "field required", Type: "value_error.missing",
		})
	}
	isSensitive := false
	switch strings.ToLower(formData["is_sensitive"]) {
	case "1", "on", "t", "true", "y", "yes":
		isSensitive = true
	case "", "0", "off", "f", "false", "n", "no":
	default:
		fieldErrors = append(fieldErrors, form.FieldError{
			Loc:  []any{"body", "is_sensitive"},
			Msg:  "value could not be parsed to a boolean",
			Type: "type_error.bool",
		})
	}
	visibility := formData["visibility"]
	if visibility == "" {
		fieldErrors = append(fieldErrors, form.FieldError{
			Loc: []any{"body", "visibility"}, Msg: "field required", Type: "value_error.missing",
		})
	}
	if len(fieldErrors) > 0 {
		return &form.ValidationError{Errors: fieldErrors}
	}

	content := formData["content"]
	contentWarning := formData["content_warning"]
	if content == "" && contentWarning == "" {
		return &httperror.ServerError{
			Status: http.StatusUnprocessableEntity,
			Detail: "Error: object must have a content",
		}
	}

	// Do like Mastodon, if there's only a CW with no content and some attachments,
	// swap the CW and the content
	if content == "" && contentWarning != "" && len(files)+len(r.PostForm["files"]) >= 1 {
		content = contentWarning
		isSensitive = true
		contentWarning = ""
	}

	if content == "" {
		return &httperror.ServerError{
			Status: http.StatusUnprocessableEntity,
			Detail: "Error: objec must have a content",
		}
	}

	// XXX: for some reason, no files restuls in an empty single file
	var uploads []app.UploadWithName
	if len(files) >= 1 {
		for _, f := range files {
			upload, err := app.SaveUpload(ctx, dbSession, f)
			if err != nil {
				return fmt.Errorf("save the upload %q of the new object: %w", f.Filename, err)
			}
			var alt *string
			if value, ok := formData["alt_"+f.Filename]; ok {
				alt = &value
			}
			uploads = append(uploads, app.UploadWithName{
				Upload: upload, Filename: f.Filename, Alt: alt,
			})
		}
	}

	apType := "Note"

	var pollDuration time.Duration
	var pollAnswers []string
	pollType := formData["poll_type"]
	name := formData["name"]
	if pollType != "" {
		apType = "Question"
		pollAnswers = []string{}
		for _, i := range []string{"1", "2", "3", "4"} {
			if answer := formData["poll_answer_"+i]; answer != "" {
				pollAnswers = append(pollAnswers, answer)
			}
		}

		if len(pollAnswers) < 2 {
			// BUG(port): bad form input gives a 500, and the saved uploads stay.
			return errors.New("Question must have at least 2 answers")
		}

		// BUG(port): a missing or invalid poll_duration gives a 500.
		minutes, err := strconv.Atoi(strings.TrimSpace(formData["poll_duration"]))
		if err != nil {
			return fmt.Errorf("parse the poll_duration of the new Question: %w", err)
		}
		pollDuration = time.Duration(minutes) * time.Minute
	} else if name != "" {
		apType = "Article"
	}

	switch app.VisibilityEnum(visibility) {
	case app.VisibilityPublic, app.VisibilityUnlisted, app.VisibilityFollowersOnly,
		app.VisibilityDirect:
	default:
		// BUG(port): an unknown visibility gives a 500 (KeyError in the original).
		return fmt.Errorf("read the visibility of the new %s: unknown name %q", apType, visibility)
	}
	opts := app.SendCreateOptions{
		IsSensitive:  contentWarning != "" || isSensitive,
		PollAnswers:  pollAnswers,
		PollDuration: pollDuration,
	}
	if contentWarning != "" {
		opts.ContentWarning = &contentWarning
	}
	if pollType != "" {
		opts.PollType = &pollType
	}
	if name != "" {
		opts.Name = &name
	}
	var inReplyTo *string
	if value := formData["in_reply_to"]; value != "" {
		inReplyTo = &value
	}
	publicID, _, err := app.SendCreate(
		ctx, dbSession, apType, content, uploads, inReplyTo, app.VisibilityEnum(visibility), opts)
	if err != nil {
		return fmt.Errorf("send the new %s: %w", apType, err)
	}
	response.Redirect(w, route.URL(r, route.OutboxByPublicID, "public_id", publicID),
		http.StatusFound)
	return nil
}

// AdminActionsVote serves POST /admin/actions/vote. It votes on a poll, then redirects.
// It reads these form fields:
//   - "redirect_url" (required), the target of the redirect.
//   - "in_reply_to" (required), the ID of the poll.
//   - "name", the chosen answers. It takes each value.
//
// It returns an *httperror.ServerError with the status 400 for a body that does not parse.
// It returns a *form.ValidationError for a missing field, and the errors of app.SendVote.
func (s *Server) AdminActionsVote(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	dbSession := database.SessionFromContext(ctx)

	parseErr := r.ParseMultipartForm(form.MaxMemory)
	if parseErr != nil && !errors.Is(parseErr, http.ErrNotMultipart) {
		return &httperror.ServerError{
			Status: http.StatusBadRequest,
			Detail: "There was an error parsing the body",
		}
	}
	// Starlette gives the last value of a repeated field.
	formData := map[string]string{}
	for key, values := range r.PostForm {
		formData[key] = values[len(values)-1]
	}
	var fieldErrors []form.FieldError
	redirectURL := formData["redirect_url"]
	if redirectURL == "" {
		fieldErrors = append(fieldErrors, form.FieldError{
			Loc: []any{"body", "redirect_url"}, Msg: "field required", Type: "value_error.missing",
		})
	}
	inReplyTo := formData["in_reply_to"]
	if inReplyTo == "" {
		fieldErrors = append(fieldErrors, form.FieldError{
			Loc: []any{"body", "in_reply_to"}, Msg: "field required", Type: "value_error.missing",
		})
	}
	if len(fieldErrors) > 0 {
		return &form.ValidationError{Errors: fieldErrors}
	}

	// SendVote stores the names as a JSON list, so the slice must not be nil.
	names := append([]string{}, r.PostForm["name"]...)
	slog.InfoContext(ctx, fmt.Sprintf("names=%q", names))
	if _, err := app.SendVote(ctx, dbSession, inReplyTo, names); err != nil {
		return fmt.Errorf("vote in the poll %s: %w", inReplyTo, err)
	}
	response.Redirect(w, redirectURL, http.StatusFound)
	return nil
}

// Login serves GET /admin/login. It shows the password form, or redirects a logged-in
// user to the admin stream. It reads the session cookie and the query parameter
// "redirect", the target after the login. It returns the errors of the database, of the
// CSRF token and of the page.
func (s *Server) Login(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()

	if templates.IsCurrentUserAdmin(r) {
		response.Redirect(w, route.URL(r, route.AdminStream), http.StatusFound)
		return nil
	}

	layout, err := templates.NewLayout(ctx, r)
	if err != nil {
		return fmt.Errorf("make the layout of the login page: %w", err)
	}
	// Starlette gives the last value of a repeated parameter.
	var redirect string
	if values := r.URL.Query()["redirect"]; len(values) > 0 {
		redirect = values[len(values)-1]
	}
	err = s.Templates.RenderTemplate(w, "login.html",
		templates.LoginPage{Layout: layout, Redirect: redirect}, http.StatusOK, nil)
	if err != nil {
		return fmt.Errorf("show the login page: %w", err)
	}
	return nil
}

// LoginValidation serves POST /admin/login. It checks the password, sets the session
// cookie and redirects. It reads the form fields "password" (required) and "redirect",
// the target of the redirect. The default target is the admin stream. A wrong password
// gives the login page with the status 403.
//
// It returns an *httperror.ServerError with the status 400 for a body that does not parse,
// and a *form.ValidationError for a missing password. It returns other errors for an
// invalid password hash in the configuration. The failures of the database, of the tokens
// and of the page give an error too.
func (s *Server) LoginValidation(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()

	parseErr := r.ParseMultipartForm(form.MaxMemory)
	if parseErr != nil && !errors.Is(parseErr, http.ErrNotMultipart) {
		return &httperror.ServerError{
			Status: http.StatusBadRequest,
			Detail: "There was an error parsing the body",
		}
	}
	// Starlette gives the last value of a repeated field.
	formData := map[string]string{}
	for key, values := range r.PostForm {
		formData[key] = values[len(values)-1]
	}
	password := formData["password"]
	if password == "" {
		return &form.ValidationError{Errors: []form.FieldError{{
			Loc: []any{"body", "password"}, Msg: "field required", Type: "value_error.missing",
		}}}
	}

	ok, err := config.VerifyPassword(password)
	if err != nil {
		return fmt.Errorf("verify the password of the login: %w", err)
	}
	if !ok {
		slog.WarnContext(ctx, "Invalid password")
		layout, err := templates.NewLayout(ctx, r)
		if err != nil {
			return fmt.Errorf("make the layout of the refused login: %w", err)
		}
		// BUG(port): the redirect comes from the query and not from the form, so a wrong
		// password can lose the target.
		var redirect string
		if values := r.URL.Query()["redirect"]; len(values) > 0 {
			redirect = values[len(values)-1]
		}
		err = s.Templates.RenderTemplate(w, "login.html",
			templates.LoginPage{Layout: layout, Error: "Invalid password", Redirect: redirect},
			http.StatusForbidden, nil)
		if err != nil {
			return fmt.Errorf("show the refused login page: %w", err)
		}
		return nil
	}

	session, err := config.SessionSerializer.Dumps(map[string]any{"is_logged_in": true})
	if err != nil {
		return fmt.Errorf("sign the session of the login: %w", err)
	}
	if err := response.SetCookie(w, "session", session); err != nil {
		return fmt.Errorf("set the session of the login: %w", err)
	}
	// BUG(port): the redirect target is not checked, so it can be another site.
	redirectURL := formData["redirect"]
	if redirectURL == "" {
		redirectURL = route.URL(r, route.AdminStream)
	}
	response.Redirect(w, redirectURL, http.StatusFound)

	return nil
}

// Logout serves GET /admin/logout. It sets the session cookie to a logged-out session and
// redirects to the homepage. It returns the errors of the token and of the cookie.
func (s *Server) Logout(w http.ResponseWriter, r *http.Request) error {
	session, err := config.SessionSerializer.Dumps(map[string]any{"is_logged_in": false})
	if err != nil {
		return fmt.Errorf("sign the session of the logout: %w", err)
	}
	if err := response.SetCookie(w, "session", session); err != nil {
		return fmt.Errorf("set the session of the logout: %w", err)
	}
	response.Redirect(w, route.URL(r, route.Index), http.StatusFound)
	return nil
}

// PORT STATUS: confidence=medium todos=0
