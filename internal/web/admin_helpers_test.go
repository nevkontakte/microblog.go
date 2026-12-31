// Fixtures of the tests of admin.go.

package web_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nevkontakte/microblog.go/internal/app"
	"github.com/nevkontakte/microblog.go/internal/config"
	"github.com/nevkontakte/microblog.go/internal/database"
	"github.com/nevkontakte/microblog.go/internal/emoji"
	"github.com/nevkontakte/microblog.go/internal/key"
	"github.com/nevkontakte/microblog.go/internal/templates"
	"github.com/nevkontakte/microblog.go/internal/testserver"
	"github.com/nevkontakte/microblog.go/internal/web"
)

// myHandle is the handle of the local actor of adminInstance.
const myHandle = "@me@me.example"

// adminInstance sets up an instance as openInstance does, with the settings that the pages
// and the sessions need.
func adminInstance(
	t testing.TB, routes map[string]testserver.Response,
) (*testserver.Server, *database.Session) {
	t.Helper()
	server, s := openInstance(t, routes)
	oldSession, oldCSRF := config.SessionSerializer, config.CSRFSerializer
	oldTimeout, oldEmojis := config.SessionTimeout, config.Emojis
	oldActor, oldCustom := app.LocalActor, emoji.EmojisByName
	oldKeyPath, oldAuth := config.KeyPath, app.Auth
	t.Cleanup(func() {
		config.SessionSerializer, config.CSRFSerializer = oldSession, oldCSRF
		config.SessionTimeout, config.Emojis = oldTimeout, oldEmojis
		app.LocalActor, emoji.EmojisByName = oldActor, oldCustom
		config.KeyPath, app.Auth = oldKeyPath, oldAuth
	})
	config.KeyPath = filepath.Join(t.TempDir(), "key.pem")
	if err := key.GenerateKey(config.KeyPath); err != nil {
		t.Fatalf("want: key.GenerateKey() returns no error; got: %v", err)
	}
	if err := app.InitHTTPSig(); err != nil {
		t.Fatalf("want: app.InitHTTPSig() returns no error; got: %v", err)
	}
	config.SessionSerializer = config.NewURLSafeTimedSerializer("s3cret", baseURL+".session")
	config.CSRFSerializer = config.NewURLSafeTimedSerializer("s3cret", baseURL+".csrf")
	config.SessionTimeout = time.Hour
	config.Emojis = "😺 😸"
	emoji.EmojisByName = map[string]map[string]any{}
	setLocalActor(t, baseURL)
	return server, s
}

// setLocalActor sets the local actor to an actor with the ID id. The caller restores
// app.LocalActor.
func setLocalActor(t testing.TB, id string) {
	t.Helper()
	handle := myHandle
	actor, err := app.NewRemoteActor(context.Background(), app.RawObject{
		"id": id, "type": "Person", "preferredUsername": "me", "name": "Me",
	}, &handle)
	if err != nil {
		t.Fatalf("want: app.NewRemoteActor(%q) returns no error; got: %v", id, err)
	}
	app.LocalActor = actor
}

// adminGet calls the route with a GET of path, inside the session middleware.
func adminGet(
	t testing.TB, route func(*web.Server, http.ResponseWriter, *http.Request) error, path string,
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
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, baseURL+path, nil))
	return w, routeErr
}

// adminPage is adminGet for a request that must give a page. It gives the body with one space
// for each run of white space.
func adminPage(
	t testing.TB, route func(*web.Server, http.ResponseWriter, *http.Request) error, path string,
) string {
	t.Helper()
	w, err := adminGet(t, route, path)
	if err != nil {
		t.Fatalf("want: the route of %s returns no error; got: %v", path, err)
	}
	if w.Code != http.StatusOK {
		t.Fatalf("want: the route of %s answers the status 200; got: %d", path, w.Code)
	}
	return strings.Join(strings.Fields(w.Body.String()), " ")
}

// checkFragments reports each string of want that page does not have, and each string
// of notWant that it has.
func checkFragments(t testing.TB, path, page string, want, notWant []string) {
	t.Helper()
	for _, fragment := range want {
		if !strings.Contains(page, fragment) {
			t.Errorf("want: the page of %s has %q; got: %q", path, fragment, page)
		}
	}
	for _, fragment := range notWant {
		if strings.Contains(page, fragment) {
			t.Errorf("want: the page of %s does not have %q; got: %q", path, fragment, page)
		}
	}
}

// checkRedirect checks that the route answered 302 to location.
func checkRedirect(
	t testing.TB, path string, w *httptest.ResponseRecorder, err error, location string,
) {
	t.Helper()
	if err != nil {
		t.Fatalf("want: the route of %s returns no error; got: %v", path, err)
	}
	if w.Code != http.StatusFound {
		t.Errorf("want: the route of %s answers the status 302; got: %d", path, w.Code)
	}
	if got := w.Header().Get("Location"); got != location {
		t.Errorf("want: the route of %s redirects to %q; got: %q", path, location, got)
	}
}

// sessionCookie returns a cookie "session" with a signed session of payload.
func sessionCookie(t testing.TB, payload map[string]any) *http.Cookie {
	t.Helper()
	value, err := config.SessionSerializer.Dumps(payload)
	if err != nil {
		t.Fatalf("want: SessionSerializer.Dumps(%v) returns no error; got: %v", payload, err)
	}
	return &http.Cookie{Name: "session", Value: value}
}
