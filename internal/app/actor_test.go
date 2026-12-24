// Tests of app/actor.py, translated in actor.go. TestFetchActor and
// TestInsertedActorHasItsID are the tests of tests/test_actor.py.

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/nevkontakte/microblog.go/internal/config"
	"github.com/nevkontakte/microblog.go/internal/database"
	"github.com/nevkontakte/microblog.go/internal/key"
	"github.com/nevkontakte/microblog.go/internal/media"
	"github.com/nevkontakte/microblog.go/internal/testserver"
)

// The remote actor of the tests, on a host that only fakeRemote serves.
const (
	totoID       = "https://remote.test/users/toto"
	totoHandle   = "@toto@remote.test"
	totoPath     = "remote.test/users/toto"
	webfingerKey = "remote.test/.well-known/webfinger"
	// totoHTTPID is the ID of the actor in the tests that fetch it: fakeRemote has no TLS.
	totoHTTPID = "http://remote.test/users/toto"
)

// abortStatus is the testserver.Response status with which fakeRemote closes the
// connection without a response.
const abortStatus = -1

// fakeProxy is an HTTP proxy that answers for the remote hosts of the tests. handleOf
// sends its requests to port 80 or 443 of the host of an actor, so a testserver.Server on
// a random port cannot answer them.
type fakeProxy struct {
	mu       sync.Mutex
	routes   map[string]testserver.Response // by host and path
	requests []string
}

var fakeRemote = &fakeProxy{}

// ServeHTTP refuses CONNECT, so that each https request of an unsigned lookup fails, and
// answers the other requests from the routes.
func (p *fakeProxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodConnect {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	p.mu.Lock()
	p.requests = append(p.requests, r.URL.String())
	resp, ok := p.routes[r.URL.Host+r.URL.Path]
	p.mu.Unlock()
	switch {
	case !ok:
		http.NotFound(w, r)
		return
	case resp.Status == abortStatus:
		panic(http.ErrAbortHandler)
	case resp.Status != 0:
		w.WriteHeader(resp.Status)
	}
	// An error here is a client that went away.
	_, _ = w.Write([]byte(resp.Body))
}

// Requests gives the URLs of the requests since the last serveRemote, without CONNECT.
func (p *fakeProxy) Requests() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.requests...)
}

// TestMain makes fakeRemote the proxy of the package. net/http reads the proxy variables
// only once in a process, so this cannot be done in a single test. It never uses a proxy
// for the loopback address, so the tests with a testserver.Server are not affected.
func TestMain(m *testing.M) {
	proxy := httptest.NewServer(fakeRemote)
	defer proxy.Close()
	env := map[string]string{
		"HTTP_PROXY": proxy.URL, "http_proxy": proxy.URL,
		"HTTPS_PROXY": proxy.URL, "https_proxy": proxy.URL,
		"NO_PROXY": "", "no_proxy": "",
	}
	for name, value := range env {
		if err := os.Setenv(name, value); err != nil {
			fmt.Fprintf(os.Stderr, "want: os.Setenv(%q) returns no error; got: %v\n", name, err)
			os.Exit(1)
		}
	}
	m.Run()
}

// serveRemote sets the routes of fakeRemote for the test, and forgets the earlier
// requests. It turns on config.Debug, so that urlcheck.CheckURL does not resolve the fake
// hosts.
func serveRemote(t testing.TB, routes map[string]testserver.Response) {
	t.Helper()
	oldDebug := config.Debug
	config.Debug = true
	set := func(routes map[string]testserver.Response) {
		fakeRemote.mu.Lock()
		defer fakeRemote.mu.Unlock()
		fakeRemote.routes, fakeRemote.requests = routes, nil
	}
	set(routes)
	t.Cleanup(func() {
		set(nil)
		config.Debug = oldDebug
	})
}

// setHTTPSig sets Auth for a test that fetches with a signature, and skips the test
// until then.
//
// TODO(port): delete the Skip in the batch that translates app/httpsig.py. Until then,
// AuthFlow and InitHTTPSig are declarations that panic.
func setHTTPSig(t testing.TB) {
	t.Helper()
	t.Skip("app/httpsig.py is not translated: HTTPXSigAuth.AuthFlow panics")

	oldPath, oldAuth := config.KeyPath, Auth
	t.Cleanup(func() { config.KeyPath, Auth = oldPath, oldAuth })
	config.KeyPath = filepath.Join(t.TempDir(), "key.pem")
	if err := key.GenerateKey(config.KeyPath); err != nil {
		t.Fatalf("want: key.GenerateKey() returns no error; got: %v", err)
	}
	if err := InitHTTPSig(); err != nil {
		t.Fatalf("want: InitHTTPSig() returns no error; got: %v", err)
	}
}

// setLocalActor sets LocalActor to an actor with the ID localActorID for the test.
func setLocalActor(t testing.TB) {
	t.Helper()
	old := LocalActor
	t.Cleanup(func() { LocalActor = old })
	handle := "@me@me.example"
	actor, err := NewRemoteActor(context.Background(),
		RawObject{"id": localActorID, "type": "Person"}, &handle)
	if err != nil {
		t.Fatalf("want: NewRemoteActor() of the local actor returns no error; got: %v", err)
	}
	LocalActor = actor
}

// totoObject returns a new ActivityPub object of the remote actor, with the changes: a
// nil value removes its key.
func totoObject(changes RawObject) RawObject {
	object := RawObject{
		"id":                totoID,
		"type":              "Person",
		"preferredUsername": "toto",
		"name":              "Toto",
		"summary":           "<p>Hello</p>",
		"url":               "https://remote.test/@toto",
		"inbox":             totoID + "/inbox",
		"outbox":            totoID + "/outbox",
		"icon":              map[string]any{"url": "https://remote.test/icon.png"},
		"image":             map[string]any{"url": "https://remote.test/image.png"},
		"attachment": []any{
			map[string]any{"type": "PropertyValue", "name": "Web", "value": "https://toto.test"},
		},
		"publicKey": map[string]any{"id": totoID + "#main-key", "publicKeyPem": "pk"},
	}
	maps.Copy(object, changes)
	maps.DeleteFunc(object, func(_ string, value any) bool { return value == nil })
	return object
}

