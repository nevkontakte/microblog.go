// Translated from app/admin.py.

package web

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/nevkontakte/microblog.go/internal/app"
	"github.com/nevkontakte/microblog.go/internal/config"
	"github.com/nevkontakte/microblog.go/internal/database"
	"github.com/nevkontakte/microblog.go/internal/emoji"
	"github.com/nevkontakte/microblog.go/internal/form"
	"github.com/nevkontakte/microblog.go/internal/httperror"
	"github.com/nevkontakte/microblog.go/internal/lookup"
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

// PORT STATUS: confidence=medium todos=0
