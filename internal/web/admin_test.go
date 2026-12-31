// Tests of app/admin.py, translated in admin.go.

package web_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"

	"github.com/nevkontakte/microblog.go/internal/app"
	"github.com/nevkontakte/microblog.go/internal/config"
	"github.com/nevkontakte/microblog.go/internal/database"
	"github.com/nevkontakte/microblog.go/internal/emoji"
	"github.com/nevkontakte/microblog.go/internal/form"
	"github.com/nevkontakte/microblog.go/internal/httperror"
	"github.com/nevkontakte/microblog.go/internal/pagination"
	"github.com/nevkontakte/microblog.go/internal/templates"
	"github.com/nevkontakte/microblog.go/internal/testserver"
	"github.com/nevkontakte/microblog.go/internal/web"
)

// user_session_or_redirect, get_lookup, admin_new and admin_bookmarks.

const (
	adminLoginURL = baseURL + "/admin/login"
	// The handle of an actor of a test server has the host without the port.
	testServerCarolHandle = "@carol@127.0.0.1"
	remoteCarolID         = "https://remote.example/users/carol"
)

// loginRedirectError returns the error that sends the client to the login page with the query
// value redirect.
func loginRedirectError(redirect string) *httperror.ServerError {
	return &httperror.ServerError{
		Status: http.StatusFound,
		Detail: "Found",
		Header: http.Header{"Location": {adminLoginURL + "?redirect=" + redirect}},
	}
}

func TestUserSessionOrRedirect(t *testing.T) {
	const (
		// The values are the output of url.QueryEscape. urllib.parse.quote keeps "/" and
		// writes a space as "%20", which decodes to the same value.
		lookupRedirect = "https%3A%2F%2Fme.example%2Fadmin%2Flookup%3Fquery%3Da%2520b%26x%3D1"
		streamRedirect = "https%3A%2F%2Fme.example%2Fadmin%2Fstream"
		formRedirect   = "https%3A%2F%2Fme.example%2Fo%2F1%3Fa%3Db+c"
	)
	tests := []struct {
		name   string
		method string
		// contentType is urlEncodedCT when it is "".
		contentType string
		body        string
		// sessions are the payloads of the cookies "session", in their order. A nil
		// payload stands for a cookie that is not signed.
		sessions []map[string]any
		want     *httperror.ServerError
	}{
		{name: "logged in", sessions: []map[string]any{{"is_logged_in": true}}},
		{name: "no cookie", want: loginRedirectError(lookupRedirect)},
		{
			name:     "cookie that does not load",
			sessions: []map[string]any{nil},
			want:     loginRedirectError(lookupRedirect),
		},
		{
			name:     "logged out",
			sessions: []map[string]any{{"is_logged_in": false}},
			want:     loginRedirectError(lookupRedirect),
		},
		{
			name:     "the last cookie wins",
			sessions: []map[string]any{{"is_logged_in": true}, nil},
			want:     loginRedirectError(lookupRedirect),
		},
		{
			name: "POST with a redirect URL", method: http.MethodPost,
			body: "redirect_url=first&redirect_url=" + url.QueryEscape(baseURL+"/o/1?a=b c"),
			want: loginRedirectError(formRedirect),
		},
		{
			name: "POST without a redirect URL", method: http.MethodPost,
			body: "a=1",
			want: loginRedirectError(streamRedirect),
		},
		{
			name: "POST logged in", method: http.MethodPost,
			body:     "a=1",
			sessions: []map[string]any{{"is_logged_in": true}},
		},
		{
			name: "POST with a body that does not parse", method: http.MethodPost,
			// A multipart body without a part.
			contentType: "multipart/form-data; boundary=x", body: "not a part",
			want: &httperror.ServerError{
				Status: http.StatusBadRequest,
				Detail: "There was an error parsing the body",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			adminInstance(t, nil)
			method := tt.method
			if method == "" {
				method = http.MethodGet
			}
			r := httptest.NewRequest(method, baseURL+"/admin/lookup?query=a%20b&x=1",
				strings.NewReader(tt.body))
			contentType := tt.contentType
			if contentType == "" {
				contentType = urlEncodedCT
			}
			r.Header.Set("Content-Type", contentType)
			for _, payload := range tt.sessions {
				if payload == nil {
					r.AddCookie(&http.Cookie{Name: "session", Value: "unsigned"})
					continue
				}
				r.AddCookie(sessionCookie(t, payload))
			}

			err := web.UserSessionOrRedirect(r)

			if tt.want == nil {
				if err != nil {
					t.Errorf("want: UserSessionOrRedirect() returns nil; got: %v", err)
				}
				return
			}
			serverErr, ok := errors.AsType[*httperror.ServerError](err)
			if !ok {
				t.Fatalf("want: UserSessionOrRedirect() returns a *httperror.ServerError; "+
					"got: %v", err)
			}
			if diff := cmp.Diff(tt.want, serverErr); diff != "" {
				t.Errorf("UserSessionOrRedirect() error returned diff (-want,+got):\n%s", diff)
			}
			if validationErr, ok := errors.AsType[*form.ValidationError](err); ok {
				t.Errorf("want: UserSessionOrRedirect() returns no *form.ValidationError; "+
					"got: %v", validationErr)
			}
		})
	}
}

func TestUserSessionMiddleware(t *testing.T) {
	t.Skip("TODO(port): Server.handle is not translated, so the middleware panics")

	tests := []struct {
		name         string
		loggedIn     bool
		wantPassed   bool
		wantStatus   int
		wantLocation string
	}{
		{name: "admin", loggedIn: true, wantPassed: true, wantStatus: http.StatusOK},
		{
			name:         "visitor",
			wantStatus:   http.StatusFound,
			wantLocation: adminLoginURL + "?redirect=https%3A%2F%2Fme.example%2Fadmin%2Fnew",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			adminInstance(t, nil)
			passed := false
			handler := (&web.Server{}).UserSessionMiddleware(http.HandlerFunc(
				func(http.ResponseWriter, *http.Request) { passed = true }))
			r := httptest.NewRequest(http.MethodGet, baseURL+"/admin/new", nil)
			if tt.loggedIn {
				r.AddCookie(sessionCookie(t, map[string]any{"is_logged_in": true}))
			}
			w := httptest.NewRecorder()

			handler.ServeHTTP(w, r)

			if passed != tt.wantPassed {
				t.Errorf("want: UserSessionMiddleware() calls next: %v; got: %v",
					tt.wantPassed, passed)
			}
			if w.Code != tt.wantStatus {
				t.Errorf("want: UserSessionMiddleware() answers %d; got: %d",
					tt.wantStatus, w.Code)
			}
			if got := w.Header().Get("Location"); got != tt.wantLocation {
				t.Errorf("want: UserSessionMiddleware() redirects to %q; got: %q",
					tt.wantLocation, got)
			}
		})
	}
}

// apResponse returns a response with the ActivityPub document object. The server replaces
// testserver.Placeholder in it with its host.
func apResponse(t testing.TB, object app.RawObject) testserver.Response {
	t.Helper()
	body, err := json.Marshal(object)
	if err != nil {
		t.Fatalf("want: json.Marshal(%v) returns no error; got: %v", object, err)
	}
	return testserver.Response{
		Header: http.Header{"Content-Type": {config.APContentType}},
		Body:   string(body),
	}
}

// placeholderURL is the URL of path on the server of a apResponse.
func placeholderURL(path string) string {
	return "http://" + testserver.Placeholder + path
}

// actorResponse returns the document of the actor at path, with the user name name.
func actorResponse(t testing.TB, path, name string) testserver.Response {
	t.Helper()
	return apResponse(t, app.RawObject{
		"id": placeholderURL(path), "type": "Person", "preferredUsername": name,
		"inbox": placeholderURL(path + "/inbox"),
	})
}

// noteResponse returns the document of a public Note at path, by the actor at
// actorPath, with the changes. A nil value removes its key.
func noteResponse(
	t testing.TB, path, actorPath string, changes app.RawObject,
) testserver.Response {
	t.Helper()
	object := app.RawObject{
		"id": placeholderURL(path), "type": "Note", "attributedTo": placeholderURL(actorPath),
		"content": "<p>a remote note</p>", "published": "2024-01-02T03:04:05Z",
		"to": []any{app.ASPublic},
	}
	for key, value := range changes {
		if value == nil {
			delete(object, key)
			continue
		}
		object[key] = value
	}
	return apResponse(t, object)
}

// insertActorWithHandle writes a row of an actor with the ID id and the handle handle. The row is new
// enough that no test refreshes it.
func insertActorWithHandle(t testing.TB, s *database.Session, id, handle string) *app.Actor {
	t.Helper()
	actor := &app.Actor{
		UpdatedAt:  time.Now().UTC().Truncate(time.Microsecond),
		APIDColumn: id,
		ActorObject: app.ActorObject{
			"id": id, "type": "Person", "preferredUsername": "carol", "inbox": id + "/inbox",
		},
		APTypeColumn: "Person",
		HandleColumn: &handle,
	}
	insertAndCommit(t, s, actor)
	return actor
}

// firstPublishedAt is the publication time of the first object of a test.
var firstPublishedAt = time.Date(2020, time.January, 2, 3, 4, 5, 0, time.UTC)

// publicInboxObject returns a row of the inbox: a public object of actor with the ID id, the
// type apType and the content content.
func publicInboxObject(actor *app.Actor, id, apType, content string) *app.InboxObject {
	return &app.InboxObject{
		ActorID:         actor.ID,
		Server:          "remote.example",
		APActorIDColumn: actor.APIDColumn,
		APTypeColumn:    apType,
		APIDColumn:      id,
		ObjectData: app.ObjectData{
			"id": id, "type": apType, "content": "<p>" + content + "</p>",
			"attributedTo": actor.APIDColumn,
		},
		APPublishedAtColumn: firstPublishedAt,
		VisibilityColumn:    app.VisibilityPublic,
	}
}

const lookupErrorBox = `<div class="box error-box">`

func TestGetLookupWithoutQuery(t *testing.T) {
	adminInstance(t, nil)

	page := adminPage(t, (*web.Server).GetLookup, "/admin/lookup")

	checkFragments(t, "/admin/lookup", page,
		[]string{`<input type="text" name="query" value="" autofocus>`},
		[]string{lookupErrorBox, `class="actor-box`, `class="ap-object`})
}

func TestGetLookupFailedFetch(t *testing.T) {
	const internalError = "Unexpected error, please check the logs"
	tests := []struct {
		name   string
		status int
		want   string
	}{
		{"not found", http.StatusNotFound, "The remote object is unavailable."},
		{"gone", http.StatusGone, "The remote object is unavailable."},
		{"unauthorized", http.StatusUnauthorized,
			"Missing permissions to fetch the remote object."},
		{"server error", http.StatusInternalServerError, internalError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server, _ := adminInstance(t, map[string]testserver.Response{
				"/thing": {Status: tt.status},
			})
			path := "/admin/lookup?query=" + url.QueryEscape(server.URL("/thing"))

			page := adminPage(t, (*web.Server).GetLookup, path)

			checkFragments(t, path, page, []string{lookupErrorBox, tt.want},
				[]string{`class="ap-object`})
		})
	}
}

func TestGetLookupTimeout(t *testing.T) {
	adminInstance(t, nil)
	// The handler answers nothing. It returns when the client stops the request, after
	// the timeout of app.Fetch.
	slow := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	t.Cleanup(slow.Close)
	path := "/admin/lookup?query=" + url.QueryEscape(slow.URL+"/thing")

	page := adminPage(t, (*web.Server).GetLookup, path)

	checkFragments(t, path, page,
		[]string{"Lookup timed out, please try refreshing the page."}, nil)
}

func TestGetLookupCanceledRequest(t *testing.T) {
	server, _ := adminInstance(t, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var err error
	handler := database.SessionMiddleware(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			err = (&web.Server{}).GetLookup(w, r)
		}))
	r := httptest.NewRequestWithContext(ctx, http.MethodGet,
		baseURL+"/admin/lookup?query="+url.QueryEscape(server.URL("/thing")), nil)

	handler.ServeHTTP(httptest.NewRecorder(), r)

	if !errors.Is(err, context.Canceled) {
		t.Errorf("want: GetLookup() returns context.Canceled; got: %v", err)
	}
}

func TestGetLookupActor(t *testing.T) {
	routes := func(t testing.TB) map[string]testserver.Response {
		return map[string]testserver.Response{
			"/users/carol": actorResponse(t, "/users/carol", "carol"),
		}
	}

	t.Run("new actor", func(t *testing.T) {
		server, _ := adminInstance(t, routes(t))
		path := "/admin/lookup?query=" + url.QueryEscape(server.URL("/users/carol"))

		page := adminPage(t, (*web.Server).GetLookup, path)

		checkFragments(t, path, page, []string{testServerCarolHandle},
			[]string{lookupErrorBox})
		checkCommitted(t, "SELECT ap_id FROM actor")
	})

	t.Run("saved actor", func(t *testing.T) {
		server, s := adminInstance(t, routes(t))
		id := server.URL("/users/carol")
		insertActorWithHandle(t, s, id, testServerCarolHandle)
		path := "/admin/lookup?query=" + url.QueryEscape(id)

		w, err := adminGet(t, (*web.Server).GetLookup, path)

		checkRedirect(t, path, w, err, baseURL+"/admin/profile?actor_id="+id)
	})

	// A defect of the original, which admin.go marks with BUG(port).
	t.Run("local actor", func(t *testing.T) {
		server, _ := adminInstance(t, routes(t))
		setLocalActor(t, server.URL("/users/carol"))
		path := "/admin/lookup?query=" + url.QueryEscape(server.URL("/users/carol"))

		w, err := adminGet(t, (*web.Server).GetLookup, path)

		if err == nil {
			t.Fatalf("want: GetLookup() of the local actor returns an error; got: the status %d",
				w.Code)
		}
		if serverErr, ok := errors.AsType[*httperror.ServerError](err); ok {
			t.Errorf("want: GetLookup() returns no *httperror.ServerError; got: %v", serverErr)
		}
	})
}

func TestGetLookupObject(t *testing.T) {
	routes := func(t testing.TB) map[string]testserver.Response {
		return map[string]testserver.Response{
			"/users/carol": actorResponse(t, "/users/carol", "carol"),
			"/notes/1":     noteResponse(t, "/notes/1", "/users/carol", nil),
		}
	}

	t.Run("new object", func(t *testing.T) {
		server, _ := adminInstance(t, routes(t))
		path := "/admin/lookup?query=" + url.QueryEscape(server.URL("/notes/1"))

		page := adminPage(t, (*web.Server).GetLookup, path)

		checkFragments(t, path, page,
			[]string{"<p>a remote note</p>", testServerCarolHandle},
			[]string{lookupErrorBox})
		checkCommitted(t, "SELECT ap_id FROM inbox")
	})

	t.Run("saved object", func(t *testing.T) {
		server, s := adminInstance(t, routes(t))
		carol := insertActorWithHandle(t, s, server.URL("/users/carol"), testServerCarolHandle)
		id := server.URL("/notes/1")
		insertAndCommit(t, s, publicInboxObject(carol, id, "Note", "a saved note"))
		path := "/admin/lookup?query=" + url.QueryEscape(id)

		w, err := adminGet(t, (*web.Server).GetLookup, path)

		permalinkID, idErr := app.ObjectData{"id": id}.PermalinkID()
		if idErr != nil {
			t.Fatalf("want: ObjectData.PermalinkID() returns no error; got: %v", idErr)
		}
		checkRedirect(t, path, w, err,
			baseURL+"/admin/object?ap_id="+id+"#"+permalinkID)
	})
}