// jsonBody returns v as the JSON text of a response body.
func jsonBody(t testing.TB, v any) string {
	t.Helper()
	body, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("want: json.Marshal(%v) returns no error; got: %v", v, err)
	}
	return string(body)
}

// totoRoutes are the routes of a server that has the actor object and its WebFinger
// document.
func totoRoutes(t testing.TB, object RawObject) map[string]testserver.Response {
	t.Helper()
	return map[string]testserver.Response{
		totoPath:     {Body: jsonBody(t, object)},
		webfingerKey: {Body: `{"subject": "acct:toto@remote.test"}`},
	}
}

// openActorDB opens a database without rows, with the tables that GetActorsMetadata
// reads.
func openActorDB(t testing.TB) {
	t.Helper()
	openOriginalDB(t)
	const script = `
		DELETE FROM actor;
		DELETE FROM inbox;
		DELETE FROM outbox;
		CREATE TABLE follower (id INTEGER NOT NULL PRIMARY KEY, created_at DATETIME NOT NULL,
			updated_at DATETIME NOT NULL, actor_id INTEGER NOT NULL,
			inbox_object_id INTEGER NOT NULL, ap_actor_id VARCHAR NOT NULL);
		CREATE TABLE following (id INTEGER NOT NULL PRIMARY KEY, created_at DATETIME NOT NULL,
			updated_at DATETIME NOT NULL, actor_id INTEGER NOT NULL,
			outbox_object_id INTEGER NOT NULL, ap_actor_id VARCHAR NOT NULL);`
	if _, err := database.DB.ExecContext(context.Background(), script); err != nil {
		t.Fatalf("want: DB.ExecContext() prepares the tables with no error; got: %v", err)
	}
}

// fetchedToto returns totoObject with the ID that a test can fetch.
func fetchedToto(changes RawObject) RawObject {
	object := totoObject(changes)
	object["id"] = totoHTTPID
	return object
}

// savedToto returns a row of the remote actor, updated age ago.
func savedToto(object RawObject, age time.Duration) *Actor {
	handle := totoHandle
	return &Actor{
		UpdatedAt:    time.Now().UTC().Add(-age).Truncate(time.Microsecond),
		APIDColumn:   totoID,
		ActorObject:  ActorObject(object),
		APTypeColumn: "Person",
		HandleColumn: &handle,
	}
}

// storedActorIDs returns the ap_id of each row of the table actor that s sees.
func storedActorIDs(t testing.TB, s *database.Session) []string {
	t.Helper()
	rows, err := s.Query(context.Background(), "SELECT ap_id FROM actor ORDER BY id")
	if err != nil {
		t.Fatalf("want: Session.Query() of the actors returns no error; got: %v", err)
	}
	defer rows.Close()
	ids := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatalf("want: Rows.Scan() of an actor returns no error; got: %v", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("want: Rows.Err() of the actors returns nil; got: %v", err)
	}
	return ids
}

// test_fetch_actor of the original.
func TestFetchActor(t *testing.T) {
	setHTTPSig(t)
	setLocalActor(t)
	openActorDB(t)
	// Given a remote actor
	serveRemote(t, totoRoutes(t, fetchedToto(nil)))
	s := newTestSession(t)
	ctx := context.Background()
	wantRequests := []string{
		totoHTTPID,
		"http://" + webfingerKey + "?resource=acct%3Atoto%40remote.test",
	}

	// When fetching this actor for the first time
	saved, err := FetchActor(ctx, s, totoHTTPID, true)
	if err != nil {
		t.Fatalf("want: FetchActor(%q) returns no error; got: %v", totoHTTPID, err)
	}

	// Then it has been fetched and saved in DB
	if diff := cmp.Diff(wantRequests, fakeRemote.Requests()); diff != "" {
		t.Errorf("FetchActor(%q) sent requests with diff (-want,+got):\n%s", totoHTTPID, diff)
	}
	if diff := cmp.Diff([]string{saved.APID()}, storedActorIDs(t, s)); diff != "" {
		t.Errorf("FetchActor(%q) saved actors with diff (-want,+got):\n%s", totoHTTPID, diff)
	}

	// When fetching it a second time
	fromDB, err := FetchActor(ctx, s, totoHTTPID, true)
	if err != nil {
		t.Fatalf("want: the second FetchActor(%q) returns no error; got: %v", totoHTTPID, err)
	}

	// Then it's read from the DB
	if fromDB.APID() != totoHTTPID {
		t.Errorf("want: the second FetchActor(%q) returns the ID %q; got: %q",
			totoHTTPID, totoHTTPID, fromDB.APID())
	}
	if diff := cmp.Diff([]string{totoHTTPID}, storedActorIDs(t, s)); diff != "" {
		t.Errorf("the second FetchActor(%q) left actors with diff (-want,+got):\n%s", totoHTTPID, diff)
	}
	if diff := cmp.Diff(wantRequests, fakeRemote.Requests()); diff != "" {
		t.Errorf("the second FetchActor(%q) sent requests with diff (-want,+got):\n%s", totoHTTPID, diff)
	}
}

// test_sqlalchemy_factory of the original.
func TestInsertedActorHasItsID(t *testing.T) {
	openActorDB(t)
	s := newTestSession(t)
	actor := savedToto(totoObject(nil), 0)
	insertAndCommit(t, s, actor)

	var id int64
	err := s.QueryRow(context.Background(), []any{&id}, "SELECT id FROM actor")
	if err != nil {
		t.Fatalf("want: Session.QueryRow() of the actor returns no error; got: %v", err)
	}
	if id != actor.ID {
		t.Errorf("want: Session.Insert(actor) sets the ID %d; got: %d", id, actor.ID)
	}
}

