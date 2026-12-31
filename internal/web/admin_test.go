// Tests of app/admin.py, translated in admin.go.

package web_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/nevkontakte/microblog.go/internal/app"
	"github.com/nevkontakte/microblog.go/internal/config"
	"github.com/nevkontakte/microblog.go/internal/database"
	"github.com/nevkontakte/microblog.go/internal/emoji"
	"github.com/nevkontakte/microblog.go/internal/form"
	"github.com/nevkontakte/microblog.go/internal/httperror"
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