// A Create activity can wrap an actor. Then lookup.Lookup gives the actor as an object,
// and GetLookup takes the branch of an actor for it.
func TestGetLookupWrappedActor(t *testing.T) {
	routes := func(t testing.TB) map[string]testserver.Response {
		return map[string]testserver.Response{
			"/users/carol": actorResponse(t, "/users/carol", "carol"),
			"/activities/1": apResponse(t, app.RawObject{
				"id": placeholderURL("/activities/1"), "type": "Create",
				"actor": placeholderURL("/users/carol"),
				"object": app.RawObject{
					"id": placeholderURL("/users/dave"), "type": "Person",
					"attributedTo": placeholderURL("/users/carol"),
				},
			}),
		}
	}

	t.Run("saved actor", func(t *testing.T) {
		server, s := adminInstance(t, routes(t))
		id := server.URL("/users/dave")
		insertActorWithHandle(t, s, id, "@dave@127.0.0.1")
		path := "/admin/lookup?query=" + url.QueryEscape(server.URL("/activities/1"))

		w, err := adminGet(t, (*web.Server).GetLookup, path)

		checkRedirect(t, path, w, err, baseURL+"/admin/profile?actor_id="+id)
	})

	// A defect of the original, which admin.go marks with BUG(port).
	t.Run("new actor", func(t *testing.T) {
		server, _ := adminInstance(t, routes(t))
		path := "/admin/lookup?query=" + url.QueryEscape(server.URL("/activities/1"))

		w, err := adminGet(t, (*web.Server).GetLookup, path)

		if err == nil {
			t.Fatalf("want: GetLookup() of a new wrapped actor returns an error; "+
				"got: the status %d", w.Code)
		}
		if want := "the object is not an actor"; !strings.Contains(err.Error(), want) {
			t.Errorf("want: GetLookup() returns an error with %q; got: %v", want, err)
		}
	})
}

func TestGetLookupObjectWithoutID(t *testing.T) {
	server, _ := adminInstance(t, map[string]testserver.Response{
		"/users/carol": actorResponse(t, "/users/carol", "carol"),
		"/notes/1":     noteResponse(t, "/notes/1", "/users/carol", app.RawObject{"id": nil}),
	})
	path := "/admin/lookup?query=" + url.QueryEscape(server.URL("/notes/1"))

	w, err := adminGet(t, (*web.Server).GetLookup, path)

	if err == nil {
		t.Fatalf("want: GetLookup() of an object without an ID returns an error; "+
			"got: the status %d", w.Code)
	}
}

// newPostContent gives the text that the page of /admin/new puts in its text field.
func newPostContent(t testing.TB, page string) string {
	t.Helper()
	match := regexp.MustCompile(`placeholder="Hey!">([^<]*)</textarea>`).FindStringSubmatch(page)
	if match == nil {
		t.Fatalf("want: the page of /admin/new has a text field; got: %q", page)
	}
	return match[1]
}

func TestAdminNewPost(t *testing.T) {
	tests := []struct {
		name        string
		query       string
		wantContent string
		want        []string
		notWant     []string
	}{
		{name: "no parameter", notWant: []string{"In reply to:", " selected>"}},
		{
			name:        "first text and visibility",
			query:       "?with_content=hello&with_visibility=DIRECT",
			wantContent: "hello ",
			want:        []string{`<option value="DIRECT" selected>`},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			adminInstance(t, nil)
			path := "/admin/new" + tt.query

			page := adminPage(t, (*web.Server).AdminNew, path)

			if got := newPostContent(t, page); got != tt.wantContent {
				t.Errorf("want: AdminNew() of %s gives the content %q; got: %q",
					path, tt.wantContent, got)
			}
			checkFragments(t, path, page, tt.want, tt.notWant)
		})
	}
}

func TestAdminNewEmojis(t *testing.T) {
	adminInstance(t, nil)
	for _, name := range []string{":zebra:", ":ant:", ":moose:"} {
		emoji.EmojisByName[name] = map[string]any{
			"name": name, "icon": map[string]any{"url": baseURL + "/" + strings.Trim(name, ":")},
		}
	}

	page := adminPage(t, (*web.Server).AdminNew, "/admin/new")

	got := regexp.MustCompile(`<span class="ji">(<img src="[^"]*"|[^<]*)`).FindAllString(page, -1)
	want := []string{
		`<span class="ji">😺`,
		`<span class="ji">😸`,
		`<span class="ji"><img src="https://me.example/ant"`,
		`<span class="ji"><img src="https://me.example/moose"`,
		`<span class="ji"><img src="https://me.example/zebra"`,
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("AdminNew() emojis returned diff (-want,+got):\n%s", diff)
	}
}

func TestAdminNewCustomEmojiWithoutURL(t *testing.T) {
	adminInstance(t, nil)
	emoji.EmojisByName[":ant:"] = map[string]any{"name": ":ant:"}

	w, err := adminGet(t, (*web.Server).AdminNew, "/admin/new")

	if err == nil {
		t.Fatalf("want: AdminNew() returns an error; got: the status %d", w.Code)
	}
}

// mentionTag returns a tag that mentions the actor id with the handle name.
func mentionTag(id, name string) map[string]any {
	return map[string]any{"type": "Mention", "href": id, "name": name}
}

// getReplyPage saves an object of the inbox with the changes, then gets the page that answers
// it. The other actors of the test must be saved.
func getReplyPage(
	t testing.TB, s *database.Session, author *app.Actor, changes app.RawObject,
) (*httptest.ResponseRecorder, error) {
	t.Helper()
	const id = "https://remote.example/notes/1"
	note := publicInboxObject(author, id, "Note", "the first note")
	for key, value := range changes {
		note.ObjectData[key] = value
	}
	insertAndCommit(t, s, note)
	return adminGet(t, (*web.Server).AdminNew,
		"/admin/new?with_content=ignored&in_reply_to="+url.QueryEscape(id))
}

func TestAdminNewReply(t *testing.T) {
	_, s := adminInstance(t, nil)
	carol := insertActorWithHandle(t, s, remoteCarolID, "@carol@remote.example")
	const daveID = "https://remote.example/users/dave"
	insertActorWithHandle(t, s, daveID, "@dave@remote.example")

	w, err := getReplyPage(t, s, carol, app.RawObject{
		"summary": "a spoiler",
		"tag": []any{
			map[string]any{"type": "Hashtag", "name": "#go", "href": daveID},
			mentionTag(baseURL, myHandle),
			mentionTag(daveID, "@dave@remote.example"),
		},
	})

	if err != nil {
		t.Fatalf("want: AdminNew() returns no error; got: %v", err)
	}
	page := strings.Join(strings.Fields(w.Body.String()), " ")
	want := "@carol@remote.example @dave@remote.example "
	if got := newPostContent(t, page); got != want {
		t.Errorf("want: AdminNew() of a reply gives the content %q; got: %q", want, got)
	}
	checkFragments(t, "/admin/new", page, []string{
		"In reply to:", "<p>the first note</p>", `value="a spoiler" class="width-95">`,
	}, nil)
}

func TestAdminNewReplyToLocalObject(t *testing.T) {
	_, s := adminInstance(t, nil)
	note := localNote()
	note.ObjectData["content"] = "<p>my note</p>"
	insertAndCommit(t, s, note)

	page := adminPage(t, (*web.Server).AdminNew,
		"/admin/new?in_reply_to="+url.QueryEscape(noteURL))

	if got := newPostContent(t, page); got != "" {
		t.Errorf("want: AdminNew() of a reply to a local object gives no content; got: %q", got)
	}
	checkFragments(t, "/admin/new", page, []string{"In reply to:", "<p>my note</p>"}, nil)
}

func TestAdminNewReplyMentionThatFails(t *testing.T) {
	const daveID = "https://remote.example/users/dave"
	// FetchActor refuses the deleted actor without a request.
	const goneID = "https://remote.example/users/gone"
	openActors := func(t testing.TB) (*database.Session, *app.Actor) {
		t.Helper()
		_, s := adminInstance(t, nil)
		carol := insertActorWithHandle(t, s, remoteCarolID, "@carol@remote.example")
		insertActorWithHandle(t, s, daveID, "@dave@remote.example")
		gone := insertActorWithHandle(t, s, goneID, "@gone@remote.example")
		gone.IsDeleted = true
		ctx := context.Background()
		if err := s.Update(ctx, gone, "is_deleted"); err != nil {
			t.Fatalf("want: Session.Update() of the actor returns no error; got: %v", err)
		}
		if err := s.Commit(ctx); err != nil {
			t.Fatalf("want: Session.Commit() of the actor returns no error; got: %v", err)
		}
		return s, carol
	}

	t.Run("after a found mention", func(t *testing.T) {
		s, carol := openActors(t)

		w, err := getReplyPage(t, s, carol, app.RawObject{"tag": []any{
			mentionTag(daveID, "@dave@remote.example"),
			mentionTag(goneID, "@gone@remote.example"),
		}})

		if err != nil {
			t.Fatalf("want: AdminNew() returns no error; got: %v", err)
		}
		page := strings.Join(strings.Fields(w.Body.String()), " ")
		want := "@carol@remote.example @dave@remote.example "
		if got := newPostContent(t, page); got != want {
			t.Errorf("want: AdminNew() of a reply gives the content %q; got: %q", want, got)
		}
	})

	// A defect of the original, which admin.go marks with BUG(port).
	t.Run("first mention", func(t *testing.T) {
		s, carol := openActors(t)

		_, err := getReplyPage(t, s, carol, app.RawObject{"tag": []any{
			mentionTag(goneID, "@gone@remote.example"),
		}})

		if !errors.As(err, new(*app.ObjectNotFoundError)) {
			t.Errorf("want: AdminNew() returns an *app.ObjectNotFoundError; got: %v", err)
		}
	})
}

func TestAdminNewReplyToInvalidObject(t *testing.T) {
	tests := []struct {
		name    string
		changes app.RawObject
	}{
		// A defect of the original, which admin.go marks with BUG(port).
		{"mention without a name", app.RawObject{
			"tag": []any{map[string]any{"type": "Mention", "href": remoteCarolID}},
		}},
		{"summary that is not a string", app.RawObject{"summary": 5}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, s := adminInstance(t, nil)
			carol := insertActorWithHandle(t, s, remoteCarolID, "@carol@remote.example")

			w, err := getReplyPage(t, s, carol, tt.changes)

			if err == nil {
				t.Fatalf("want: AdminNew() returns an error; got: the status %d", w.Code)
			}
		})
	}
}

func TestAdminNewReplyToUnknownObject(t *testing.T) {
	routes := func(t testing.TB) map[string]testserver.Response {
		return map[string]testserver.Response{
			"/users/carol": actorResponse(t, "/users/carol", "carol"),
			"/notes/1":     noteResponse(t, "/notes/1", "/users/carol", nil),
			// The ID of this document is not its URL.
			"/notes/alias": noteResponse(t, "/notes/1", "/users/carol", nil),
		}
	}
	path := func(id string) string { return "/admin/new?in_reply_to=" + url.QueryEscape(id) }

	t.Run("fetched and saved", func(t *testing.T) {
		server, _ := adminInstance(t, routes(t))
		id := server.URL("/notes/1")

		page := adminPage(t, (*web.Server).AdminNew, path(id))

		want := testServerCarolHandle + " "
		if got := newPostContent(t, page); got != want {
			t.Errorf("want: AdminNew() of a reply gives the content %q; got: %q", want, got)
		}
		checkFragments(t, path(id), page, []string{"<p>a remote note</p>"}, nil)
		checkCommitted(t, "SELECT ap_id FROM inbox", id)
	})

	t.Run("fetch fails", func(t *testing.T) {
		server, _ := adminInstance(t, routes(t))

		_, err := adminGet(t, (*web.Server).AdminNew, path(server.URL("/notes/missing")))

		if !errors.As(err, new(*app.ObjectNotFoundError)) {
			t.Errorf("want: AdminNew() returns an *app.ObjectNotFoundError; got: %v", err)
		}
		checkCommitted(t, "SELECT ap_id FROM inbox")
	})

	// A defect of the original, which admin.go marks with BUG(port).
	t.Run("another ID", func(t *testing.T) {
		server, _ := adminInstance(t, routes(t))

		w, err := adminGet(t, (*web.Server).AdminNew, path(server.URL("/notes/alias")))

		if err == nil {
			t.Fatalf("want: AdminNew() returns an error; got: the status %d", w.Code)
		}
		// The object stays saved.
		checkCommitted(t, "SELECT ap_id FROM inbox", server.URL("/notes/1"))
	})
}

// listedNoteContents gives the contents of the objects of page that start with "note ", in
// their order.
func listedNoteContents(page string) []string {
	var got []string
	for _, match := range regexp.MustCompile(`<p>(note [^<]*)</p>`).FindAllStringSubmatch(page, -1) {
		got = append(got, match[1])
	}
	return got
}

// insertBookmark writes a bookmarked object of the inbox, published age after firstPublishedAt, after
// the changes of change.
func insertBookmark(
	t testing.TB, s *database.Session, actor *app.Actor, apType, name string, age int,
	change func(*app.InboxObject),
) {
	t.Helper()
	row := publicInboxObject(actor, "https://remote.example/"+url.PathEscape(name), apType, name)
	row.IsBookmarked = true
	row.APPublishedAtColumn = firstPublishedAt.Add(time.Duration(age) * time.Minute)
	if change != nil {
		change(row)
	}
	insertAndCommit(t, s, row)
}

func TestAdminBookmarksSelection(t *testing.T) {
	_, s := adminInstance(t, nil)
	carol := insertActorWithHandle(t, s, remoteCarolID, "@carol@remote.example")
	// The names give the age, so the newest of the 21 notes is "note 20".
	var want []string
	for i := range 21 {
		name := fmt.Sprintf("note %d", i)
		insertBookmark(t, s, carol, "Note", name, i, nil)
		if i > 0 {
			want = append([]string{name}, want...)
		}
	}
	// Each of these objects is newer than all notes. An object that the query does not
	// skip takes one of the 20 places.
	insertBookmark(t, s, carol, "Note", "note without a bookmark", 100,
		func(o *app.InboxObject) { o.IsBookmarked = false })
	insertBookmark(t, s, carol, "Note", "note deleted", 101,
		func(o *app.InboxObject) { o.IsDeleted = true })
	insertBookmark(t, s, carol, "Question", "note of another type", 102, nil)

	page := adminPage(t, (*web.Server).AdminBookmarks, "/admin/bookmarks")

	if diff := cmp.Diff(want, listedNoteContents(page)); diff != "" {
		t.Errorf("AdminBookmarks() objects returned diff (-want,+got):\n%s", diff)
	}
}

func TestAdminBookmarksShares(t *testing.T) {
	_, s := adminInstance(t, nil)
	carol := insertActorWithHandle(t, s, remoteCarolID, "@carol@remote.example")
	dave := insertActorWithHandle(t, s, "https://remote.example/users/dave", "@dave@remote.example")
	shared := publicInboxObject(dave, "https://remote.example/shared", "Note", "note of dave")
	insertAndCommit(t, s, shared)
	mine := localNote()
	mine.ObjectData["content"] = "<p>note of me</p>"
	insertAndCommit(t, s, mine)
	upload := &app.Upload{ContentType: "text/plain", ContentHash: "abc"}
	insertAndCommit(t, s, upload)
	insertAndCommit(t, s, &app.OutboxObjectAttachment{
		Filename: "file.txt", OutboxObjectID: mine.ID, UploadID: upload.ID,
	})
	insertBookmark(t, s, carol, "Announce", "share of dave", 2,
		func(o *app.InboxObject) { o.RelatesToInboxObjectID = &shared.ID })
	insertBookmark(t, s, carol, "Announce", "share of me", 1,
		func(o *app.InboxObject) { o.RelatesToOutboxObjectID = &mine.ID })

	page := adminPage(t, (*web.Server).AdminBookmarks, "/admin/bookmarks")

	want := []string{"note of dave", "note of me"}
	if diff := cmp.Diff(want, listedNoteContents(page)); diff != "" {
		t.Errorf("AdminBookmarks() objects returned diff (-want,+got):\n%s", diff)
	}
	checkFragments(t, "/admin/bookmarks", page,
		[]string{"@dave@remote.example", "/attachments/abc/file.txt"}, nil)
}