func TestActorObjectStrings(t *testing.T) {
	full := ActorObject(totoObject(RawObject{
		"followers": totoID + "/followers",
		"movedTo":   "https://other.test/users/toto",
	}))
	wrong := ActorObject{
		"id": totoID, "name": 5.0, "summary": []any{"x"}, "url": []any{"x"},
		"followers": map[string]any{}, "movedTo": true, "preferredUsername": "toto",
	}
	falsy := ActorObject{"id": totoID, "name": "", "url": "", "preferredUsername": "toto"}
	tests := []struct {
		name  string
		given string
		got   func() string
		want  string
	}{
		{"Name", "set", full.Name, "Toto"},
		{"Name", "wrong type", wrong.Name, ""},
		{"Summary", "set", full.Summary, "<p>Hello</p>"},
		{"Summary", "wrong type", wrong.Summary, ""},
		{"URL", "set", full.URL, "https://remote.test/@toto"},
		{"URL", "empty", falsy.URL, totoID},
		{"URL", "wrong type", wrong.URL, totoID},
		{"PreferredUsername", "set", full.PreferredUsername, "toto"},
		{"DisplayName", "name", full.DisplayName, "Toto"},
		{"DisplayName", "empty name", falsy.DisplayName, "toto"},
		{"DisplayName", "wrong type name", wrong.DisplayName, "toto"},
		{"InboxURL", "set", full.InboxURL, totoID + "/inbox"},
		{"OutboxURL", "set", full.OutboxURL, totoID + "/outbox"},
		{"PublicKeyAsPEM", "set", full.PublicKeyAsPEM, "pk"},
		{"PublicKeyID", "set", full.PublicKeyID, totoID + "#main-key"},
		{"FollowersCollectionID", "set", full.FollowersCollectionID, totoID + "/followers"},
		{"FollowersCollectionID", "wrong type", wrong.FollowersCollectionID, ""},
		{"MovedTo", "set", full.MovedTo, "https://other.test/users/toto"},
		{"MovedTo", "wrong type", wrong.MovedTo, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name+" "+tt.given, func(t *testing.T) {
			if got := tt.got(); got != tt.want {
				t.Errorf("want: ActorObject.%s() returns %q; got: %q", tt.name, tt.want, got)
			}
		})
	}
}

func TestActorObjectPanics(t *testing.T) {
	tests := []struct {
		name string
		call func()
	}{
		{"URL without url and id", func() { ActorObject{}.URL() }},
		{"URL with a wrong type id", func() { ActorObject{"id": 5.0}.URL() }},
		{"PreferredUsername missing", func() { ActorObject{}.PreferredUsername() }},
		{"DisplayName without names", func() { ActorObject{}.DisplayName() }},
		{"InboxURL missing", func() { ActorObject{}.InboxURL() }},
		{"OutboxURL wrong type", func() { ActorObject{"outbox": 5.0}.OutboxURL() }},
		{"SharedInboxURL endpoints not an object", func() { ActorObject{"endpoints": "x"}.SharedInboxURL() }},
		{"SharedInboxURL without endpoints and inbox", func() { ActorObject{}.SharedInboxURL() }},
		{"PublicKeyAsPEM without a key", func() { ActorObject{}.PublicKeyAsPEM() }},
		{"PublicKeyID wrong type", func() { ActorObject{"publicKey": "x"}.PublicKeyID() }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Errorf("want: ActorObject: %s panics; got: no panic", tt.name)
				}
			}()
			tt.call()
		})
	}
}

func TestActorObjectSharedInboxURL(t *testing.T) {
	const inbox = totoID + "/inbox"
	tests := []struct {
		name      string
		endpoints any
		want      string
	}{
		{"shared inbox", map[string]any{"sharedInbox": "https://remote.test/inbox"}, "https://remote.test/inbox"},
		{"no endpoints", nil, inbox},
		{"empty endpoints", map[string]any{}, inbox},
		{"empty shared inbox", map[string]any{"sharedInbox": ""}, inbox},
		{"shared inbox of a wrong type", map[string]any{"sharedInbox": 5.0}, inbox},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			object := ActorObject(totoObject(RawObject{"endpoints": tt.endpoints}))
			if got := object.SharedInboxURL(); got != tt.want {
				t.Errorf("want: ActorObject.SharedInboxURL() returns %q; got: %q", tt.want, got)
			}
		})
	}
}

func TestActorObjectImages(t *testing.T) {
	setMediaConfig(t)
	const imageURL = "https://remote.test/a.png"
	object := map[string]any{"url": imageURL, "mediaType": "image/png"}
	noPic := mediaBaseURL + "/static/nopic.png"
	tests := []struct {
		name          string
		value         any // of "icon" and "image"
		wantURL       string
		wantMediaType string
		wantErr       bool
	}{
		{"object", object, imageURL, "image/png", false},
		{"missing", nil, "", "", false},
		{"empty string", "", "", "", false},
		{"empty object", map[string]any{}, "", "", false},
		{"wrong type values", map[string]any{"url": 5.0, "mediaType": 5.0}, "", "", false},
		{"not an object", "x", "", "", true},
		{"list", []any{object}, "", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			actor := ActorObject{"icon": tt.value, "image": tt.value}
			wantProxied, wantResized := noPic, noPic
			if tt.wantURL != "" {
				wantProxied = media.ProxiedMediaURL(tt.wantURL)
				wantResized = media.ResizedMediaURL(tt.wantURL, media.SizeIcon)
			}
			if tt.wantErr {
				wantProxied, wantResized = "", ""
			}
			methods := []struct {
				name string
				call func() (string, error)
				want string
			}{
				{"IconURL", actor.IconURL, tt.wantURL},
				{"IconMediaType", actor.IconMediaType, tt.wantMediaType},
				{"ImageURL", actor.ImageURL, tt.wantURL},
				{"ProxiedIconURL", actor.ProxiedIconURL, wantProxied},
				{"ResizedIconURL", actor.ResizedIconURL, wantResized},
			}
			for _, m := range methods {
				got, err := m.call()
				if (err != nil) != tt.wantErr {
					t.Errorf("want: ActorObject(%v).%s() returns an error: %v; got: %v",
						actor, m.name, tt.wantErr, err)
				}
				if got != m.want {
					t.Errorf("want: ActorObject(%v).%s() returns %q; got: %q", actor, m.name, m.want, got)
				}
			}
		})
	}
}

