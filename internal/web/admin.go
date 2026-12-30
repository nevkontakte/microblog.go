// Translated from app/admin.py.

package web

import (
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
// For a POST, it parses the body of r. When the body does not parse, it returns an
// *httperror.ServerError with the status 400.
func UserSessionOrRedirect(r *http.Request) error {
	ctx := r.Context()

	var redirectURL string
	if r.Method == http.MethodPost {
		// FastAPI parses the body of a route with form fields before it runs the
		// dependencies. So the original gives this 400 also without a session.
		err := r.ParseMultipartForm(form.MaxMemory)
		if err != nil && !errors.Is(err, http.ErrNotMultipart) {
			return &httperror.ServerError{
				Status: http.StatusBadRequest,
				Detail: "There was an error parsing the body",
			}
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
// the error.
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
// actor.
func (s *Server) GetLookup(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	dbSession := database.SessionFromContext(ctx)

	var query string
	if values := r.URL.Query()["query"]; len(values) > 0 {
		query = values[len(values)-1]
	}

	var lookupError app.FetchErrorTypeEnum
	var actor app.BaseActor
	var object *app.RemoteObject
	var actorsMetadata app.ActorsMetadata
	if query != "" {
		var err error
		actor, object, err = lookup.Lookup(ctx, dbSession, query)
		if err != nil {
			// A DNS error of urlcheck.CheckURL is not a timeout of an HTTP request.
			var dnsErr *net.DNSError
			var urlErr *url.Error
			fromCheckURL := errors.As(err, &dnsErr) && !errors.As(err, &urlErr)
			var netErr net.Error
			var notFound *app.ObjectNotFoundError
			var gone *app.ObjectIsGoneError
			var unavailable *app.ObjectUnavailableError
			switch {
			case ctx.Err() != nil:
				return fmt.Errorf("look up %s: %w", query, err)
			case !fromCheckURL && errors.As(err, &netErr) && netErr.Timeout():
				lookupError = app.FetchErrorTypeTimeout
			case errors.As(err, &notFound) || errors.As(err, &gone):
				lookupError = app.FetchErrorTypeNotFound
			case errors.As(err, &unavailable):
				lookupError = app.FetchErrorTypeUnauthorized
			default:
				slog.ErrorContext(ctx, "Failed to lookup "+query, "err", err)
				lookupError = app.FetchErrorTypeInternalError
			}
		} else if actor != nil {
			// TODO(port): can a Create activity wrap an actor? Then the original takes
			// this branch for the object, but the port takes the branch of an object.
			//
			// BUG(port): the lookup of the local actor gives a 500, because FetchActor
			// refuses its ID.
			_, err := app.FetchActor(ctx, dbSession, actor.APID(), false)
			var notFound *app.ObjectNotFoundError
			switch {
			case errors.As(err, &notFound):
			case err != nil:
				return fmt.Errorf("check for the saved actor %s: %w", actor.APID(), err)
			default:
				response.Redirect(w,
					route.URL(r, route.AdminProfile)+"?actor_id="+actor.APID(), http.StatusFound)
				return nil
			}

			actorsMetadata, err = app.GetActorsMetadata(ctx, dbSession, []app.BaseActor{actor})
			if err != nil {
				return fmt.Errorf("get the metadata of the actor %s: %w", actor.APID(), err)
			}
		} else {
			// Check if the object is in the inbox
			apID, err := object.APID()
			if err != nil {
				return fmt.Errorf("read the ID of the object of %s: %w", query, err)
			}
			requestedObject, err := app.GetAnyboxObjectByAPID(ctx, dbSession, apID)
			if err != nil {
				return fmt.Errorf("look up the saved object %s: %w", apID, err)
			}
			if requestedObject != nil {
				permalinkID, err := requestedObject.PermalinkID()
				if err != nil {
					return fmt.Errorf("make the permalink ID of the object %s: %w", apID, err)
				}
				response.Redirect(w,
					route.URL(r, route.AdminObject)+"?ap_id="+apID+"#"+permalinkID,
					http.StatusFound)
				return nil
			}

			actorsMetadata, err = app.GetActorsMetadata(
				ctx, dbSession, []app.BaseActor{object.Actor()})
			if err != nil {
				return fmt.Errorf("get the metadata of the actor of %s: %w", apID, err)
			}
		}
	}

	layout, err := templates.NewLayout(ctx, r)
	if err != nil {
		return fmt.Errorf("make the layout of the lookup page: %w", err)
	}
	err = s.Templates.RenderTemplate(w, "lookup.html", templates.LookupPage{
		Layout:         layout,
		Query:          query,
		Actor:          actor,
		Object:         object,
		ActorsMetadata: actorsMetadata,
		Error:          lookupError,
	}, http.StatusOK, nil)
	if err != nil {
		return fmt.Errorf("render the lookup page: %w", err)
	}
	return nil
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
// It returns an error when the object to answer cannot be fetched, saved or found. It
// also returns an error when a mention has no name, and when the fetch of the first
// mentioned actor fails. The errors of the database and of the templates come back too.
func (s *Server) AdminNew(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	dbSession := database.SessionFromContext(ctx)

	var inReplyTo, withContent, withVisibility string
	if values := r.URL.Query()["in_reply_to"]; len(values) > 0 {
		inReplyTo = values[len(values)-1]
	}
	if values := r.URL.Query()["with_content"]; len(values) > 0 {
		withContent = values[len(values)-1]
	}
	if values := r.URL.Query()["with_visibility"]; len(values) > 0 {
		withVisibility = values[len(values)-1]
	}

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
		// emoji.LoadEmojis makes each of these objects with these strings.
		customEmojis = append(customEmojis, templates.CustomEmoji{
			Name: dat["name"].(string),
			URL:  dat["icon"].(map[string]any)["url"].(string),
		})
	}
	slices.SortStableFunc(customEmojis, func(a, b templates.CustomEmoji) int {
		return strings.Compare(a.Name, b.Name)
	})

	layout, err := templates.NewLayout(ctx, r)
	if err != nil {
		return fmt.Errorf("make the layout of the new post page: %w", err)
	}
	err = s.Templates.RenderTemplate(w, "admin_new.html", templates.AdminNewPage{
		Layout:            layout,
		InReplyToObject:   inReplyToObject,
		Content:           content,
		ContentWarning:    contentWarning,
		VisibilityChoices: visibilityChoices,
		Visibility:        withVisibility,
		Emojis:            strings.Split(config.Emojis, " "),
		CustomEmojis:      customEmojis,
	}, http.StatusOK, nil)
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
	// PERF(port): load the relations in the query of the objects, as the joinedload of the
	// original does.
	for _, inboxObject := range stream {
		if err := app.LoadInboxObjectRelations(ctx, dbSession, inboxObject); err != nil {
			return fmt.Errorf("load the relations of the bookmark %s: %w",
				inboxObject.APIDColumn, err)
		}
		// The page shows the actor of a shared object, and the attachments of a shared
		// object of the outbox.
		if related := inboxObject.RelatesToInboxObject; related != nil {
			related.ActorRelation, err = app.OneActorOrNil(dbSession.Query(ctx,
				app.SelectActor+"WHERE actor.id = ?", related.ActorID))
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

	layout, err := templates.NewLayout(ctx, r)
	if err != nil {
		return fmt.Errorf("make the layout of the bookmarks page: %w", err)
	}
	err = s.Templates.RenderTemplate(w, "admin_stream.html", templates.AdminStreamPage{
		Layout: layout,
		Stream: stream,
	}, http.StatusOK, nil)
	if err != nil {
		return fmt.Errorf("render the bookmarks page: %w", err)
	}
	return nil
}

// PORT STATUS: confidence=medium todos=1