// Tests of AdminStream, AdminInbox and AdminDirectMessages.

// routeFunc is a method expression of one of the handlers, as (*web.Server).AdminInbox.
type routeFunc func(*web.Server, http.ResponseWriter, *http.Request) error

// adminGetLoggedIn is adminGet with the session cookie of a logged-in admin.
func adminGetLoggedIn(
	t testing.TB, handler routeFunc, target string,
) (*httptest.ResponseRecorder, error) {
	t.Helper()
	tmpl, err := templates.Load(templates.Embedded(), templates.Funcs())
	if err != nil {
		t.Fatalf("want: templates.Load() loads the embedded templates; got: %v", err)
	}
	server := &web.Server{Templates: tmpl}
	var handlerErr error
	wrapped := database.SessionMiddleware(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			handlerErr = handler(server, w, r)
		}))
	r := httptest.NewRequest(http.MethodGet, baseURL+target, nil)
	r.AddCookie(sessionCookie(t, map[string]any{"is_logged_in": true}))
	w := httptest.NewRecorder()
	wrapped.ServeHTTP(w, r)
	return w, handlerErr
}

// minuteTime returns the time of a row. A row with a greater minute is newer.
func minuteTime(minute int) time.Time {
	return time.Date(1980, time.January, 2, 3, minute, 0, 0, time.UTC)
}

// exampleActorID returns the ID of the remote actor name.
func exampleActorID(name string) string {
	return "https://remote.example/users/" + name
}

// insertNamedActor saves the remote actor name, with the handle "@name@remote.example".
func insertNamedActor(t testing.TB, s *database.Session, name string) *app.Actor {
	t.Helper()
	handle := "@" + name + "@remote.example"
	actor := &app.Actor{
		APIDColumn: exampleActorID(name),
		ActorObject: app.ActorObject{
			"id": exampleActorID(name), "type": "Person", "preferredUsername": name,
		},
		APTypeColumn: "Person",
		HandleColumn: &handle,
	}
	insertAndCommit(t, s, actor)
	return actor
}

// markedInboxObject returns a new public row of the inbox from actor. Its content has the marker
// "mark-name", so that a test finds the row on a page.
func markedInboxObject(actor *app.Actor, apType, name string, minute int) *app.InboxObject {
	id := actor.APIDColumn + "/" + name
	return &app.InboxObject{
		ActorID:         actor.ID,
		Server:          "remote.example",
		APActorIDColumn: actor.APIDColumn,
		APTypeColumn:    apType,
		APIDColumn:      id,
		ObjectData: app.ObjectData{
			"id": id, "type": apType, "content": "<p>mark-" + name + "</p>",
		},
		APPublishedAtColumn: minuteTime(minute),
		VisibilityColumn:    app.VisibilityPublic,
	}
}

// markedOutboxObject returns a new public Note of the outbox, with the marker "mark-name".
func markedOutboxObject(name string, minute int) *app.OutboxObject {
	id := baseURL + "/o/" + name
	return &app.OutboxObject{
		PublicID:     name,
		APTypeColumn: "Note",
		APIDColumn:   id,
		ObjectData: app.ObjectData{
			"id": id, "type": "Note", "content": "<p>mark-" + name + "</p>",
		},
		APPublishedAtColumn: minuteTime(minute),
		VisibilityColumn:    app.VisibilityPublic,
	}
}

// insertMarkedNotes saves count Notes of actor. Their names are prefix and a number from 1,
// and the number is also the minute.
func insertMarkedNotes(
	t testing.TB, s *database.Session, actor *app.Actor, prefix string, count int,
) {
	t.Helper()
	for i := 1; i <= count; i++ {
		insertAndCommit(t, s, markedInboxObject(actor, "Note", fmt.Sprintf("%s%d", prefix, i), i))
	}
}

// numberedNames returns the names prefix+from down to prefix+to, the newest first.
func numberedNames(prefix string, from, to int) []string {
	var names []string
	for i := from; i >= to; i-- {
		names = append(names, fmt.Sprintf("%s%d", prefix, i))
	}
	return names
}

var listedRowRegex = regexp.MustCompile(`mark-([a-z0-9]+)|Implement ([A-Za-z]+)`)

// listedRows returns the rows of a page in their order: the name of each marker, and the
// type of each row for which the page has no layout.
func listedRows(body string) []string {
	var names []string
	for _, match := range listedRowRegex.FindAllStringSubmatch(body, -1) {
		names = append(names, match[1]+match[2])
	}
	return names
}

var seeMoreRegex = regexp.MustCompile(`<a href="([^"]*)">See more</a>`)

// seeMoreURL returns the URL of the next page link, or "" when the page has none.
func seeMoreURL(body string) string {
	match := seeMoreRegex.FindStringSubmatch(body)
	if match == nil {
		return ""
	}
	return html.UnescapeString(match[1])
}

// checkListedRows compares the rows and the next page link of the page of target.
func checkListedRows(
	t testing.TB, handler routeFunc, target string, want []string, wantSeeMore string,
) {
	t.Helper()
	body := adminPage(t, handler, target)
	if diff := cmp.Diff(want, listedRows(body), cmpopts.EquateEmpty()); diff != "" {
		t.Errorf("the rows of %q returned diff (-want,+got):\n%s", target, diff)
	}
	if got := seeMoreURL(body); got != wantSeeMore {
		t.Errorf("want: the next page link of %q is %q; got: %q", target, wantSeeMore, got)
	}
}

func TestAdminStreamLeavesOutHiddenAndDeleted(t *testing.T) {
	_, s := adminInstance(t, nil)
	bob := insertNamedActor(t, s, "bob")
	// The rows are not in the order of their time.
	insertAndCommit(t, s, markedInboxObject(bob, "Note", "old", 1))
	insertAndCommit(t, s, markedInboxObject(bob, "Note", "new", 6))
	hidden := markedInboxObject(bob, "Note", "hidden", 2)
	hidden.IsHiddenFromStream = true
	insertAndCommit(t, s, hidden)
	deleted := markedInboxObject(bob, "Note", "deleted", 3)
	deleted.IsDeleted = true
	insertAndCommit(t, s, deleted)
	// The stream keeps transient rows and all types, unlike the inbox.
	transient := markedInboxObject(bob, "Note", "transient", 4)
	transient.IsTransient = true
	insertAndCommit(t, s, transient)
	insertAndCommit(t, s, markedInboxObject(bob, "Delete", "activity", 5))

	checkListedRows(t, (*web.Server).AdminStream, "/admin/stream",
		[]string{"new", "Delete", "transient", "old"}, "")
}

func TestAdminInboxLeavesOutRows(t *testing.T) {
	_, s := adminInstance(t, nil)
	bob := insertNamedActor(t, s, "bob")
	excluded := []string{
		"Accept", "Delete", "Create", "Update", "Undo", "Read", "Reject", "Add", "Remove",
		"EmojiReact",
	}
	for i, apType := range excluded {
		insertAndCommit(t, s, markedInboxObject(bob, apType, fmt.Sprintf("excluded%d", i), i))
	}
	deleted := markedInboxObject(bob, "Note", "deleted", 20)
	deleted.IsDeleted = true
	insertAndCommit(t, s, deleted)
	transient := markedInboxObject(bob, "Note", "transient", 21)
	transient.IsTransient = true
	insertAndCommit(t, s, transient)
	// The inbox keeps rows that the stream hides, and types that it does not know.
	hidden := markedInboxObject(bob, "Note", "hidden", 22)
	hidden.IsHiddenFromStream = true
	insertAndCommit(t, s, hidden)
	insertAndCommit(t, s, markedInboxObject(bob, "Block", "block", 23))

	checkListedRows(t, (*web.Server).AdminInbox, "/admin/inbox", []string{"Block", "hidden"}, "")
}

func TestAdminInboxFilterBy(t *testing.T) {
	tests := []struct {
		name  string
		query string
		want  []string
	}{
		{"one type", "?filter_by=Article", []string{"article"}},
		{"unknown type", "?filter_by=Nothing", nil},
		{"excluded type", "?filter_by=Delete", nil},
		{"last value wins", "?filter_by=Article&filter_by=Note", []string{"note"}},
		{"last value is empty", "?filter_by=Article&filter_by=", []string{"article", "note"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, s := adminInstance(t, nil)
			bob := insertNamedActor(t, s, "bob")
			insertAndCommit(t, s, markedInboxObject(bob, "Note", "note", 1))
			insertAndCommit(t, s, markedInboxObject(bob, "Article", "article", 2))
			insertAndCommit(t, s, markedInboxObject(bob, "Delete", "activity", 3))

			checkListedRows(t, (*web.Server).AdminInbox, "/admin/inbox"+tt.query, tt.want, "")
		})
	}
}

func TestAdminStreamAndInboxPagination(t *testing.T) {
	handlers := []struct {
		name    string
		handler routeFunc
		path    string
	}{
		{"stream", (*web.Server).AdminStream, "/admin/stream"},
		{"inbox", (*web.Server).AdminInbox, "/admin/inbox"},
	}
	cursor := func(minute int) string { return pagination.EncodeCursor(minuteTime(minute)) }
	tests := []struct {
		name        string
		rows        int
		query       string
		want        []string
		wantSeeMore string
	}{
		{"20 rows fit on one page", 20, "", numberedNames("n", 20, 1), ""},
		{"21 rows", 21, "", numberedNames("n", 21, 2), "?cursor=" + cursor(2)},
		{"page after the cursor", 21, "?cursor=" + cursor(2), []string{"n1"}, ""},
		// The count of the remaining rows also uses the cursor.
		{"21 rows after the cursor", 22, "?cursor=" + cursor(22), numberedNames("n", 21, 2),
			"?cursor=" + cursor(2)},
		{"20 rows after the cursor", 22, "?cursor=" + cursor(21), numberedNames("n", 20, 1), ""},
		{"last cursor wins", 3, "?cursor=" + cursor(2) + "&cursor=" + cursor(3),
			[]string{"n2", "n1"}, ""},
		{"last cursor is empty", 3, "?cursor=" + cursor(2) + "&cursor=",
			[]string{"n3", "n2", "n1"}, ""},
	}
	for _, h := range handlers {
		for _, tt := range tests {
			t.Run(h.name+"/"+tt.name, func(t *testing.T) {
				_, s := adminInstance(t, nil)
				insertMarkedNotes(t, s, insertNamedActor(t, s, "bob"), "n", tt.rows)

				checkListedRows(t, h.handler, h.path+tt.query, tt.want, tt.wantSeeMore)
			})
		}
	}
}

func TestAdminInboxPaginationWithFilter(t *testing.T) {
	cursor := func(minute int) string { return pagination.EncodeCursor(minuteTime(minute)) }
	tests := []struct {
		name        string
		notes       int
		query       string
		want        []string
		wantSeeMore string
	}{
		// The count of the remaining rows uses the filter, so the Articles do not count.
		{"20 rows of the type", 20, "?filter_by=Note", numberedNames("n", 20, 1), ""},
		{"21 rows of the type", 21, "?filter_by=Note", numberedNames("n", 21, 2),
			"?cursor=" + cursor(2) + "&filter_by=Note"},
		{"filter and cursor", 3, "?filter_by=Note&cursor=" + cursor(3), []string{"n2", "n1"}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, s := adminInstance(t, nil)
			bob := insertNamedActor(t, s, "bob")
			insertMarkedNotes(t, s, bob, "n", tt.notes)
			insertAndCommit(t, s, markedInboxObject(bob, "Article", "older", 0))
			insertAndCommit(t, s, markedInboxObject(bob, "Article", "newer", 50))

			checkListedRows(t, (*web.Server).AdminInbox, "/admin/inbox"+tt.query,
				tt.want, tt.wantSeeMore)
		})
	}
}

func TestAdminStreamAndInboxBadCursor(t *testing.T) {
	tests := []struct {
		name    string
		handler routeFunc
		target  string
	}{
		{"stream", (*web.Server).AdminStream, "/admin/stream?cursor=bad"},
		{"inbox", (*web.Server).AdminInbox, "/admin/inbox?cursor=bad"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			adminInstance(t, nil)

			w, err := adminGet(t, tt.handler, tt.target)

			if !errors.As(err, new(base64.CorruptInputError)) {
				t.Fatalf("want: the handler of %q returns a base64.CorruptInputError; got: %v",
					tt.target, err)
			}
			// The client gets a 500, as in the original, so there is no other status.
			if serverErr, ok := errors.AsType[*httperror.ServerError](err); ok {
				t.Errorf("want: the handler of %q returns no *httperror.ServerError; got: %v",
					tt.target, serverErr)
			}
			if w.Body.Len() != 0 {
				t.Errorf("want: the handler of %q writes no body; got: %q", tt.target, w.Body)
			}
		})
	}
}

func TestAdminStreamAndInboxShowRelatedObjects(t *testing.T) {
	handlers := []struct {
		name    string
		handler routeFunc
		target  string
	}{
		{"stream", (*web.Server).AdminStream, "/admin/stream"},
		{"inbox", (*web.Server).AdminInbox, "/admin/inbox"},
	}
	for _, h := range handlers {
		t.Run(h.name, func(t *testing.T) {
			_, s := adminInstance(t, nil)
			bob := insertNamedActor(t, s, "bob")
			carol := insertNamedActor(t, s, "carol")
			// The related rows are deleted, so that only their activities list them.
			shared := markedInboxObject(carol, "Note", "shared", 1)
			shared.IsDeleted = true
			insertAndCommit(t, s, shared)
			liked := markedOutboxObject("liked", 2)
			insertAndCommit(t, s, liked)
			upload := &app.Upload{ContentType: "image/png", ContentHash: "likedhash"}
			insertAndCommit(t, s, upload)
			insertAndCommit(t, s, &app.OutboxObjectAttachment{
				Filename: "liked.png", OutboxObjectID: liked.ID, UploadID: upload.ID,
			})
			announce := markedInboxObject(bob, "Announce", "announce", 3)
			announce.RelatesToInboxObjectID = &shared.ID
			insertAndCommit(t, s, announce)
			like := markedInboxObject(bob, "Like", "like", 4)
			like.RelatesToOutboxObjectID = &liked.ID
			insertAndCommit(t, s, like)

			body := adminPage(t, h.handler, h.target)

			if diff := cmp.Diff([]string{"liked", "shared"}, listedRows(body)); diff != "" {
				t.Errorf("the rows of %q returned diff (-want,+got):\n%s", h.target, diff)
			}
			// The attachment of the liked object, and the actor of the shared object.
			for _, want := range []string{"liked.png", "@carol@remote.example"} {
				if !strings.Contains(body, want) {
					t.Errorf("want: the page of %q contains %q; got: %q", h.target, want, body)
				}
			}
		})
	}
}

func TestAdminStreamAndInboxFollowerMetadata(t *testing.T) {
	handlers := []struct {
		name    string
		handler routeFunc
		target  string
	}{
		{"stream", (*web.Server).AdminStream, "/admin/stream"},
		{"inbox", (*web.Server).AdminInbox, "/admin/inbox"},
	}
	for _, h := range handlers {
		t.Run(h.name, func(t *testing.T) {
			_, s := adminInstance(t, nil)
			bob := insertNamedActor(t, s, "bob")
			insertAndCommit(t, s, markedInboxObject(bob, "Follow", "follow", 1))
			request := markedOutboxObject("request", 2)
			insertAndCommit(t, s, request)
			insertAndCommit(t, s, &app.Following{
				ActorID: bob.ID, OutboxObjectID: request.ID, APActorID: bob.APIDColumn,
			})
			// Only the page of an admin shows the relations of an actor.

			w, err := adminGetLoggedIn(t, h.handler, h.target)
			if err != nil {
				t.Fatalf("want: the handler of %q returns no error; got: %v", h.target, err)
			}

			const want = "<li>already following</li>"
			if !strings.Contains(w.Body.String(), want) {
				t.Errorf("want: the page of %q contains %q; got: %q", h.target, want, w.Body)
			}
		})
	}
}