func TestActorObjectLists(t *testing.T) {
	item := map[string]any{"name": "a"}
	tests := []struct {
		name  string
		value any
		want  []RawObject
	}{
		{"missing", nil, nil},
		{"one object", item, []RawObject{item}},
		{"list", []any{item, item}, []RawObject{item, item}},
		{"items that are not objects", []any{"x", item, 5.0}, []RawObject{item}},
		{"empty list", []any{}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			actor := ActorObject{}
			if tt.value != nil {
				actor = ActorObject{"tag": tt.value, "attachment": tt.value}
			}
			if diff := cmp.Diff(tt.want, actor.Tags()); diff != "" {
				t.Errorf("ActorObject(%v).Tags() returned diff (-want,+got):\n%s", actor, diff)
			}
			if diff := cmp.Diff(tt.want, actor.Attachments()); diff != "" {
				t.Errorf("ActorObject(%v).Attachments() returned diff (-want,+got):\n%s", actor, diff)
			}
		})
	}
}

func TestNewRemoteActor(t *testing.T) {
	tests := []struct {
		name    string
		apType  any
		wantErr bool
	}{
		{"Application", "Application", false},
		{"Group", "Group", false},
		{"Organization", "Organization", false},
		{"Person", "Person", false},
		{"Service", "Service", false},
		{"not an actor type", "Note", true},
		{"missing", nil, true},
		{"list", []any{"Person"}, true},
		{"not a string", 5.0, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			serveRemote(t, nil)
			handle := "@given@elsewhere.test"
			object := totoObject(RawObject{"type": tt.apType})

			got, err := NewRemoteActor(context.Background(), object, &handle)

			if (err != nil) != tt.wantErr {
				t.Fatalf("want: NewRemoteActor(%v) returns an error: %v; got: %v", object, tt.wantErr, err)
			}
			if requests := fakeRemote.Requests(); len(requests) != 0 {
				t.Errorf("want: NewRemoteActor() with a handle sends no request; got: %v", requests)
			}
			if tt.wantErr {
				return
			}
			values := []struct {
				method    string
				want, got any
			}{
				{"APActor", object, got.APActor()},
				{"APID", totoID, got.APID()},
				{"APType", tt.apType, got.APType()},
				{"Handle", handle, got.Handle()},
				{"IsFromDB", false, got.IsFromDB()},
				{"Server", "remote.test", got.Server()},
			}
			for _, v := range values {
				if diff := cmp.Diff(v.want, v.got); diff != "" {
					t.Errorf("RemoteActor.%s() returned diff (-want,+got):\n%s", v.method, diff)
				}
			}
		})
	}
}

func TestNewRemoteActorLooksUpTheHandle(t *testing.T) {
	t.Run("with WebFinger", func(t *testing.T) {
		serveRemote(t, map[string]testserver.Response{
			webfingerKey: {Body: `{"subject": "acct:toto@social.test"}`},
		})
		actor, err := NewRemoteActor(context.Background(), totoObject(nil), nil)
		if err != nil {
			t.Fatalf("want: NewRemoteActor() returns no error; got: %v", err)
		}
		if want := "@toto@social.test"; actor.Handle() != want {
			t.Errorf("want: NewRemoteActor().Handle() returns %q; got: %q", want, actor.Handle())
		}
	})
	t.Run("without a usable ID", func(t *testing.T) {
		object := totoObject(RawObject{"id": "urn:toto"})
		if _, err := NewRemoteActor(context.Background(), object, nil); err == nil {
			t.Errorf("want: NewRemoteActor(%v) returns an error; got: nil", object)
		}
	})
}

func TestHandleOf(t *testing.T) {
	subject := testserver.Response{Body: `{"subject": "acct:someone@social.test"}`}
	tests := []struct {
		name      string
		changes   RawObject
		webfinger testserver.Response
		want      string
		wantErr   bool
	}{
		{"subject with acct", nil, subject, "@someone@social.test", false},
		{"no subject", nil, testserver.Response{Body: `{}`}, totoHandle, false},
		{"subject without acct", nil, testserver.Response{Body: `{"subject": "https://remote.test/toto"}`}, totoHandle, false},
		{"subject is not a string", nil, testserver.Response{Body: `{"subject": 5}`}, totoHandle, false},
		{"document is not an object", nil, testserver.Response{Body: `["acct:a@b"]`}, totoHandle, false},
		{"document is not JSON", nil, testserver.Response{Body: `<html>`}, totoHandle, false},
		{"not found", nil, testserver.Response{Status: http.StatusNotFound}, totoHandle, false},
		{"server error", nil, testserver.Response{Status: http.StatusInternalServerError}, totoHandle, false},
		{"connection closed", nil, testserver.Response{Status: abortStatus}, totoHandle, false},
		{"host in lower case without the port", RawObject{"id": "https://Remote.TEST:8443/u"}, testserver.Response{Body: `{}`}, totoHandle, false},
		{"ID in an object", RawObject{"id": map[string]any{"id": totoID}}, testserver.Response{Body: `{}`}, totoHandle, false},
		{"no ID", RawObject{"id": nil}, subject, "", true},
		{"ID without a host", RawObject{"id": "urn:toto"}, subject, "", true},
		{"ID that does not parse", RawObject{"id": "https://[remote.test/u"}, subject, "", true},
		{"no user name", RawObject{"preferredUsername": nil}, subject, "", true},
		{"user name is not a string", RawObject{"preferredUsername": 5.0}, subject, "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			serveRemote(t, map[string]testserver.Response{webfingerKey: tt.webfinger})
			object := totoObject(tt.changes)

			got, err := handleOf(context.Background(), object)

			if (err != nil) != tt.wantErr {
				t.Fatalf("want: handleOf(%v) returns an error: %v; got: %v", object, tt.wantErr, err)
			}
			if got != tt.want {
				t.Errorf("want: handleOf(%v) returns %q; got: %q", object, tt.want, got)
			}
		})
	}
}