var (
	threadRegex = regexp.MustCompile(
		`(?s)<div class="actor-action">\s*With(.*?)</div>|mark-([a-z0-9]+)`)
	remoteHandleRegex = regexp.MustCompile(`@([a-z0-9]+)@remote\.example`)
)

// listedThreads returns one text for each thread of the page, in their order: the name of the
// marker of its message, then the names of its actors.
func listedThreads(body string) []string {
	var threads []string
	var actors string
	var inThread bool
	for _, match := range threadRegex.FindAllStringSubmatch(body, -1) {
		switch {
		case match[2] == "":
			actors, inThread = "", true
			for _, handle := range remoteHandleRegex.FindAllStringSubmatch(match[1], -1) {
				actors += " " + handle[1]
			}
		case inThread:
			threads, inThread = append(threads, match[2]+":"+actors), false
		}
	}
	return threads
}

// directInboxMessage returns a new direct message of the inbox in the thread apContext.
func directInboxMessage(actor *app.Actor, apContext, name string, minute int) *app.InboxObject {
	row := markedInboxObject(actor, "Note", name, minute)
	row.APContextColumn = &apContext
	row.VisibilityColumn = app.VisibilityDirect
	return row
}

// directOutboxMessage returns a new direct message of the outbox in the thread apContext, with
// the tags.
func directOutboxMessage(apContext, name string, minute int, tags ...any) *app.OutboxObject {
	row := markedOutboxObject(name, minute)
	row.APContextColumn = &apContext
	row.VisibilityColumn = app.VisibilityDirect
	row.ObjectData["tag"] = tags
	return row
}

// mentionOfActor returns the tag that mentions the remote actor name.
func mentionOfActor(name string) map[string]any {
	return map[string]any{"type": "Mention", "href": exampleActorID(name)}
}

// checkThreads compares the threads of the page of target.
func checkThreads(t testing.TB, target string, want ...string) {
	t.Helper()
	body := adminPage(t, (*web.Server).AdminDirectMessages, target)
	if diff := cmp.Diff(want, listedThreads(body), cmpopts.EquateEmpty()); diff != "" {
		t.Errorf("the threads of %q returned diff (-want,+got):\n%s", target, diff)
	}
}

func TestAdminDirectMessagesGroupsByContext(t *testing.T) {
	_, s := adminInstance(t, nil)
	// The page lists the actors of a thread in the order of their IDs, not of their names.
	carol := insertNamedActor(t, s, "carol")
	bob := insertNamedActor(t, s, "bob")
	insertNamedActor(t, s, "dan")

	// The last message of "sent" is ours. Its mention does not add an actor.
	insertAndCommit(t, s, directInboxMessage(bob, "sent", "sentfirst", 1))
	insertAndCommit(t, s, directInboxMessage(carol, "sent", "sentsecond", 2))
	insertAndCommit(t, s, directOutboxMessage("sent", "sentlast", 10, mentionOfActor("dan")))
	// The last message of "received" is from the inbox, and bob sent two.
	insertAndCommit(t, s, directOutboxMessage("received", "receivedfirst", 3))
	insertAndCommit(t, s, directInboxMessage(bob, "received", "receivedsecond", 4))
	insertAndCommit(t, s, directInboxMessage(bob, "received", "receivedlast", 20))
	// At the same time, the message of the outbox is the last one.
	insertAndCommit(t, s, directInboxMessage(bob, "tie", "tieinbox", 15))
	insertAndCommit(t, s, directOutboxMessage("tie", "tieoutbox", 15))

	checkThreads(t, "/admin/direct_messages",
		"receivedlast: bob", "tieoutbox: bob", "sentlast: carol bob")
}

func TestAdminDirectMessagesLeavesOutRows(t *testing.T) {
	_, s := adminInstance(t, nil)
	bob := insertNamedActor(t, s, "bob")
	insertAndCommit(t, s, directInboxMessage(bob, "thread", "kept", 1))

	public := directInboxMessage(bob, "thread", "public", 2)
	public.VisibilityColumn = app.VisibilityPublic
	insertAndCommit(t, s, public)
	deleted := directInboxMessage(bob, "thread", "deleted", 3)
	deleted.IsDeleted = true
	insertAndCommit(t, s, deleted)
	transient := directInboxMessage(bob, "thread", "transient", 4)
	transient.IsTransient = true
	insertAndCommit(t, s, transient)
	noContext := directInboxMessage(bob, "", "nocontext", 5)
	noContext.APContextColumn = nil
	insertAndCommit(t, s, noContext)

	sentPublic := directOutboxMessage("thread", "sentpublic", 6)
	sentPublic.VisibilityColumn = app.VisibilityPublic
	insertAndCommit(t, s, sentPublic)
	sentDeleted := directOutboxMessage("thread", "sentdeleted", 7)
	sentDeleted.IsDeleted = true
	insertAndCommit(t, s, sentDeleted)
	sentTransient := directOutboxMessage("thread", "senttransient", 8)
	sentTransient.IsTransient = true
	insertAndCommit(t, s, sentTransient)
	sentNoContext := directOutboxMessage("", "sentnocontext", 9)
	sentNoContext.APContextColumn = nil
	insertAndCommit(t, s, sentNoContext)

	// The route ignores the cursor, which is older than the row here.
	checkThreads(t, "/admin/direct_messages?cursor="+pagination.EncodeCursor(minuteTime(0)),
		"kept: bob")
}

func TestAdminDirectMessagesMentionedActors(t *testing.T) {
	_, s := adminInstance(t, nil)
	insertNamedActor(t, s, "carol")
	insertNamedActor(t, s, "bob")
	insertNamedActor(t, s, "dan")
	// The actors are in the order of their IDs in ActivityPub, each one time.
	insertAndCommit(t, s, directOutboxMessage("thread", "sent", 1,
		mentionOfActor("carol"),
		mentionOfActor("bob"),
		mentionOfActor("carol"),
		mentionOfActor("unknown"),
		map[string]any{"type": "Hashtag", "href": exampleActorID("dan")},
		map[string]any{"type": "Mention", "href": 1},
	))

	checkThreads(t, "/admin/direct_messages", "sent: bob carol")
}

func TestAdminDirectMessagesBadTags(t *testing.T) {
	tests := []struct {
		name    string
		tag     map[string]any
		wantErr string
	}{
		{"tag without type", map[string]any{"href": exampleActorID("bob")}, "no type"},
		{"mention without href", map[string]any{"type": "Mention"}, "no href"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, s := adminInstance(t, nil)
			insertAndCommit(t, s, directOutboxMessage("thread", "sent", 1, tt.tag))

			w, err := adminGet(t, (*web.Server).AdminDirectMessages, "/admin/direct_messages")

			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("want: AdminDirectMessages() returns an error with %q; got: %v",
					tt.wantErr, err)
			}
			if w.Body.Len() != 0 {
				t.Errorf("want: AdminDirectMessages() writes no body; got: %q", w.Body)
			}
		})
	}
}

// The route reads the mentions only for a thread that has no actor.
func TestAdminDirectMessagesIgnoresTagsOfAnsweredThread(t *testing.T) {
	_, s := adminInstance(t, nil)
	bob := insertNamedActor(t, s, "bob")
	insertAndCommit(t, s, directInboxMessage(bob, "thread", "received", 1))
	insertAndCommit(t, s, directOutboxMessage("thread", "sent", 2, map[string]any{"type": "Mention"}))

	checkThreads(t, "/admin/direct_messages", "sent: bob")
}

// Tests of AdminOutbox, GetNotifications, AdminObject and AdminProfile.

const (
	aliceID = "https://remote.example/users/alice"
	bobID   = "https://remote.example/users/bob"
	// The queries give one text for each row, so that a test compares whole rows.
	newFlagsQuery = `SELECT id || ' new=' || is_new FROM notifications ORDER BY id`
)

// rowMarkerRegex matches the text that names a row in a page.
var rowMarkerRegex = regexp.MustCompile(`mark-[a-z]+-[0-9]+`)

// cursorLinkRegex matches the target of the "See more" link.
var cursorLinkRegex = regexp.MustCompile(`href="([^"]*cursor=[^"]*)"`)

// numberedRowTime returns the time of the row number n. A larger n is a newer row.
func numberedRowTime(n int) time.Time {
	return time.Date(1980, time.January, 2, 3, n, 5, 0, time.UTC)
}

// loggedInPage is adminGetLoggedIn for a request that must give a page.
func loggedInPage(t testing.TB, handler routeFunc, target string) string {
	t.Helper()
	w, err := adminGetLoggedIn(t, handler, target)
	if err != nil {
		t.Fatalf("want: the handler of %s returns no error; got: %v", target, err)
	}
	if w.Code != http.StatusOK {
		t.Errorf("want: the handler of %s answers the status 200; got: %d", target, w.Code)
	}
	return w.Body.String()
}

// checkMarkers compares the markers of the page of target, in their order, and the target
// of its "See more" link. wantNext is "" for a page with no link.
func checkMarkers(t testing.TB, target, page string, want []string, wantNext string) {
	t.Helper()
	if diff := cmp.Diff(want, rowMarkerRegex.FindAllString(page, -1)); diff != "" {
		t.Errorf("markers of the page of %s returned diff (-want,+got):\n%s", target, diff)
	}
	var next string
	if match := cursorLinkRegex.FindStringSubmatch(page); match != nil {
		next = match[1]
	}
	if next != wantNext {
		t.Errorf("want: the page of %s links to the next page %q; got: %q", target, wantNext, next)
	}
}

// markerRange returns the markers of the rows from the number newest down to oldest.
func markerRange(kind string, newest, oldest int) []string {
	var markers []string
	for n := newest; n >= oldest; n-- {
		markers = append(markers, fmt.Sprintf("mark-%s-%d", kind, n))
	}
	return markers
}

// insertOutboxObject inserts an outbox row of the type apType, number n. Its content is marker.
func insertOutboxObject(
	t testing.TB, s *database.Session, n int, apType, marker string,
	change func(*app.OutboxObject),
) *app.OutboxObject {
	t.Helper()
	publicID := fmt.Sprintf("%032d", n)
	apID := baseURL + "/o/" + publicID
	row := &app.OutboxObject{
		PublicID:     publicID,
		APTypeColumn: apType,
		APIDColumn:   apID,
		ObjectData: app.ObjectData{
			"id": apID, "type": apType, "content": "<p>" + marker + "</p>",
		},
		APPublishedAtColumn: numberedRowTime(n),
		VisibilityColumn:    app.VisibilityPublic,
	}
	if change != nil {
		change(row)
	}
	insertAndCommit(t, s, row)
	return row
}

// insertActorWithID inserts the remote actor actorID with the handle "@name@remote.example".
func insertActorWithID(t testing.TB, s *database.Session, actorID, name string) *app.Actor {
	t.Helper()
	handle := "@" + name + "@remote.example"
	row := &app.Actor{
		APIDColumn: actorID,
		ActorObject: app.ActorObject{
			"id": actorID, "type": "Person", "preferredUsername": name, "name": name,
		},
		APTypeColumn: "Person",
		HandleColumn: &handle,
	}
	insertAndCommit(t, s, row)
	return row
}

// insertInboxObject inserts an inbox row of actor of the type apType, number n. Its content is
// marker. The row is n minutes newer in ap_published_at than the row number 0.
func insertInboxObject(
	t testing.TB, s *database.Session, actor *app.Actor, n int, apType, marker string,
	change func(*app.InboxObject),
) *app.InboxObject {
	t.Helper()
	apID := fmt.Sprintf("https://remote.example/o/%d", n)
	row := &app.InboxObject{
		ActorID:         actor.ID,
		Server:          "remote.example",
		APActorIDColumn: actor.APIDColumn,
		APTypeColumn:    apType,
		APIDColumn:      apID,
		ObjectData: app.ObjectData{
			"id": apID, "type": apType, "attributedTo": actor.APIDColumn,
			"content": "<p>" + marker + "</p>",
		},
		APPublishedAtColumn: numberedRowTime(n),
		VisibilityColumn:    app.VisibilityPublic,
	}
	if change != nil {
		change(row)
	}
	insertAndCommit(t, s, row)
	return row
}

// insertFollowing inserts the row that says that the local actor follows actor.
func insertFollowing(t testing.TB, s *database.Session, actor *app.Actor, outboxObjectID int64) {
	t.Helper()
	insertAndCommit(t, s, &app.Following{
		ActorID:        actor.ID,
		OutboxObjectID: outboxObjectID,
		APActorID:      actor.APIDColumn,
	})
}

// insertNotification inserts a new notification of the type notificationType, number n.
func insertNotification(
	t testing.TB, s *database.Session, n int, notificationType app.NotificationType,
	change func(*app.Notification),
) {
	t.Helper()
	row := &app.Notification{
		CreatedAt:        numberedRowTime(n),
		NotificationType: &notificationType,
		IsNew:            true,
	}
	if change != nil {
		change(row)
	}
	isNew := row.IsNew
	insertAndCommit(t, s, row)
	if isNew {
		return
	}
	// The default of the column is true, so an insert cannot write false.
	ctx := context.Background()
	row.IsNew = false
	if err := s.Update(ctx, row, "is_new"); err != nil {
		t.Fatalf("want: Session.Update() of the notification %d returns no error; got: %v", n, err)
	}
	if err := s.Commit(ctx); err != nil {
		t.Fatalf("want: Session.Commit() of the notification %d returns no error; got: %v", n, err)
	}
}

// insertMentions inserts the notifications 1 to count. Each one is a mention by an object
// with the marker "mark-mention-n". change can be nil.
func insertMentions(
	t testing.TB, s *database.Session, count int, change func(int, *app.Notification),
) {
	t.Helper()
	actor := insertActorWithID(t, s, aliceID, "alice")
	for n := 1; n <= count; n++ {
		object := insertInboxObject(t, s, actor, n, "Note", fmt.Sprintf("mark-mention-%d", n), nil)
		insertNotification(t, s, n, app.NotificationTypeMention, func(row *app.Notification) {
			row.ActorID, row.InboxObjectID = &actor.ID, &object.ID
			if change != nil {
				change(n, row)
			}
		})
	}
}

// newFlagRows returns the rows of newFlagsQuery for the notifications 1 to count, where
// isNew gives the flag of each one.
func newFlagRows(count int, isNew func(int) bool) []string {
	var rows []string
	for n := 1; n <= count; n++ {
		flag := 0
		if isNew(n) {
			flag = 1
		}
		rows = append(rows, fmt.Sprintf("%d new=%d", n, flag))
	}
	return rows
}

// checkNotFound checks that err is the 404 of the handler name.
func checkNotFound(t testing.TB, name string, err error) {
	t.Helper()
	serverErr, ok := errors.AsType[*httperror.ServerError](err)
	if !ok {
		t.Fatalf("want: %s() returns a *httperror.ServerError; got: %v", name, err)
	}
	want := &httperror.ServerError{Status: http.StatusNotFound, Detail: "Not Found"}
	if diff := cmp.Diff(want, serverErr); diff != "" {
		t.Errorf("%s() error returned diff (-want,+got):\n%s", name, diff)
	}
}

// checkMissingParam checks that err says that the request of the handler name has no query
// parameter param.
func checkMissingParam(t testing.TB, name, param string, err error) {
	t.Helper()
	validationErr, ok := errors.AsType[*form.ValidationError](err)
	if !ok {
		t.Fatalf("want: %s() returns a *form.ValidationError; got: %v", name, err)
	}
	want := &form.ValidationError{Errors: []form.FieldError{{
		Loc: []any{"query", param}, Msg: "field required", Type: "value_error.missing",
	}}}
	if diff := cmp.Diff(want, validationErr); diff != "" {
		t.Errorf("%s() error returned diff (-want,+got):\n%s", name, diff)
	}
}

// checkInternalError checks that err is an error that gives a 500.
func checkInternalError(t testing.TB, name string, err error) {
	t.Helper()
	if err == nil {
		t.Fatalf("want: %s() returns an error; got: none", name)
	}
	if errors.As(err, new(*httperror.ServerError)) || errors.As(err, new(*form.ValidationError)) {
		t.Errorf("want: %s() returns an error that gives a 500; got: %v", name, err)
	}
}

func TestAdminOutboxLeavesOutRows(t *testing.T) {
	_, s := adminInstance(t, nil)
	for n := 1; n <= 20; n++ {
		insertOutboxObject(t, s, n, "Note", fmt.Sprintf("mark-note-%d", n), nil)
	}
	// The newer rows that the page leaves out. They take none of the 20 places.
	insertOutboxObject(t, s, 21, "Accept", "mark-accept-21", nil)
	insertOutboxObject(t, s, 22, "Delete", "mark-delete-22", nil)
	insertOutboxObject(t, s, 23, "Update", "mark-update-23", nil)
	insertOutboxObject(t, s, 24, "Note", "mark-deleted-24", func(o *app.OutboxObject) { o.IsDeleted = true })
	insertOutboxObject(t, s, 25, "Note", "mark-transient-25",
		func(o *app.OutboxObject) { o.IsTransient = true })

	page := loggedInPage(t, (*web.Server).AdminOutbox, "/admin/outbox")

	checkMarkers(t, "/admin/outbox", page, markerRange("note", 20, 1), "")
}

func TestAdminOutboxPages(t *testing.T) {
	// The odd rows are notes and the even rows are articles: 21 of each.
	const count = 42
	everyOther := func(kind string, newest, oldest int) []string {
		var markers []string
		for n := newest; n >= oldest; n -= 2 {
			markers = append(markers, fmt.Sprintf("mark-%s-%d", kind, n))
		}
		return markers
	}
	mixed := func(newest, oldest int) []string {
		var markers []string
		for n := newest; n >= oldest; n-- {
			kind := "article"
			if n%2 == 1 {
				kind = "note"
			}
			markers = append(markers, fmt.Sprintf("mark-%s-%d", kind, n))
		}
		return markers
	}
	next := func(n int) string {
		return baseURL + "/admin/outbox?cursor=" + pagination.EncodeCursor(numberedRowTime(n))
	}

	tests := []struct {
		name     string
		query    url.Values
		want     []string
		wantNext string
	}{
		{name: "first page", want: mixed(42, 23), wantNext: next(23)},
		{
			name:     "empty values are missing values",
			query:    url.Values{"cursor": {""}, "filter_by": {""}},
			want:     mixed(42, 23),
			wantNext: next(23),
		},
		{
			name:  "cursor with 20 older rows",
			query: url.Values{"cursor": {pagination.EncodeCursor(numberedRowTime(21))}},
			want:  mixed(20, 1),
		},
		{
			name:     "filter",
			query:    url.Values{"filter_by": {"Note"}},
			want:     everyOther("note", 41, 3),
			wantNext: next(3) + "&amp;filter_by=Note",
		},
		{
			name: "filter and cursor",
			query: url.Values{
				"filter_by": {"Article"}, "cursor": {pagination.EncodeCursor(numberedRowTime(6))},
			},
			want: everyOther("article", 4, 2),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, s := adminInstance(t, nil)
			for n := 1; n <= count; n++ {
				apType, kind := "Article", "article"
				if n%2 == 1 {
					apType, kind = "Note", "note"
				}
				insertOutboxObject(t, s, n, apType, fmt.Sprintf("mark-%s-%d", kind, n), nil)
			}
			target := "/admin/outbox?" + tt.query.Encode()

			page := loggedInPage(t, (*web.Server).AdminOutbox, target)

			checkMarkers(t, target, page, tt.want, tt.wantNext)
		})
	}
}

func TestAdminOutboxLoadsRelations(t *testing.T) {
	_, s := adminInstance(t, nil)
	alice := insertActorWithID(t, s, aliceID, "alice")
	bob := insertActorWithID(t, s, bobID, "mark-followed-1")
	shared := insertInboxObject(t, s, alice, 1, "Note", "mark-shared-1", nil)
	// The liked note is deleted, so the page shows it only as the object of the Like.
	liked := insertOutboxObject(t, s, 1, "Note", "mark-liked-1",
		func(o *app.OutboxObject) { o.IsDeleted = true })
	follow := insertOutboxObject(t, s, 2, "Follow", "mark-unused-2",
		func(o *app.OutboxObject) { o.RelatesToActorID = &bob.ID })
	insertOutboxObject(t, s, 3, "Like", "mark-unused-3",
		func(o *app.OutboxObject) { o.RelatesToOutboxObjectID = &liked.ID })
	insertOutboxObject(t, s, 4, "Announce", "mark-unused-4",
		func(o *app.OutboxObject) { o.RelatesToInboxObjectID = &shared.ID })
	insertFollowing(t, s, bob, follow.ID)

	page := loggedInPage(t, (*web.Server).AdminOutbox, "/admin/outbox")

	// The box of the followed actor writes its name more than one time.
	want := []string{"mark-shared-1", "mark-liked-1", "mark-followed-1"}
	got := slices.Compact(rowMarkerRegex.FindAllString(page, -1))
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("AdminOutbox() markers returned diff (-want,+got):\n%s", diff)
	}
	// The relations of the followed actor give this text.
	if fragment := "already following"; !strings.Contains(page, fragment) {
		t.Errorf("want: AdminOutbox() writes %q; got: %q", fragment, page)
	}
}

func TestAdminOutboxBadCursor(t *testing.T) {
	adminInstance(t, nil)

	_, err := adminGetLoggedIn(t, (*web.Server).AdminOutbox, "/admin/outbox?cursor=bad")

	checkInternalError(t, "AdminOutbox", err)
}

func TestGetNotificationsMarksThePageAsRead(t *testing.T) {
	_, s := adminInstance(t, nil)
	// The page holds the notifications 23 to 4. The next pages hold 3, 2 and 1, and only 2
	// of them are new. The notification 10 is not new.
	insertMentions(t, s, 23, func(n int, row *app.Notification) {
		row.IsNew = n != 10 && n != 2
	})

	page := loggedInPage(t, (*web.Server).GetNotifications, "/admin/notifications")

	checkMarkers(t, "/admin/notifications", page, markerRange("mention", 23, 4),
		"?cursor="+pagination.EncodeCursor(numberedRowTime(4)))
	// The page shows the flags as they were before the request.
	if got := strings.Count(page, `<span class="new">new</span>`); got != 19 {
		t.Errorf("want: GetNotifications() marks 19 notifications as new; got: %d", got)
	}
	text := strings.Join(strings.Fields(page), " ")
	// The admin menu counts all new notifications. The link counts those of the next pages.
	for _, fragment := range []string{"Notifications</a> (21)", "See more (2 unread left)"} {
		if !strings.Contains(text, fragment) {
			t.Errorf("want: GetNotifications() writes %q; got: %q", fragment, text)
		}
	}
	checkCommitted(t, newFlagsQuery,
		newFlagRows(23, func(n int) bool { return n == 3 || n == 1 })...)
}

func TestGetNotificationsCursor(t *testing.T) {
	_, s := adminInstance(t, nil)
	insertMentions(t, s, 4, nil)
	target := "/admin/notifications?" +
		url.Values{"cursor": {pagination.EncodeCursor(numberedRowTime(3))}}.Encode()

	page := loggedInPage(t, (*web.Server).GetNotifications, target)

	checkMarkers(t, target, page, markerRange("mention", 2, 1), "")
	checkCommitted(t, newFlagsQuery, newFlagRows(4, func(n int) bool { return n >= 3 })...)
}

func TestGetNotificationsBadCursor(t *testing.T) {
	_, s := adminInstance(t, nil)
	insertMentions(t, s, 1, nil)

	_, err := adminGetLoggedIn(t, (*web.Server).GetNotifications, "/admin/notifications?cursor=bad")

	checkInternalError(t, "GetNotifications", err)
	checkCommitted(t, newFlagsQuery, "1 new=1")
}

func TestGetNotificationsKeepsNewFlagsWhenThePageFails(t *testing.T) {
	_, s := adminInstance(t, nil)
	// The line of a mention needs an actor, so the page does not render.
	insertNotification(t, s, 1, app.NotificationTypeMention, nil)

	w, err := adminGetLoggedIn(t, (*web.Server).GetNotifications, "/admin/notifications")

	checkInternalError(t, "GetNotifications", err)
	if w.Body.Len() != 0 {
		t.Errorf("want: GetNotifications() writes no body; got: %q", w.Body.String())
	}
	checkCommitted(t, newFlagsQuery, "1 new=1")
}

func TestGetNotificationsLoadsRelations(t *testing.T) {
	_, s := adminInstance(t, nil)
	alice := insertActorWithID(t, s, aliceID, "alice")
	liked := insertOutboxObject(t, s, 1, "Note", "mark-liked-1", nil)
	mentioned := insertOutboxObject(t, s, 2, "Note", "mark-mentioned-2", nil)
	webmention := storedMention("https://other.example/mark-source-1", noteURL, mentioned.ID)
	insertAndCommit(t, s, webmention)
	insertNotification(t, s, 1, app.NotificationTypeNewWebmention, func(row *app.Notification) {
		row.OutboxObjectID, row.WebmentionID = &mentioned.ID, &webmention.ID
	})
	insertNotification(t, s, 2, app.NotificationTypeLike, func(row *app.Notification) {
		row.ActorID, row.OutboxObjectID = &alice.ID, &liked.ID
	})

	page := loggedInPage(t, (*web.Server).GetNotifications, "/admin/notifications")

	// The source of the Webmention is the target and the text of a link.
	checkMarkers(t, "/admin/notifications", page,
		[]string{"mark-liked-1", "mark-source-1", "mark-source-1", "mark-mentioned-2"}, "")
}

func TestAdminObjectNeedsAPID(t *testing.T) {
	adminInstance(t, nil)

	_, err := adminGetLoggedIn(t, (*web.Server).AdminObject, "/admin/object")

	checkMissingParam(t, "AdminObject", "ap_id", err)
}

func TestAdminObjectNotFound(t *testing.T) {
	tests := []struct {
		name string
		apID string
	}{
		{"unknown remote object", "https://remote.example/o/99"},
		{"unknown local object", missingURL},
		{"deleted remote object", "https://remote.example/o/1"},
		{"deleted local object", baseURL + "/o/00000000000000000000000000000002"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, s := adminInstance(t, nil)
			alice := insertActorWithID(t, s, aliceID, "alice")
			insertInboxObject(t, s, alice, 1, "Note", "mark-note-1",
				func(o *app.InboxObject) { o.IsDeleted = true })
			insertOutboxObject(t, s, 2, "Note", "mark-note-2",
				func(o *app.OutboxObject) { o.IsDeleted = true })

			_, err := adminGetLoggedIn(t, (*web.Server).AdminObject,
				"/admin/object?"+url.Values{"ap_id": {tt.apID}}.Encode())

			checkNotFound(t, "AdminObject", err)
		})
	}
}

func TestAdminObjectShowsTheConversation(t *testing.T) {
	const rootID = "https://remote.example/o/1"
	const replyID = baseURL + "/o/00000000000000000000000000000002"
	tests := []struct {
		name string
		apID string
	}{
		{"remote object", rootID},
		{"local object", replyID},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, s := adminInstance(t, nil)
			alice := insertActorWithID(t, s, aliceID, "alice")
			conversation := rootID
			insertInboxObject(t, s, alice, 1, "Note", "mark-root-1", func(o *app.InboxObject) {
				o.Conversation = &conversation
			})
			// The admin also sees a direct message of the conversation.
			insertOutboxObject(t, s, 2, "Note", "mark-reply-2", func(o *app.OutboxObject) {
				o.Conversation = &conversation
				o.VisibilityColumn = app.VisibilityDirect
				o.ObjectData["inReplyTo"] = rootID
			})
			target := "/admin/object?" + url.Values{"ap_id": {tt.apID}}.Encode()

			page := loggedInPage(t, (*web.Server).AdminObject, target)

			// The head of the page of a local object also holds its text.
			_, body, found := strings.Cut(page, "<body>")
			if !found {
				t.Fatalf("want: AdminObject() writes a <body>; got: %q", page)
			}
			checkMarkers(t, target, body, []string{"mark-root-1", "mark-reply-2"}, "")
		})
	}
}

func TestAdminProfileNeedsActorID(t *testing.T) {
	adminInstance(t, nil)

	_, err := adminGetLoggedIn(t, (*web.Server).AdminProfile, "/admin/profile")

	checkMissingParam(t, "AdminProfile", "actor_id", err)
}

func TestAdminProfileUnknownActor(t *testing.T) {
	adminInstance(t, nil)

	_, err := adminGetLoggedIn(t, (*web.Server).AdminProfile,
		"/admin/profile?"+url.Values{"actor_id": {aliceID}}.Encode())

	checkNotFound(t, "AdminProfile", err)
}

func TestAdminProfileListsPostsAndShares(t *testing.T) {
	_, s := adminInstance(t, nil)
	alice := insertActorWithID(t, s, aliceID, "alice")
	bob := insertActorWithID(t, s, bobID, "bob")
	shared := insertInboxObject(t, s, bob, 1, "Note", "mark-shared-1", nil)
	sharedLocal := insertOutboxObject(t, s, 2, "Note", "mark-local-2", nil)
	insertInboxObject(t, s, alice, 3, "Note", "mark-note-3", nil)
	insertInboxObject(t, s, alice, 4, "Article", "mark-article-4", nil)
	insertInboxObject(t, s, alice, 5, "Video", "mark-video-5", nil)
	insertInboxObject(t, s, alice, 6, "Page", "mark-page-6", nil)
	insertInboxObject(t, s, alice, 7, "Announce", "mark-unused-7",
		func(o *app.InboxObject) { o.RelatesToInboxObjectID = &shared.ID })
	insertInboxObject(t, s, alice, 8, "Announce", "mark-unused-8",
		func(o *app.InboxObject) { o.RelatesToOutboxObjectID = &sharedLocal.ID })
	// The page leaves out these rows.
	insertInboxObject(t, s, alice, 9, "Question", "mark-question-9", nil)
	insertInboxObject(t, s, alice, 10, "Note", "mark-deleted-10",
		func(o *app.InboxObject) { o.IsDeleted = true })
	insertFollowing(t, s, alice, sharedLocal.ID)
	target := "/admin/profile?" + url.Values{"actor_id": {aliceID}}.Encode()

	page := loggedInPage(t, (*web.Server).AdminProfile, target)

	checkMarkers(t, target, page, []string{
		"mark-local-2", "mark-shared-1", "mark-page-6", "mark-video-5", "mark-article-4", "mark-note-3",
	}, "")
	// The relations of the actor give this text.
	if fragment := "already following"; !strings.Contains(page, fragment) {
		t.Errorf("want: AdminProfile() writes %q; got: %q", fragment, page)
	}
}