func TestHandleOfCanceled(t *testing.T) {
	serveRemote(t, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := handleOf(ctx, totoObject(nil))

	if !errors.Is(err, context.Canceled) {
		t.Errorf("want: handleOf() with a canceled context returns context.Canceled; got: %v", err)
	}
}

func TestInitActor(t *testing.T) {
	oldMe, oldActor := Me, LocalActor
	oldUsername, oldDomain := config.Username, config.WebfingerDomain
	t.Cleanup(func() {
		Me, LocalActor = oldMe, oldActor
		config.Username, config.WebfingerDomain = oldUsername, oldDomain
	})
	config.Username, config.WebfingerDomain = "me", "social.test"
	Me = RawObject{"id": localActorID, "type": "Person"}

	if err := InitActor(context.Background()); err != nil {
		t.Fatalf("want: InitActor() returns no error; got: %v", err)
	}

	if want := "@me@social.test"; LocalActor.Handle() != want {
		t.Errorf("want: InitActor() sets the handle %q; got: %q", want, LocalActor.Handle())
	}
}

func TestSaveActor(t *testing.T) {
	openActorDB(t)
	serveRemote(t, totoRoutes(t, totoObject(nil)))
	s := newTestSession(t)
	ctx := context.Background()

	got, err := SaveActor(ctx, s, totoObject(nil))
	if err != nil {
		t.Fatalf("want: SaveActor() returns no error; got: %v", err)
	}

	handle := totoHandle
	want := &Actor{
		ID:           got.ID,
		CreatedAt:    got.CreatedAt,
		UpdatedAt:    got.UpdatedAt,
		APIDColumn:   totoID,
		ActorObject:  ActorObject(totoObject(nil)),
		APTypeColumn: "Person",
		HandleColumn: &handle,
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("SaveActor() returned diff (-want,+got):\n%s", diff)
	}
	if got.ID == 0 || got.CreatedAt.IsZero() || got.UpdatedAt.IsZero() {
		t.Errorf("want: SaveActor() sets the ID and the times; got: %d, %v, %v",
			got.ID, got.CreatedAt, got.UpdatedAt)
	}
	if diff := cmp.Diff([]string{totoID}, storedActorIDs(t, s)); diff != "" {
		t.Errorf("SaveActor() saved actors with diff (-want,+got):\n%s", diff)
	}
	s.Rollback(ctx)
	if diff := cmp.Diff([]string{}, storedActorIDs(t, s)); diff != "" {
		t.Errorf("SaveActor() committed: actors after Rollback have diff (-want,+got):\n%s", diff)
	}
}

func TestSaveActorRefuses(t *testing.T) {
	tests := []struct {
		name    string
		changes RawObject
	}{
		{"not an actor type", RawObject{"type": "Note"}},
		{"list type", RawObject{"type": []any{"Person"}}},
		{"no type", RawObject{"type": nil}},
		{"no ID", RawObject{"id": nil}},
		{"no user name", RawObject{"preferredUsername": nil}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			openActorDB(t)
			serveRemote(t, nil)
			s := newTestSession(t)
			object := totoObject(tt.changes)

			if _, err := SaveActor(context.Background(), s, object); err == nil {
				t.Errorf("want: SaveActor(%v) returns an error; got: nil", object)
			}
			if diff := cmp.Diff([]string{}, storedActorIDs(t, s)); diff != "" {
				t.Errorf("SaveActor(%v) saved actors with diff (-want,+got):\n%s", object, diff)
			}
		})
	}
}

// The paths of FetchActor that send no signed request. TestFetchActorRefresh and
// TestFetchActorNotSaved test the other paths.
func TestFetchActorWithoutRequest(t *testing.T) {
	deleted := savedToto(totoObject(nil), 0)
	deleted.IsDeleted = true
	tests := []struct {
		name           string
		saved          *Actor // nil for no row
		actorID        string
		saveIfNotFound bool
		wantNotFound   bool
		wantErr        bool
	}{
		{"saved actor", savedToto(totoObject(nil), 0), totoID, true, false, false},
		{"saved actor updated 23 hours ago", savedToto(totoObject(nil), 23*time.Hour), totoID, false, false, false},
		{"deleted actor", deleted, totoID, true, true, true},
		{"not saved and not to save", nil, totoID, false, true, true},
		{"local actor", nil, localActorID, true, false, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setLocalActor(t)
			openActorDB(t)
			serveRemote(t, nil)
			s := newTestSession(t)
			var row Actor
			if tt.saved != nil {
				row = *tt.saved
				insertAndCommit(t, s, &row)
			}

			got, err := FetchActor(context.Background(), s, tt.actorID, tt.saveIfNotFound)

			if (err != nil) != tt.wantErr {
				t.Fatalf("want: FetchActor(%q) returns an error: %v; got: %v", tt.actorID, tt.wantErr, err)
			}
			var notFound *ObjectNotFoundError
			if errors.As(err, &notFound) != tt.wantNotFound {
				t.Errorf("want: FetchActor(%q) returns *ObjectNotFoundError: %v; got: %v",
					tt.actorID, tt.wantNotFound, err)
			}
			if requests := fakeRemote.Requests(); len(requests) != 0 {
				t.Errorf("want: FetchActor(%q) sends no request; got: %v", tt.actorID, requests)
			}
			if tt.wantErr {
				return
			}
			if diff := cmp.Diff(&row, got); diff != "" {
				t.Errorf("FetchActor(%q) returned diff (-want,+got):\n%s", tt.actorID, diff)
			}
		})
	}
}