func TestAdminProfilePages(t *testing.T) {
	// The created_at of the row n is one day after its ap_published_at.
	createdAt := func(n int) time.Time { return numberedRowTime(n).AddDate(0, 0, 1) }
	// The original makes the cursor from created_at, although the list uses
	// ap_published_at.
	next := "?actor_id=" + aliceID + "&amp;cursor=" +
		pagination.EncodeCursor(createdAt(2))
	tests := []struct {
		name     string
		cursor   string
		want     []string
		wantNext string
	}{
		{name: "first page", want: markerRange("note", 21, 2), wantNext: next},
		{name: "empty cursor", want: markerRange("note", 21, 2), wantNext: next},
		{
			name:   "cursor",
			cursor: pagination.EncodeCursor(numberedRowTime(3)),
			want:   markerRange("note", 2, 1),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, s := adminInstance(t, nil)
			alice := insertActorWithID(t, s, aliceID, "alice")
			for n := 1; n <= 21; n++ {
				insertInboxObject(t, s, alice, n, "Note", fmt.Sprintf("mark-note-%d", n),
					func(o *app.InboxObject) { o.CreatedAt = createdAt(n) })
			}
			query := url.Values{"actor_id": {aliceID}}
			if tt.name != "first page" {
				query.Set("cursor", tt.cursor)
			}
			target := "/admin/profile?" + query.Encode()

			page := loggedInPage(t, (*web.Server).AdminProfile, target)

			checkMarkers(t, target, page, tt.want, tt.wantNext)
		})
	}
}

func TestAdminProfileBadCursor(t *testing.T) {
	_, s := adminInstance(t, nil)
	insertActorWithID(t, s, aliceID, "alice")
	query := url.Values{"actor_id": {aliceID}, "cursor": {"bad"}}

	_, err := adminGetLoggedIn(t, (*web.Server).AdminProfile, "/admin/profile?"+query.Encode())

	checkInternalError(t, "AdminProfile", err)
}

// Tests of the actions, from AdminActionsForceDelete to AdminActionsUnpin.

const (
	testDomainAliceID    = "https://remote.test/users/alice"
	testDomainAliceInbox = testDomainAliceID + "/inbox"
	testDomainNoteID     = "https://remote.test/notes/1"
	followActivityID     = "https://remote.test/activities/follow"
	likeActivityID       = "https://remote.test/activities/like"
	actionRedirectURL    = "/admin/inbox"
)

// The queries give one text for each row, so that a test compares whole rows.
const (
	actionOutboxQuery = `SELECT ap_type || ' deleted=' || is_deleted || ' pinned=' || is_pinned ||
		' object=' || ifnull(activity_object_ap_id, 'NULL') FROM outbox ORDER BY id`
	deliveriesQuery = `SELECT o.ap_type || ' -> ' || d.recipient FROM outgoing_activity d
		JOIN outbox o ON o.id = d.outbox_object_id ORDER BY d.id`
	inboxStateQuery = `SELECT ap_id || ' deleted=' || is_deleted || ' bookmarked=' || is_bookmarked ||
		' liked=' || ifnull((SELECT ap_type FROM outbox
			WHERE outbox.ap_id = inbox.liked_via_outbox_object_ap_id), 'NULL') ||
		' announced=' || ifnull((SELECT ap_type FROM outbox
			WHERE outbox.ap_id = inbox.announced_via_outbox_object_ap_id), 'NULL')
		FROM inbox ORDER BY id`
	actorFlagsQuery = `SELECT 'blocked=' || is_blocked || ' hidden=' ||
		are_announces_hidden_from_stream FROM actor`
	notificationStateQuery = `SELECT notification_type || ' accepted=' ||
		ifnull(is_accepted, 'NULL') || ' rejected=' || ifnull(is_rejected, 'NULL')
		FROM notifications ORDER BY id`
	followerQuery   = `SELECT ap_actor_id FROM follower`
	likesCountQuery = `SELECT 'likes=' || likes_count FROM outbox WHERE ap_type = 'Note'`
)

// postAction calls action with a POST of body, inside the session middleware.
func postAction(action routeFunc, contentType, body string) (*httptest.ResponseRecorder, error) {
	var err error
	handler := database.SessionMiddleware(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			err = action(&web.Server{}, w, r)
		}))
	r := httptest.NewRequest(http.MethodPost, baseURL+"/admin/actions", strings.NewReader(body))
	r.Header.Set("Content-Type", contentType)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	return w, err
}

// checkActionRedirect calls action with the field name set to value and with a redirect_url,
// and checks that it redirects there.
func checkActionRedirect(t testing.TB, action routeFunc, name, value string) {
	t.Helper()
	fields := url.Values{name: {value}, "redirect_url": {actionRedirectURL}}
	w, err := postAction(action, urlEncodedCT, fields.Encode())
	checkRedirect(t, name+"="+value, w, err, actionRedirectURL)
}

// openWithAlice sets up an instance with an empty database that has one actor, the remote actor
// alice. The row of alice is new, so no action fetches alice again.
func openWithAlice(t testing.TB) (*database.Session, *app.Actor) {
	t.Helper()
	_, s := adminInstance(t, nil)
	handle := "@alice@remote.test"
	alice := &app.Actor{
		APIDColumn: testDomainAliceID,
		ActorObject: app.ActorObject{
			"id": testDomainAliceID, "type": "Person", "preferredUsername": "alice", "inbox": testDomainAliceInbox,
		},
		APTypeColumn: "Person",
		HandleColumn: &handle,
	}
	insertAndCommit(t, s, alice)
	return s, alice
}

// sentInboxObject returns a new public inbox row of object, which actor sent.
func sentInboxObject(actor *app.Actor, apType, apID string, object app.ObjectData) *app.InboxObject {
	object["id"], object["type"], object["actor"] = apID, apType, actor.APIDColumn
	row := &app.InboxObject{
		ActorID:             actor.ID,
		Server:              "remote.test",
		APActorIDColumn:     actor.APIDColumn,
		APTypeColumn:        apType,
		APIDColumn:          apID,
		APPublishedAtColumn: actor.CreatedAt,
		ObjectData:          object,
		VisibilityColumn:    app.VisibilityPublic,
	}
	if objectID, ok := object["object"].(string); ok {
		row.ActivityObjectAPIDColumn = &objectID
	}
	return row
}

// aliceNote returns a new inbox row of the note testDomainNoteID of actor.
func aliceNote(actor *app.Actor) *app.InboxObject {
	return sentInboxObject(actor, "Note", testDomainNoteID, app.ObjectData{
		"attributedTo": actor.APIDColumn, "to": []any{app.ASPublic},
	})
}

// localActivity returns a new outbox row of an activity of the local actor about
// objectID.
func localActivity(apType, objectID string) *app.OutboxObject {
	const publicID = "fedcba9876543210fedcba9876543210"
	apID := baseURL + "/o/" + publicID
	return &app.OutboxObject{
		PublicID:     publicID,
		APTypeColumn: apType,
		APIDColumn:   apID,
		ObjectData: app.ObjectData{
			"id": apID, "type": apType, "actor": baseURL, "object": objectID,
		},
		ActivityObjectAPIDColumn: &objectID,
		VisibilityColumn:         app.VisibilityPublic,
	}
}

func TestAdminActionsRefuseABadForm(t *testing.T) {
	tests := []struct {
		name   string
		action routeFunc
		// field is the field of the action that comes before redirect_url.
		field   string
		integer bool
	}{
		{"force_delete", (*web.Server).AdminActionsForceDelete, "ap_object_id", false},
		{"force_delete_webmention", (*web.Server).AdminActionsForceDeleteWebmention,
			"webmention_id", true},
		{"follow", (*web.Server).AdminActionsFollow, "ap_actor_id", false},
		{"block", (*web.Server).AdminActionsBlock, "ap_actor_id", false},
		{"unblock", (*web.Server).AdminActionsUnblock, "ap_actor_id", false},
		{"hide_announces", (*web.Server).AdminActionsHideAnnounces, "ap_actor_id", false},
		{"show_announces", (*web.Server).AdminActionsShowAnnounces, "ap_actor_id", false},
		{"delete", (*web.Server).AdminActionsDelete, "ap_object_id", false},
		{"accept_incoming_follow", (*web.Server).AdminActionsAcceptIncomingFollow,
			"notification_id", true},
		{"reject_incoming_follow", (*web.Server).AdminActionsRejectIncomingFollow,
			"notification_id", true},
		{"like", (*web.Server).AdminActionsLike, "ap_object_id", false},
		{"undo", (*web.Server).AdminActionsUndo, "ap_object_id", false},
		{"announce", (*web.Server).AdminActionsAnnounce, "ap_object_id", false},
		{"bookmark", (*web.Server).AdminActionsBookmark, "ap_object_id", false},
		{"unbookmark", (*web.Server).AdminActionsUnbookmark, "ap_object_id", false},
		{"pin", (*web.Server).AdminActionsPin, "ap_object_id", false},
		{"unpin", (*web.Server).AdminActionsUnpin, "ap_object_id", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			openInstance(t, nil)

			_, err := postAction(tt.action, "multipart/form-data; boundary=x", "not a part")

			serverErr, ok := errors.AsType[*httperror.ServerError](err)
			if !ok {
				t.Fatalf("want: %s of a bad body returns a *httperror.ServerError; got: %v",
					tt.name, err)
			}
			wantServerErr := &httperror.ServerError{
				Status: http.StatusBadRequest, Detail: "There was an error parsing the body",
			}
			if diff := cmp.Diff(wantServerErr, serverErr); diff != "" {
				t.Errorf("%s of a bad body returned diff (-want,+got):\n%s", tt.name, diff)
			}

			_, err = postAction(tt.action, urlEncodedCT, "")

			validationErr, ok := errors.AsType[*form.ValidationError](err)
			if !ok {
				t.Fatalf("want: %s of an empty form returns a *form.ValidationError; got: %v",
					tt.name, err)
			}
			want := []form.FieldError{
				{Loc: []any{"body", tt.field}, Msg: "field required", Type: "value_error.missing"},
				{
					Loc: []any{"body", "redirect_url"}, Msg: "field required",
					Type: "value_error.missing",
				},
			}
			if diff := cmp.Diff(want, validationErr.Errors); diff != "" {
				t.Errorf("%s of an empty form returned diff (-want,+got):\n%s", tt.name, diff)
			}

			if !tt.integer {
				return
			}
			fields := url.Values{tt.field: {"one"}, "redirect_url": {actionRedirectURL}}
			_, err = postAction(tt.action, urlEncodedCT, fields.Encode())

			if validationErr, ok = errors.AsType[*form.ValidationError](err); !ok {
				t.Fatalf("want: %s of a text ID returns a *form.ValidationError; got: %v",
					tt.name, err)
			}
			want = []form.FieldError{{
				Loc: []any{"body", tt.field}, Msg: "value is not a valid integer",
				Type: "type_error.integer",
			}}
			if diff := cmp.Diff(want, validationErr.Errors); diff != "" {
				t.Errorf("%s of a text ID returned diff (-want,+got):\n%s", tt.name, diff)
			}
		})
	}
}

// The original raises an exception for these requests, which gives a 500. So the error is
// not one that the handler wrapper answers.
func TestAdminActionsFailOnAMissingRow(t *testing.T) {
	tests := []struct {
		name   string
		action routeFunc
		field  string
		value  string
		want   string
	}{
		{"force_delete", (*web.Server).AdminActionsForceDelete, "ap_object_id", testDomainNoteID,
			"Cannot find " + testDomainNoteID},
		{"force_delete_webmention", (*web.Server).AdminActionsForceDeleteWebmention,
			"webmention_id", "7", "Cannot find 7"},
		{"Webmention without its object", (*web.Server).AdminActionsForceDeleteWebmention,
			"webmention_id", "1", "Missing related outbox object for 1"},
		{"unbookmark", (*web.Server).AdminActionsUnbookmark, "ap_object_id", testDomainNoteID,
			"Should never happen: unbookmark " + testDomainNoteID},
		{"pin", (*web.Server).AdminActionsPin, "ap_object_id", noteURL,
			"Should never happen: pin " + noteURL},
		{"unpin", (*web.Server).AdminActionsUnpin, "ap_object_id", noteURL,
			"Should never happen: unpin " + noteURL},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, s := openInstance(t, nil)
			// The object with the ID 99 does not exist.
			insertAndCommit(t, s, storedMention("https://other.example/post", noteURL, 99))

			fields := url.Values{tt.field: {tt.value}, "redirect_url": {actionRedirectURL}}
			_, err := postAction(tt.action, urlEncodedCT, fields.Encode())

			if err == nil || err.Error() != tt.want {
				t.Errorf("want: %s of %s returns the error %q; got: %v",
					tt.name, tt.value, tt.want, err)
			}
			checkCommitted(t, `SELECT is_deleted FROM webmention`, "0")
		})
	}
}

func TestAdminActionsForceDelete(t *testing.T) {
	s, alice := openWithAlice(t)
	note := localNote()
	note.LikesCount = 1
	insertAndCommit(t, s, note)
	like := sentInboxObject(alice, "Like", likeActivityID, app.ObjectData{"object": noteURL})
	like.RelatesToOutboxObjectID = &note.ID
	insertAndCommit(t, s, like)
	likeType := app.NotificationTypeLike
	insertAndCommit(t, s, &app.Notification{NotificationType: &likeType, InboxObjectID: &like.ID})

	checkActionRedirect(t, (*web.Server).AdminActionsForceDelete, "ap_object_id", likeActivityID)

	checkCommitted(t, inboxStateQuery,
		likeActivityID+" deleted=1 bookmarked=0 liked=NULL announced=NULL")
	checkCommitted(t, likesCountQuery, "likes=0")
	checkCommitted(t, notificationStateQuery)
}

func TestAdminActionsForceDeleteWebmention(t *testing.T) {
	s, _ := openWithAlice(t)
	note := localNote()
	note.LikesCount = 1
	insertAndCommit(t, s, note)
	mention := storedMention("https://other.example/post", noteURL, note.ID)
	likeType := app.WebmentionTypeLike
	mention.WebmentionType = &likeType
	insertAndCommit(t, s, mention)
	newType := app.NotificationTypeNewWebmention
	insertAndCommit(t, s, &app.Notification{NotificationType: &newType, WebmentionID: &mention.ID})
	// The notification of another subject stays.
	followType := app.NotificationTypeNewFollower
	insertAndCommit(t, s, &app.Notification{NotificationType: &followType})

	checkActionRedirect(t, (*web.Server).AdminActionsForceDeleteWebmention, "webmention_id", "1")

	checkCommitted(t, `SELECT is_deleted FROM webmention`, "1")
	checkCommitted(t, likesCountQuery, "likes=0")
	checkCommitted(t, notificationStateQuery, "NEW_FOLLOWER accepted=NULL rejected=NULL")
}

func TestAdminActionsFollow(t *testing.T) {
	openWithAlice(t)

	checkActionRedirect(t, (*web.Server).AdminActionsFollow, "ap_actor_id", testDomainAliceID)

	checkCommitted(t, actionOutboxQuery, "Follow deleted=0 pinned=0 object="+testDomainAliceID)
	checkCommitted(t, deliveriesQuery, "Follow -> "+testDomainAliceInbox)
}

func TestAdminActionsBlock(t *testing.T) {
	openWithAlice(t)

	checkActionRedirect(t, (*web.Server).AdminActionsBlock, "ap_actor_id", testDomainAliceID)

	checkCommitted(t, actorFlagsQuery, "blocked=1 hidden=0")
	checkCommitted(t, actionOutboxQuery, "Block deleted=0 pinned=0 object="+testDomainAliceID)
	checkCommitted(t, deliveriesQuery, "Block -> "+testDomainAliceInbox)
	checkCommitted(t, notificationStateQuery, "BLOCK accepted=NULL rejected=NULL")
}

func TestAdminActionsUnblock(t *testing.T) {
	s, alice := openWithAlice(t)
	alice.IsBlocked = true
	if err := s.Update(context.Background(), alice, "is_blocked"); err != nil {
		t.Fatalf("want: Session.Update() of the blocked actor returns no error; got: %v", err)
	}
	insertAndCommit(t, s, localActivity("Block", testDomainAliceID))

	checkActionRedirect(t, (*web.Server).AdminActionsUnblock, "ap_actor_id", testDomainAliceID)

	checkCommitted(t, actorFlagsQuery, "blocked=0 hidden=0")
	checkCommitted(t, `SELECT ap_type || ' deleted=' || is_deleted FROM outbox ORDER BY id`,
		"Block deleted=1", "Undo deleted=0")
	checkCommitted(t, deliveriesQuery, "Undo -> "+testDomainAliceInbox)
	checkCommitted(t, notificationStateQuery, "UNBLOCK accepted=NULL rejected=NULL")
}

func TestAdminActionsHideAndShowAnnounces(t *testing.T) {
	tests := []struct {
		name   string
		action routeFunc
		hidden bool
		want   string
	}{
		{"hide", (*web.Server).AdminActionsHideAnnounces, false, "blocked=0 hidden=1"},
		{"show", (*web.Server).AdminActionsShowAnnounces, true, "blocked=0 hidden=0"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, alice := openWithAlice(t)
			alice.AreAnnouncesHiddenFromStream = tt.hidden
			err := s.Update(context.Background(), alice, "are_announces_hidden_from_stream")
			if err != nil {
				t.Fatalf("want: Session.Update() of the actor returns no error; got: %v", err)
			}
			if err := s.Commit(context.Background()); err != nil {
				t.Fatalf("want: Session.Commit() of the actor returns no error; got: %v", err)
			}

			checkActionRedirect(t, tt.action, "ap_actor_id", testDomainAliceID)

			checkCommitted(t, actorFlagsQuery, tt.want)
		})
	}
}

func TestAdminActionsDelete(t *testing.T) {
	s, _ := openWithAlice(t)
	note := localNote()
	note.ObjectData["to"] = []any{testDomainAliceID}
	insertAndCommit(t, s, note)

	checkActionRedirect(t, (*web.Server).AdminActionsDelete, "ap_object_id", noteURL)

	checkCommitted(t, `SELECT ap_type || ' deleted=' || is_deleted FROM outbox ORDER BY id`,
		"Note deleted=1", "Delete deleted=0")
	checkCommitted(t, deliveriesQuery, "Delete -> "+testDomainAliceInbox)
}

func TestAdminActionsAnswerIncomingFollow(t *testing.T) {
	tests := []struct {
		name          string
		action        routeFunc
		reply         string
		followers     []string
		notifications []string
	}{
		{
			"accept", (*web.Server).AdminActionsAcceptIncomingFollow, "Accept",
			[]string{testDomainAliceID},
			[]string{
				"PENDING_INCOMING_FOLLOWER accepted=1 rejected=NULL",
				"NEW_FOLLOWER accepted=NULL rejected=NULL",
			},
		},
		{
			"reject", (*web.Server).AdminActionsRejectIncomingFollow, "Reject",
			nil,
			[]string{
				"PENDING_INCOMING_FOLLOWER accepted=NULL rejected=1",
				"REJECTED_FOLLOWER accepted=NULL rejected=NULL",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, alice := openWithAlice(t)
			follow := sentInboxObject(alice, "Follow", followActivityID, app.ObjectData{"object": baseURL})
			insertAndCommit(t, s, follow)
			pendingType := app.NotificationTypePendingIncomingFollower
			insertAndCommit(t, s, &app.Notification{
				NotificationType: &pendingType, ActorID: &alice.ID, InboxObjectID: &follow.ID,
			})

			checkActionRedirect(t, tt.action, "notification_id", "1")

			checkCommitted(t, actionOutboxQuery, tt.reply+" deleted=0 pinned=0 object="+followActivityID)
			checkCommitted(t, deliveriesQuery, tt.reply+" -> "+testDomainAliceInbox)
			checkCommitted(t, followerQuery, tt.followers...)
			checkCommitted(t, notificationStateQuery, tt.notifications...)
		})
	}
}

func TestAdminActionsLikeAndAnnounce(t *testing.T) {
	tests := []struct {
		name      string
		action    routeFunc
		apType    string
		wantInbox string
	}{
		{
			"like", (*web.Server).AdminActionsLike, "Like",
			testDomainNoteID + " deleted=0 bookmarked=0 liked=Like announced=NULL",
		},
		{
			"announce", (*web.Server).AdminActionsAnnounce, "Announce",
			testDomainNoteID + " deleted=0 bookmarked=0 liked=NULL announced=Announce",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, alice := openWithAlice(t)
			insertAndCommit(t, s, aliceNote(alice))

			checkActionRedirect(t, tt.action, "ap_object_id", testDomainNoteID)

			checkCommitted(t, inboxStateQuery, tt.wantInbox)
			checkCommitted(t, actionOutboxQuery, tt.apType+" deleted=0 pinned=0 object="+testDomainNoteID)
			checkCommitted(t, deliveriesQuery, tt.apType+" -> "+testDomainAliceInbox)
		})
	}
}

func TestAdminActionsUndo(t *testing.T) {
	s, alice := openWithAlice(t)
	like := localActivity("Like", testDomainNoteID)
	insertAndCommit(t, s, like)
	note := aliceNote(alice)
	note.LikedViaOutboxObjectAPID = &like.APIDColumn
	insertAndCommit(t, s, note)

	checkActionRedirect(t, (*web.Server).AdminActionsUndo, "ap_object_id", like.APIDColumn)

	checkCommitted(t, inboxStateQuery,
		testDomainNoteID+" deleted=0 bookmarked=0 liked=NULL announced=NULL")
	checkCommitted(t, `SELECT ap_type || ' deleted=' || is_deleted FROM outbox ORDER BY id`,
		"Like deleted=1", "Undo deleted=0")
	checkCommitted(t, deliveriesQuery, "Undo -> "+testDomainAliceInbox)
}

func TestAdminActionsBookmarkAndUnbookmark(t *testing.T) {
	tests := []struct {
		name       string
		action     routeFunc
		bookmarked bool
		want       string
	}{
		{
			"bookmark", (*web.Server).AdminActionsBookmark, false,
			testDomainNoteID + " deleted=0 bookmarked=1 liked=NULL announced=NULL",
		},
		{
			"unbookmark", (*web.Server).AdminActionsUnbookmark, true,
			testDomainNoteID + " deleted=0 bookmarked=0 liked=NULL announced=NULL",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, alice := openWithAlice(t)
			note := aliceNote(alice)
			note.IsBookmarked = tt.bookmarked
			insertAndCommit(t, s, note)

			checkActionRedirect(t, tt.action, "ap_object_id", testDomainNoteID)

			checkCommitted(t, inboxStateQuery, tt.want)
		})
	}
}

func TestAdminActionsBookmarkFetchesAnUnknownObject(t *testing.T) {
	const notePath = "/notes/2"
	noteBody, err := json.Marshal(map[string]any{
		"id":           "http://" + testserver.Placeholder + notePath,
		"type":         "Note",
		"attributedTo": testDomainAliceID,
		"context":      "https://remote.test/contexts/2",
		"content":      "<p>Hello</p>",
		"published":    "2024-06-01T12:00:00Z",
		"to":           []any{app.ASPublic},
	})
	if err != nil {
		t.Fatalf("want: json.Marshal() of the note returns no error; got: %v", err)
	}
	openWithAlice(t)
	server := testserver.New(t, map[string]testserver.Response{notePath: {Body: string(noteBody)}})

	checkActionRedirect(t, (*web.Server).AdminActionsBookmark, "ap_object_id", server.URL(notePath))

	if diff := cmp.Diff([]string{notePath}, server.Requests()); diff != "" {
		t.Errorf("AdminActionsBookmark() sent requests with diff (-want,+got):\n%s", diff)
	}
	checkCommitted(t, inboxStateQuery,
		server.URL(notePath)+" deleted=0 bookmarked=1 liked=NULL announced=NULL")
}

func TestAdminActionsPinAndUnpin(t *testing.T) {
	tests := []struct {
		name   string
		action routeFunc
		pinned bool
		want   string
	}{
		{"pin", (*web.Server).AdminActionsPin, false, "1"},
		{"unpin", (*web.Server).AdminActionsUnpin, true, "0"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, s := openInstance(t, nil)
			note := localNote()
			note.IsPinned = tt.pinned
			insertAndCommit(t, s, note)

			checkActionRedirect(t, tt.action, "ap_object_id", noteURL)

			checkCommitted(t, `SELECT is_pinned FROM outbox`, tt.want)
		})
	}
}

// Tests of admin_actions_new, admin_actions_vote, login, login_validation and logout.

const (
	testPassword = "correct horse"
	// testPasswordHash is bcrypt.hashpw(b"correct horse", bcrypt.gensalt(4)) of Python.
	testPasswordHash = "$2b$04$yxL13zc9FkHddNdxD/Wpiemps29tlm/mBdti1V2A0X6atmo9eJldq"
	pollID           = "https://remote.example/polls/1"

	newObjectPath = "/admin/actions/new"
	votePath      = "/admin/actions/vote"
	loginPath     = "/admin/login"

	newObjectsQuery = `SELECT ap_type || ' visibility=' || visibility || ' source=' || source ||
		' summary=' || ifnull(json_extract(ap_object, '$.summary'), 'NULL') ||
		' sensitive=' || json_extract(ap_object, '$.sensitive') ||
		' name=' || ifnull(json_extract(ap_object, '$.name'), 'NULL') ||
		' inReplyTo=' || ifnull(json_extract(ap_object, '$.inReplyTo'), 'NULL')
		FROM outbox ORDER BY id`
	attachmentsQuery = `SELECT filename || ' alt=' || ifnull(alt, 'NULL')
		FROM outbox_object_attachment ORDER BY id`
)

// openWithPassword sets up an instance as adminInstance does, with the password testPassword and an
// empty directory of uploads.
func openWithPassword(t testing.TB) *database.Session {
	t.Helper()
	_, s := adminInstance(t, nil)
	oldUploadDir := app.UploadDir
	t.Cleanup(func() { app.UploadDir = oldUploadDir })
	config.Cfg.AdminPassword = testPasswordHash
	app.UploadDir = t.TempDir()
	return s
}

// serveRoute calls the route with r as adminGet does: with the embedded templates and inside
// the session middleware.
func serveRoute(
	t testing.TB, route func(*web.Server, http.ResponseWriter, *http.Request) error,
	r *http.Request,
) (*httptest.ResponseRecorder, error) {
	t.Helper()
	tmpl, err := templates.Load(templates.Embedded(), templates.Funcs())
	if err != nil {
		t.Fatalf("want: templates.Load() loads the embedded templates; got: %v", err)
	}
	s := &web.Server{Templates: tmpl}
	var routeErr error
	handler := database.SessionMiddleware(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			routeErr = route(s, w, r)
		}))
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	return w, routeErr
}

// postRequest returns a POST of body to path.
func postRequest(path, contentType string, body io.Reader) *http.Request {
	r := httptest.NewRequest(http.MethodPost, baseURL+path, body)
	r.Header.Set("Content-Type", contentType)
	return r
}

// formPost returns a POST of the URL-encoded fields to path.
func formPost(path string, fields url.Values) *http.Request {
	return postRequest(path, urlEncodedCT, strings.NewReader(fields.Encode()))
}

// uploadPost returns a multipart POST of the fields to /admin/actions/new, with one part of
// "files" for each file name. The name "" gives an empty upload.
func uploadPost(t testing.TB, fields url.Values, filenames ...string) *http.Request {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for name, values := range fields {
		for _, value := range values {
			if err := writer.WriteField(name, value); err != nil {
				t.Fatalf("want: Writer.WriteField(%q) returns no error; got: %v", name, err)
			}
		}
	}
	for _, filename := range filenames {
		file, err := writer.CreateFormFile("files", filename)
		if err != nil {
			t.Fatalf("want: Writer.CreateFormFile(%q) returns no error; got: %v", filename, err)
		}
		if filename == "" {
			continue
		}
		if _, err := file.Write([]byte("content of " + filename)); err != nil {
			t.Fatalf("want: Write() of the part %q returns no error; got: %v", filename, err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("want: Writer.Close() of the form returns no error; got: %v", err)
	}
	return postRequest(newObjectPath, writer.FormDataContentType(), &body)
}

// newNoteFields returns the fields of a valid public Note, with the changes.
func newNoteFields(changes map[string]string) url.Values {
	fields := url.Values{
		"redirect_url": {"/admin/stream"}, "visibility": {"PUBLIC"}, "content": {"Hello"},
	}
	for name, value := range changes {
		fields.Set(name, value)
	}
	return fields
}

// checkNewObject checks that AdminActionsNew redirected to the page of the one object
// of the outbox.
func checkNewObject(t testing.TB, w *httptest.ResponseRecorder, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("want: AdminActionsNew() returns no error; got: %v", err)
	}
	var publicID string
	// A test of a reply also has the replied object localNote.
	row := database.DB.QueryRowContext(context.Background(),
		"SELECT public_id FROM outbox WHERE public_id != ?", notePublicID)
	if err := row.Scan(&publicID); err != nil {
		t.Fatalf("want: Row.Scan() of the new object returns no error; got: %v", err)
	}
	checkRedirect(t, newObjectPath, w, err, baseURL+"/o/"+publicID)
}

// checkFieldErrors checks that the route returned a *form.ValidationError with a
// missing field or an invalid field for each entry of want.
func checkFieldErrors(t testing.TB, route string, err error, want []form.FieldError) {
	t.Helper()
	validationErr, ok := errors.AsType[*form.ValidationError](err)
	if !ok {
		t.Fatalf("want: %s() returns a *form.ValidationError; got: %v", route, err)
	}
	if diff := cmp.Diff(want, validationErr.Errors); diff != "" {
		t.Errorf("%s() field errors returned diff (-want,+got):\n%s", route, diff)
	}
}

// missingField returns the error of a required field that is missing.
func missingField(name string) form.FieldError {
	return form.FieldError{
		Loc: []any{"body", name}, Msg: "field required", Type: "value_error.missing",
	}
}

// checkRouteServerError checks that the route returned an *httperror.ServerError with the
// status and the detail.
func checkRouteServerError(t testing.TB, route string, err error, status int, detail string) {
	t.Helper()
	serverErr, ok := errors.AsType[*httperror.ServerError](err)
	if !ok {
		t.Fatalf("want: %s() returns a *httperror.ServerError; got: %v", route, err)
	}
	want := &httperror.ServerError{Status: status, Detail: detail}
	if diff := cmp.Diff(want, serverErr); diff != "" {
		t.Errorf("%s() error returned diff (-want,+got):\n%s", route, diff)
	}
}

// checkInternalErrorText checks that the route returned an error with the text part, which gives a
// 500: it is not an HTTP error and not a form error.
func checkInternalErrorText(t testing.TB, route string, err error, part string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), part) {
		t.Fatalf("want: %s() returns an error with %q; got: %v", route, part, err)
	}
	if errors.As(err, new(*httperror.ServerError)) || errors.As(err, new(*form.ValidationError)) {
		t.Errorf("want: %s() returns an error that gives a 500; got: %#v", route, err)
	}
}