func TestFetchActorRefresh(t *testing.T) {
	tests := []struct {
		name     string
		response RawObject // nil for a server without the actor
		wantName string
	}{
		{"changed actor", fetchedToto(RawObject{"name": "New name"}), "New name"},
		{"unchanged hash", fetchedToto(RawObject{"discoverable": true}), "Toto"},
		{"failed refresh", nil, "Toto"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setHTTPSig(t)
			setLocalActor(t)
			openActorDB(t)
			var routes map[string]testserver.Response
			if tt.response != nil {
				routes = totoRoutes(t, tt.response)
			}
			serveRemote(t, routes)
			s := newTestSession(t)
			saved := savedToto(fetchedToto(nil), 25*time.Hour)
			saved.APIDColumn = totoHTTPID
			insertAndCommit(t, s, saved)

			got, err := FetchActor(context.Background(), s, totoHTTPID, true)
			if err != nil {
				t.Fatalf("want: FetchActor(%q) returns no error; got: %v", totoHTTPID, err)
			}

			if got.Name() != tt.wantName {
				t.Errorf("want: FetchActor(%q).Name() returns %q; got: %q", totoHTTPID, tt.wantName, got.Name())
			}
			wantUpdated := tt.response != nil
			if updated := got.UpdatedAt.After(saved.UpdatedAt); updated != wantUpdated {
				t.Errorf("want: FetchActor(%q) sets the update time: %v; got: %v", totoHTTPID, wantUpdated, updated)
			}
		})
	}
}

func TestFetchActorNotSaved(t *testing.T) {
	const profileURL = "http://remote.test/@toto"
	tests := []struct {
		name    string
		saved   bool // the actor is saved under its ID
		actorID string
	}{
		{"new actor", false, totoHTTPID},
		{"saved under the ID that the server gives", true, profileURL},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setHTTPSig(t)
			setLocalActor(t)
			openActorDB(t)
			routes := totoRoutes(t, fetchedToto(nil))
			routes["remote.test/@toto"] = routes[totoPath]
			serveRemote(t, routes)
			s := newTestSession(t)
			if tt.saved {
				saved := savedToto(fetchedToto(nil), time.Hour)
				saved.APIDColumn = totoHTTPID
				insertAndCommit(t, s, saved)
			}

			got, err := FetchActor(context.Background(), s, tt.actorID, true)
			if err != nil {
				t.Fatalf("want: FetchActor(%q) returns no error; got: %v", tt.actorID, err)
			}

			if got.APID() != totoHTTPID {
				t.Errorf("want: FetchActor(%q) returns the ID %q; got: %q", tt.actorID, totoHTTPID, got.APID())
			}
			if diff := cmp.Diff([]string{totoHTTPID}, storedActorIDs(t, s)); diff != "" {
				t.Errorf("FetchActor(%q) left actors with diff (-want,+got):\n%s", tt.actorID, diff)
			}
		})
	}
}

func TestUpdateActorIfNeeded(t *testing.T) {
	changed := totoObject(RawObject{"name": "New name", "type": "Service"})
	ignored := totoObject(RawObject{"discoverable": true})
	tests := []struct {
		name       string
		object     RawObject
		handle     string
		wantObject RawObject
		wantHandle string
		wantType   string
	}{
		{"changed name", changed, totoHandle, changed, totoHandle, "Service"},
		{"changed handle", ignored, "@toto@social.test", ignored, "@toto@social.test", "Person"},
		{"unchanged hash", ignored, totoHandle, totoObject(nil), totoHandle, "Person"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setLocalActor(t)
			openActorDB(t)
			s := newTestSession(t)
			ctx := context.Background()
			saved := savedToto(totoObject(nil), 48*time.Hour)
			insertAndCommit(t, s, saved)
			oldUpdatedAt := saved.UpdatedAt
			ra, err := NewRemoteActor(ctx, tt.object, &tt.handle)
			if err != nil {
				t.Fatalf("want: NewRemoteActor() returns no error; got: %v", err)
			}

			if err := UpdateActorIfNeeded(ctx, s, saved, ra); err != nil {
				t.Fatalf("want: UpdateActorIfNeeded() returns no error; got: %v", err)
			}

			if !saved.UpdatedAt.After(oldUpdatedAt) {
				t.Errorf("want: UpdateActorIfNeeded() sets a new update time; got: %v", saved.UpdatedAt)
			}
			// The row is fresh now, so FetchActor reads it without a request.
			stored, err := FetchActor(ctx, s, totoID, false)
			if err != nil {
				t.Fatalf("want: FetchActor(%q) returns no error; got: %v", totoID, err)
			}
			values := []struct {
				field     string
				want, got any
			}{
				{"ActorObject", ActorObject(tt.wantObject), stored.ActorObject},
				{"Handle", tt.wantHandle, stored.Handle()},
				{"APType", tt.wantType, stored.APType()},
			}
			for _, v := range values {
				if diff := cmp.Diff(v.want, v.got); diff != "" {
					t.Errorf("UpdateActorIfNeeded() stored %s with diff (-want,+got):\n%s", v.field, diff)
				}
			}
		})
	}
}

// hashOf returns ActorHash of the remote actor object with the handle.
func hashOf(t testing.TB, object RawObject, handle string) ([]byte, error) {
	t.Helper()
	actor, err := NewRemoteActor(context.Background(), object, &handle)
	if err != nil {
		t.Fatalf("want: NewRemoteActor(%v) returns no error; got: %v", object, err)
	}
	return ActorHash(actor)
}