// checkSessionCookie checks that w sets one cookie, a signed session with loggedIn.
func checkSessionCookie(t testing.TB, route string, w *httptest.ResponseRecorder, loggedIn bool) {
	t.Helper()
	cookies := w.Header().Values("Set-Cookie")
	if len(cookies) != 1 {
		t.Fatalf("want: %s() sets one cookie; got: %q", route, cookies)
	}
	value, hasName := strings.CutPrefix(cookies[0], "session=")
	value, hasAttributes := strings.CutSuffix(value, "; Path=/; SameSite=lax")
	if !hasName || !hasAttributes {
		t.Fatalf("want: %s() sets \"session=<token>; Path=/; SameSite=lax\"; got: %q",
			route, cookies[0])
	}
	got, err := config.SessionSerializer.Loads(value, time.Hour)
	if err != nil {
		t.Fatalf("want: the cookie of %s() loads with no error; got: %v", route, err)
	}
	if diff := cmp.Diff(map[string]any{"is_logged_in": loggedIn}, got); diff != "" {
		t.Errorf("%s() session returned diff (-want,+got):\n%s", route, diff)
	}
}

func TestAdminActionsRefuseABodyThatDoesNotParse(t *testing.T) {
	tests := []struct {
		name  string
		route func(*web.Server, http.ResponseWriter, *http.Request) error
	}{
		{"AdminActionsNew", (*web.Server).AdminActionsNew},
		{"AdminActionsVote", (*web.Server).AdminActionsVote},
		{"LoginValidation", (*web.Server).LoginValidation},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			openWithPassword(t)
			r := postRequest(newObjectPath, "multipart/form-data; boundary=b", strings.NewReader("x"))

			_, err := serveRoute(t, tt.route, r)

			checkRouteServerError(t, tt.name, err, http.StatusBadRequest,
				"There was an error parsing the body")
		})
	}
}

// The errors and their order are those of FastAPI 0.78.0.
func TestAdminActionsNewFormErrors(t *testing.T) {
	openWithPassword(t)
	fields := url.Values{"files": {"abc"}, "is_sensitive": {"maybe"}, "content": {"Hello"}}

	_, err := serveRoute(t, (*web.Server).AdminActionsNew, formPost(newObjectPath, fields))

	checkFieldErrors(t, "AdminActionsNew", err, []form.FieldError{
		{
			Loc:  []any{"body", "files", 0},
			Msg:  "Expected UploadFile, received: <class 'str'>",
			Type: "value_error",
		},
		missingField("redirect_url"),
		{
			Loc:  []any{"body", "is_sensitive"},
			Msg:  "value could not be parsed to a boolean",
			Type: "type_error.bool",
		},
		missingField("visibility"),
	})
	checkCommitted(t, newObjectsQuery)
}

func TestAdminActionsNewWithoutContent(t *testing.T) {
	tests := []struct {
		name           string
		contentWarning string
		wantDetail     string
	}{
		{"no content and no warning", "", "Error: object must have a content"},
		{"a warning and no file", "spoiler", "Error: objec must have a content"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			openWithPassword(t)
			fields := newNoteFields(map[string]string{
				"content": "", "content_warning": tt.contentWarning,
			})

			_, err := serveRoute(t, (*web.Server).AdminActionsNew, formPost(newObjectPath, fields))

			checkRouteServerError(t, "AdminActionsNew", err, http.StatusUnprocessableEntity,
				tt.wantDetail)
			checkCommitted(t, newObjectsQuery)
		})
	}
}

// With no content and with a file, the content warning becomes the content, and the
// object is sensitive. An empty upload counts as a file, and it is not saved.
func TestAdminActionsNewContentWarningBecomesContent(t *testing.T) {
	tests := []struct {
		name            string
		filename        string
		wantAttachments []string
	}{
		{"file", "notes.txt", []string{"notes.txt alt=A note"}},
		{"empty upload", "", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			openWithPassword(t)
			fields := newNoteFields(map[string]string{
				"content": "", "content_warning": "spoiler", "alt_notes.txt": "A note",
			})

			w, err := serveRoute(t, (*web.Server).AdminActionsNew, uploadPost(t, fields, tt.filename))

			checkNewObject(t, w, err)
			checkCommitted(t, newObjectsQuery,
				"Note visibility=PUBLIC source=spoiler summary=NULL sensitive=1 name=NULL inReplyTo=NULL")
			checkCommitted(t, attachmentsQuery, tt.wantAttachments...)
		})
	}
}

// A file without a field "alt_<file name>" has no alternative text.
func TestAdminActionsNewAttachments(t *testing.T) {
	openWithPassword(t)
	fields := newNoteFields(map[string]string{"alt_b.txt": "Second"})

	w, err := serveRoute(t, (*web.Server).AdminActionsNew, uploadPost(t, fields, "a.txt", "b.txt"))

	checkNewObject(t, w, err)
	checkCommitted(t, attachmentsQuery, "a.txt alt=NULL", "b.txt alt=Second")
}

func TestAdminActionsNewObject(t *testing.T) {
	tests := []struct {
		name    string
		changes map[string]string
		want    string
	}{
		{
			name: "note",
			want: "Note visibility=PUBLIC source=Hello summary=NULL sensitive=0 name=NULL inReplyTo=NULL",
		},
		{
			name:    "sensitive unlisted note",
			changes: map[string]string{"is_sensitive": "on", "visibility": "UNLISTED"},
			want:    "Note visibility=UNLISTED source=Hello summary=NULL sensitive=1 name=NULL inReplyTo=NULL",
		},
		{
			name:    "a content warning makes the note sensitive",
			changes: map[string]string{"content_warning": "spoiler", "is_sensitive": "false"},
			want:    "Note visibility=PUBLIC source=Hello summary=spoiler sensitive=1 name=NULL inReplyTo=NULL",
		},
		{
			name:    "reply",
			changes: map[string]string{"in_reply_to": noteURL},
			want: "Note visibility=PUBLIC source=Hello summary=NULL sensitive=0 name=NULL inReplyTo=" +
				noteURL,
		},
		{
			name:    "a name makes an article",
			changes: map[string]string{"name": "Title"},
			want:    "Article visibility=PUBLIC source=Hello summary=NULL sensitive=0 name=Title inReplyTo=NULL",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := openWithPassword(t)
			fields := newNoteFields(tt.changes)
			// The reply needs the object that it replies to.
			if fields.Has("in_reply_to") {
				replied := localNote()
				replied.APContextColumn = new(baseURL + "/contexts/1")
				replied.ObjectData["context"] = baseURL + "/contexts/1"
				insertAndCommit(t, s, replied)
			}

			w, err := serveRoute(t, (*web.Server).AdminActionsNew, formPost(newObjectPath, fields))

			checkNewObject(t, w, err)
			checkCommitted(t,
				strings.Replace(newObjectsQuery, "ORDER BY id",
					"WHERE public_id != '"+notePublicID+"'", 1),
				tt.want)
		})
	}
}

// A poll type makes a Question, also with a name. The empty answers and a fifth answer
// are not used. The duration is in minutes.
func TestAdminActionsNewQuestion(t *testing.T) {
	openWithPassword(t)
	fields := newNoteFields(map[string]string{
		"poll_type": "oneOf", "name": "Title", "poll_duration": "5",
		"poll_answer_1": "A", "poll_answer_2": "", "poll_answer_3": "C", "poll_answer_5": "E",
	})

	before := time.Now().Truncate(time.Microsecond)
	w, err := serveRoute(t, (*web.Server).AdminActionsNew, formPost(newObjectPath, fields))
	after := time.Now()

	checkNewObject(t, w, err)
	checkCommitted(t, newObjectsQuery,
		"Question visibility=PUBLIC source=Hello summary=NULL sensitive=0 name=NULL inReplyTo=NULL")
	checkCommitted(t,
		`SELECT json_extract(answer.value, '$.name')
			FROM outbox, json_each(outbox.ap_object, '$.oneOf') AS answer ORDER BY answer.key`,
		"A", "C")
	var endTime string
	row := database.DB.QueryRowContext(context.Background(),
		"SELECT json_extract(ap_object, '$.endTime') FROM outbox")
	if err := row.Scan(&endTime); err != nil {
		t.Fatalf("want: Row.Scan() of the endTime returns no error; got: %v", err)
	}
	got, err := time.Parse(time.RFC3339Nano, endTime)
	if err != nil {
		t.Fatalf("want: time.Parse(%q) returns no error; got: %v", endTime, err)
	}
	if got.Before(before.Add(5*time.Minute)) || got.After(after.Add(5*time.Minute)) {
		t.Errorf("want: the endTime of AdminActionsNew() is 5 minutes after the request at %v; got: %v",
			before, got)
	}
}

func TestAdminActionsNewDefects(t *testing.T) {
	poll := func(duration string) map[string]string {
		return map[string]string{
			"poll_type": "oneOf", "poll_answer_1": "A", "poll_answer_2": "B",
			"poll_duration": duration,
		}
	}
	tests := []struct {
		name    string
		changes map[string]string
		wantErr string
	}{
		{"one answer", map[string]string{"poll_type": "oneOf", "poll_answer_1": "A"},
			"at least 2 answers"},
		{"no duration", poll(""), "parse the poll_duration"},
		{"duration is not a number", poll("soon"), "parse the poll_duration"},
		// The first number of minutes that a time.Duration cannot hold.
		{"duration too large", poll("153722868"), "too large"},
		{"unknown visibility", map[string]string{"visibility": "public"}, "unknown name"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			openWithPassword(t)

			_, err := serveRoute(t, (*web.Server).AdminActionsNew,
				formPost(newObjectPath, newNoteFields(tt.changes)))

			checkInternalErrorText(t, "AdminActionsNew", err, tt.wantErr)
			checkCommitted(t, newObjectsQuery)
		})
	}
}

// openWithPoll is openWithPassword with a poll of a remote actor in the inbox.
func openWithPoll(t testing.TB) {
	t.Helper()
	s := openWithPassword(t)
	handle := "@alice@remote.example"
	alice := &app.Actor{
		APIDColumn: aliceID,
		ActorObject: app.ActorObject{
			"id": aliceID, "type": "Person", "inbox": aliceID + "/inbox",
		},
		APTypeColumn: "Person",
		HandleColumn: &handle,
	}
	insertAndCommit(t, s, alice)
	insertAndCommit(t, s, &app.InboxObject{
		ActorID:             alice.ID,
		Server:              "remote.example",
		APActorIDColumn:     aliceID,
		APTypeColumn:        "Question",
		APIDColumn:          pollID,
		APContextColumn:     new(pollID + "/context"),
		APPublishedAtColumn: time.Date(2024, time.June, 1, 12, 0, 0, 0, time.UTC),
		ObjectData:          app.ObjectData{"id": pollID, "type": "Question"},
		VisibilityColumn:    app.VisibilityPublic,
	})
}

const (
	voteNamesQuery   = `SELECT json_extract(ap_object, '$.name') FROM outbox ORDER BY id`
	votedColumnQuery = `SELECT voted_for_answers FROM inbox`
	// votedAnswersQuery gives one row for each stored answer.
	votedAnswersQuery = `SELECT answer.value
		FROM inbox, json_each(inbox.voted_for_answers) AS answer ORDER BY answer.key`
)

func TestAdminActionsVote(t *testing.T) {
	openWithPoll(t)
	fields := url.Values{
		"redirect_url": {"/admin/stream"}, "in_reply_to": {pollID}, "name": {"A", "B"},
	}

	w, err := serveRoute(t, (*web.Server).AdminActionsVote, formPost(votePath, fields))

	checkRedirect(t, votePath, w, err, "/admin/stream")
	checkCommitted(t, voteNamesQuery, "A", "B")
	checkCommitted(t, votedAnswersQuery, "A", "B")
}

// The route gives an empty list, not nil, so the stored value is "[]" and not NULL.
func TestAdminActionsVoteWithoutAnswers(t *testing.T) {
	openWithPoll(t)
	fields := url.Values{"redirect_url": {"/admin/stream"}, "in_reply_to": {pollID}}

	_, err := serveRoute(t, (*web.Server).AdminActionsVote, formPost(votePath, fields))

	checkInternalErrorText(t, "AdminActionsVote", err, "no vote on "+pollID)
	checkCommitted(t, votedColumnQuery, "[]")
}

func TestAdminActionsVoteFormErrors(t *testing.T) {
	openWithPassword(t)

	_, err := serveRoute(t, (*web.Server).AdminActionsVote,
		formPost(votePath, url.Values{"name": {"A"}}))

	checkFieldErrors(t, "AdminActionsVote", err,
		[]form.FieldError{missingField("redirect_url"), missingField("in_reply_to")})
}

func TestLogin(t *testing.T) {
	t.Run("logged in", func(t *testing.T) {
		openWithPassword(t)
		login := func(s *web.Server, w http.ResponseWriter, r *http.Request) error {
			r.AddCookie(sessionCookie(t, map[string]any{"is_logged_in": true}))
			return s.Login(w, r)
		}

		w, err := adminGet(t, login, loginPath)

		checkRedirect(t, loginPath, w, err, baseURL+"/admin/stream")
	})

	t.Run("logged out", func(t *testing.T) {
		openWithPassword(t)
		path := loginPath + "?redirect=/notes"

		page := adminPage(t, (*web.Server).Login, path)

		checkFragments(t, path, page, []string{`name="redirect" value="/notes"`}, nil)
	})
}

// The refused page takes the redirect from the query and not from the form.
func TestLoginValidationWrongPassword(t *testing.T) {
	openWithPassword(t)
	fields := url.Values{"password": {"wrong"}, "redirect": {"/from-form"}}

	w, err := serveRoute(t, (*web.Server).LoginValidation,
		formPost(loginPath+"?redirect=/from-query", fields))

	if err != nil {
		t.Fatalf("want: LoginValidation() returns no error; got: %v", err)
	}
	if w.Code != http.StatusForbidden {
		t.Errorf("want: LoginValidation() answers the status 403; got: %d", w.Code)
	}
	for _, want := range []string{"Invalid password.", `name="redirect" value="/from-query"`} {
		if !strings.Contains(w.Body.String(), want) {
			t.Errorf("want: LoginValidation() gives a page with %q; got: %s", want, w.Body.String())
		}
	}
	if cookies := w.Header().Values("Set-Cookie"); len(cookies) != 0 {
		t.Errorf("want: LoginValidation() sets no cookie; got: %q", cookies)
	}
}

func TestLoginValidationRightPassword(t *testing.T) {
	tests := []struct {
		name         string
		redirect     string
		wantLocation string
	}{
		{"redirect of the form", "/notes", "/notes"},
		{"default redirect", "", baseURL + "/admin/stream"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			openWithPassword(t)
			fields := url.Values{"password": {testPassword}, "redirect": {tt.redirect}}

			w, err := serveRoute(t, (*web.Server).LoginValidation, formPost(loginPath, fields))

			checkRedirect(t, loginPath, w, err, tt.wantLocation)
			checkSessionCookie(t, "LoginValidation", w, true)
		})
	}
}

func TestLoginValidationRefusals(t *testing.T) {
	t.Run("no password", func(t *testing.T) {
		openWithPassword(t)

		_, err := serveRoute(t, (*web.Server).LoginValidation,
			formPost(loginPath, url.Values{"redirect": {"/notes"}}))

		checkFieldErrors(t, "LoginValidation", err, []form.FieldError{missingField("password")})
	})

	t.Run("invalid password hash", func(t *testing.T) {
		openWithPassword(t)
		config.Cfg.AdminPassword = "not a hash"

		w, err := serveRoute(t, (*web.Server).LoginValidation,
			formPost(loginPath, url.Values{"password": {testPassword}}))

		checkInternalErrorText(t, "LoginValidation", err, "verify the password of the login")
		if cookies := w.Header().Values("Set-Cookie"); len(cookies) != 0 {
			t.Errorf("want: LoginValidation() sets no cookie; got: %q", cookies)
		}
	})
}

func TestLogout(t *testing.T) {
	openWithPassword(t)

	w, err := adminGet(t, (*web.Server).Logout, "/admin/logout")

	checkRedirect(t, "/admin/logout", w, err, baseURL+"/")
	checkSessionCookie(t, "Logout", w, false)
}