func TestActorHash(t *testing.T) {
	base, err := hashOf(t, totoObject(nil), totoHandle)
	if err != nil {
		t.Fatalf("want: ActorHash() returns no error; got: %v", err)
	}
	if len(base) != 32 {
		t.Errorf("want: ActorHash() returns 32 bytes; got: %d", len(base))
	}
	property := func(name, value string) []any {
		return []any{map[string]any{"type": "PropertyValue", "name": name, "value": value}}
	}
	other := map[string]any{"url": "https://remote.test/other.png"}

	tests := []struct {
		name     string
		changes  RawObject
		handle   string
		wantSame bool
	}{
		{"same object", nil, totoHandle, true},
		{"field that is not hashed", RawObject{"discoverable": true}, totoHandle, true},
		{"other attachment type", RawObject{"attachment": append(property("Web", "https://toto.test"), map[string]any{"type": "Other"})}, totoHandle, true},
		{"ID", RawObject{"id": totoID + "2"}, totoHandle, false},
		{"handle", nil, "@toto@social.test", false},
		{"name", RawObject{"name": "Other"}, totoHandle, false},
		{"user name without a name", RawObject{"name": nil}, totoHandle, false},
		{"summary", RawObject{"summary": "Other"}, totoHandle, false},
		{"URL", RawObject{"url": "https://remote.test/other"}, totoHandle, false},
		{"icon", RawObject{"icon": other}, totoHandle, false},
		{"image", RawObject{"image": other}, totoHandle, false},
		{"attachment name", RawObject{"attachment": property("Blog", "https://toto.test")}, totoHandle, false},
		{"attachment value", RawObject{"attachment": property("Web", "https://other.test")}, totoHandle, false},
		{"public key ID", RawObject{"publicKey": map[string]any{"id": "other", "publicKeyPem": "pk"}}, totoHandle, false},
		{"public key", RawObject{"publicKey": map[string]any{"id": totoID + "#main-key", "publicKeyPem": "other"}}, totoHandle, false},
		{"movedTo", RawObject{"movedTo": "https://other.test/users/toto"}, totoHandle, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := hashOf(t, totoObject(tt.changes), tt.handle)
			if err != nil {
				t.Fatalf("want: ActorHash() returns no error; got: %v", err)
			}
			if same := bytes.Equal(base, got); same != tt.wantSame {
				t.Errorf("want: ActorHash() gives the hash of the base actor: %v; got: %v", tt.wantSame, same)
			}
		})
	}

	t.Run("saved actor", func(t *testing.T) {
		got, err := ActorHash(savedToto(totoObject(nil), 0))
		if err != nil {
			t.Fatalf("want: ActorHash() of a saved actor returns no error; got: %v", err)
		}
		if diff := cmp.Diff(base, got); diff != "" {
			t.Errorf("ActorHash() of a saved actor returned diff (-want,+got):\n%s", diff)
		}
	})
}

func TestActorHashErrors(t *testing.T) {
	property := func(name, value any) []any {
		return []any{map[string]any{"type": "PropertyValue", "name": name, "value": value}}
	}
	tests := []struct {
		name    string
		changes RawObject
	}{
		{"name", RawObject{"name": 5.0}},
		{"summary", RawObject{"summary": 5.0}},
		{"url", RawObject{"url": []any{"https://remote.test/@toto"}}},
		{"movedTo", RawObject{"movedTo": 5.0}},
		{"no url and no string ID", RawObject{"url": nil, "id": map[string]any{"id": totoID}}},
		{"no name and no user name", RawObject{"name": nil, "preferredUsername": nil}},
		{"icon is not an object", RawObject{"icon": "x"}},
		{"icon URL", RawObject{"icon": map[string]any{"url": 5.0}}},
		{"image is not an object", RawObject{"image": "x"}},
		{"image URL", RawObject{"image": map[string]any{"url": 5.0}}},
		{"attachment is not an object", RawObject{"attachment": []any{"x"}}},
		{"attachment name", RawObject{"attachment": property(5.0, "x")}},
		{"attachment value", RawObject{"attachment": property("x", nil)}},
		{"no public key", RawObject{"publicKey": nil}},
		{"public key without an ID", RawObject{"publicKey": map[string]any{"publicKeyPem": "pk"}}},
		{"public key without the PEM", RawObject{"publicKey": map[string]any{"id": "x"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			object := totoObject(tt.changes)
			got, err := hashOf(t, object, totoHandle)
			if err == nil {
				t.Errorf("want: ActorHash(%v) returns an error; got: nil", object)
			}
			if got != nil {
				t.Errorf("want: ActorHash(%v) returns nil; got: %x", object, got)
			}
		})
	}
}

func TestGetActorsMetadata(t *testing.T) {
	setLocalActor(t)
	openActorDB(t)
	serveRemote(t, nil)
	s := newTestSession(t)
	ctx := context.Background()

	const (
		followerID = "https://remote.test/users/follower"
		followedID = "https://remote.test/users/followed"
		rejecterID = "https://remote.test/users/rejecter"
		blockerID  = "https://remote.test/users/blocker"
		undoneID   = "https://remote.test/users/undone"
		goneID     = "https://remote.test/users/gone"
		unsavedID  = "https://remote.test/users/unsaved"

		inboxFollowID    = "https://remote.test/follows/1"
		acceptedFollowID = "https://me.example/o/1"
		rejectedFollowID = "https://me.example/o/2"
	)
	moved := savedToto(totoObject(nil), time.Hour)
	insertAndCommit(t, s, moved)
	gone := savedToto(totoObject(nil), time.Hour)
	gone.APIDColumn, gone.IsDeleted = goneID, true
	insertAndCommit(t, s, gone)

	inbox := func(apType, apID, actorID string) *InboxObject {
		return &InboxObject{
			APTypeColumn: apType, APIDColumn: apID, APActorIDColumn: actorID,
			ObjectData: ObjectData{}, VisibilityColumn: VisibilityDirect,
		}
	}
	follow := inbox("Follow", inboxFollowID, followerID)
	insertAndCommit(t, s, follow)
	insertAndCommit(t, s, &Follower{InboxObjectID: follow.ID, APActorID: followerID})
	insertAndCommit(t, s, &Following{APActorID: followedID})

	sent := func(apID, actorID string, undoneBy *int64) *OutboxObject {
		return &OutboxObject{
			APTypeColumn: "Follow", APIDColumn: apID, ActivityObjectAPIDColumn: &actorID,
			ObjectData: ObjectData{"object": actorID}, VisibilityColumn: VisibilityDirect,
			UndoneByOutboxObjectID: undoneBy,
		}
	}
	undo := int64(100)
	insertAndCommit(t, s, sent(acceptedFollowID, followedID, nil))
	insertAndCommit(t, s, sent(rejectedFollowID, rejecterID, nil))
	insertAndCommit(t, s, sent("https://me.example/o/3", undoneID, &undo))

	reject := inbox("Reject", "https://remote.test/rejects/1", rejecterID)
	followID := rejectedFollowID
	reject.ActivityObjectAPIDColumn = &followID
	insertAndCommit(t, s, reject)
	insertAndCommit(t, s, inbox("Block", "https://remote.test/blocks/1", blockerID))
	undoneBlock := inbox("Block", "https://remote.test/blocks/2", undoneID)
	undoneBlock.UndoneByInboxObjectID = &undo
	insertAndCommit(t, s, undoneBlock)

	actor := func(apID string, movedTo any) BaseActor {
		handle := "@a@remote.test"
		ra, err := NewRemoteActor(ctx, totoObject(RawObject{"id": apID, "movedTo": movedTo}), &handle)
		if err != nil {
			t.Fatalf("want: NewRemoteActor(%q) returns no error; got: %v", apID, err)
		}
		return ra
	}
	actors := []BaseActor{
		actor(followerID, totoID),
		actor(followedID, goneID),
		actor(rejecterID, unsavedID),
		actor(blockerID, localActorID), // FetchActor fails, which is only logged.
		actor(undoneID, nil),
	}

	got, err := GetActorsMetadata(ctx, s, actors)
	if err != nil {
		t.Fatalf("want: GetActorsMetadata() returns no error; got: %v", err)
	}

	followerFollow, accepted, rejected := inboxFollowID, acceptedFollowID, rejectedFollowID
	want := ActorsMetadata{
		followerID: {APActorID: followerID, IsFollower: true, InboxFollowAPID: &followerFollow, MovedTo: moved},
		followedID: {
			APActorID: followedID, IsFollowing: true,
			IsFollowRequestSent: true, OutboxFollowAPID: &accepted,
		},
		rejecterID: {
			APActorID:           rejecterID,
			IsFollowRequestSent: true, IsFollowRequestRejected: true, OutboxFollowAPID: &rejected,
		},
		blockerID: {APActorID: blockerID, HasBlockedLocalActor: true},
		undoneID:  {APActorID: undoneID},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("GetActorsMetadata() returned diff (-want,+got):\n%s", diff)
	}
}

func TestGetActorsMetadataWithoutActors(t *testing.T) {
	openActorDB(t)
	s := newTestSession(t)

	got, err := GetActorsMetadata(context.Background(), s, nil)
	if err != nil {
		t.Fatalf("want: GetActorsMetadata(nil) returns no error; got: %v", err)
	}
	if diff := cmp.Diff(ActorsMetadata{}, got); diff != "" {
		t.Errorf("GetActorsMetadata(nil) returned diff (-want,+got):\n%s", diff)
	}
}

func TestGetActorsMetadataCanceled(t *testing.T) {
	openActorDB(t)
	s := newTestSession(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := GetActorsMetadata(ctx, s, []BaseActor{idActor{id: totoID}})

	if !errors.Is(err, context.Canceled) {
		t.Errorf("want: GetActorsMetadata() with a canceled context returns context.Canceled; got: %v", err)
	}
}

func TestRemoteObjectFromRawObject(t *testing.T) {
	const otherID = "https://other.test/users/x"
	given := idActor{id: totoID}
	tests := []struct {
		name      string
		object    RawObject
		actor     BaseActor
		wantActor string // the ID of the actor of the result
		wantErr   bool
	}{
		{"local actor", RawObject{"actor": localActorID}, nil, localActorID, false},
		{"local actor wins over the given actor", RawObject{"attributedTo": localActorID}, given, localActorID, false},
		{"given actor", RawObject{"attributedTo": totoID}, given, totoID, false},
		{"given actor differs", RawObject{"attributedTo": otherID}, given, "", true},
		{"object without an actor", RawObject{"type": "Note"}, given, "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setLocalActor(t)

			got, err := RemoteObjectFromRawObject(context.Background(), tt.object, tt.actor)

			if (err != nil) != tt.wantErr {
				t.Fatalf("want: RemoteObjectFromRawObject(%v) returns an error: %v; got: %v",
					tt.object, tt.wantErr, err)
			}
			if tt.wantErr {
				return
			}
			if gotID := got.Actor().APID(); gotID != tt.wantActor {
				t.Errorf("want: RemoteObjectFromRawObject(%v).Actor().APID() returns %q; got: %q",
					tt.object, tt.wantActor, gotID)
			}
			if diff := cmp.Diff(tt.object, got.APObject()); diff != "" {
				t.Errorf("RemoteObjectFromRawObject(%v).APObject() returned diff (-want,+got):\n%s",
					tt.object, diff)
			}
		})
	}
}

func TestRemoteObjectFromRawObjectFetchesTheActor(t *testing.T) {
	setHTTPSig(t)
	setLocalActor(t)
	serveRemote(t, totoRoutes(t, fetchedToto(nil)))
	object := RawObject{"id": "https://remote.test/notes/1", "attributedTo": totoHTTPID}

	got, err := RemoteObjectFromRawObject(context.Background(), object, nil)
	if err != nil {
		t.Fatalf("want: RemoteObjectFromRawObject(%v) returns no error; got: %v", object, err)
	}

	if diff := cmp.Diff(fetchedToto(nil), got.Actor().APActor()); diff != "" {
		t.Errorf("RemoteObjectFromRawObject(%v).Actor() returned diff (-want,+got):\n%s", object, diff)
	}
}
