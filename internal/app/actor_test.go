// Tests of app/actor.py, translated in actor.go. TestFetchActor and
// TestInsertedActorHasItsID are the tests of tests/test_actor.py.

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/nevkontakte/microblog.go/internal/config"
	"github.com/nevkontakte/microblog.go/internal/database"
	"github.com/nevkontakte/microblog.go/internal/database/testdb"
	"github.com/nevkontakte/microblog.go/internal/key"
	"github.com/nevkontakte/microblog.go/internal/media"
	"github.com/nevkontakte/microblog.go/internal/testserver"
)

// The remote actor of the tests, on a host that only a testserver.Proxy serves.
const (
	remoteActorID     = "https://remote.test/users/alice"
	remoteActorHandle = "@alice@remote.test"
	// remoteActorHTTPID is the ID of the actor in the tests that fetch it: the proxy
	// refuses https.
	remoteActorHTTPID = "http://remote.test/users/alice"
	remoteActorRoute  = "remote.test/users/alice"
	webfingerRoute    = "remote.test/.well-known/webfinger"
)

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
	LocalActor = remoteActor(t, RawObject{"id": localActorID, "type": "Person"}, "@me@me.example")
}

// remoteActorObject returns a new ActivityPub object of the remote actor, with the
// changes: a nil value removes its key.
func remoteActorObject(changes RawObject) RawObject {
	object := RawObject{
		"id":                remoteActorID,
		"type":              "Person",
		"preferredUsername": "alice",
		"name":              "Alice",
		"summary":           "<p>Hello</p>",
		"url":               "https://remote.test/@alice",
		"inbox":             remoteActorID + "/inbox",
		"outbox":            remoteActorID + "/outbox",
		"icon":              map[string]any{"url": "https://remote.test/icon.png"},
		"image":             map[string]any{"url": "https://remote.test/image.png"},
		"attachment": []any{
			map[string]any{"type": "PropertyValue", "name": "Web", "value": "https://alice.test"},
		},
		"publicKey": map[string]any{"id": remoteActorID + "#main-key", "publicKeyPem": "pk"},
	}
	maps.Copy(object, changes)
	maps.DeleteFunc(object, func(_ string, value any) bool { return value == nil })
	return object
}

// fetchableActorObject returns remoteActorObject with the ID that a test can fetch.
func fetchableActorObject(changes RawObject) RawObject {
	object := remoteActorObject(changes)
	object["id"] = remoteActorHTTPID
	return object
}

// remoteActor returns the RemoteActor of object, with the handle.
func remoteActor(t testing.TB, object RawObject, handle string) *RemoteActor {
	t.Helper()
	actor, err := NewRemoteActor(context.Background(), object, &handle)
	if err != nil {
		t.Fatalf("want: NewRemoteActor(%v) returns no error; got: %v", object, err)
	}
	return actor
}

// savedActor returns a row of the actor of object, updated age ago.
func savedActor(t testing.TB, object RawObject, age time.Duration) *Actor {
	t.Helper()
	apID, ok := object["id"].(string)
	if !ok {
		t.Fatalf("want: the saved actor has a string ID; got: %v", object["id"])
	}
	handle := remoteActorHandle
	return &Actor{
		UpdatedAt:    time.Now().UTC().Add(-age).Truncate(time.Microsecond),
		APIDColumn:   apID,
		ActorObject:  ActorObject(object),
		APTypeColumn: "Person",
		HandleColumn: &handle,
	}
}

// remoteActorRoutes are the routes of a server that has the actor object and its
// WebFinger document.
func remoteActorRoutes(t testing.TB, object RawObject) map[string]testserver.Response {
	t.Helper()
	body, err := json.Marshal(object)
	if err != nil {
		t.Fatalf("want: json.Marshal(%v) returns no error; got: %v", object, err)
	}
	return map[string]testserver.Response{
		remoteActorRoute: {Body: string(body)},
		webfingerRoute:   {Body: `{"subject": "acct:alice@remote.test"}`},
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
	testdb.Open(t)
	// Given a remote actor
	proxy := testserver.NewProxy(t, remoteActorRoutes(t, fetchableActorObject(nil)))
	s := newTestSession(t)
	ctx := context.Background()
	wantRequests := []string{
		remoteActorHTTPID,
		"http://" + webfingerRoute + "?resource=acct%3Aalice%40remote.test",
	}

	// When fetching this actor for the first time
	saved, err := FetchActor(ctx, s, remoteActorHTTPID, true)
	if err != nil {
		t.Fatalf("want: FetchActor(%q) returns no error; got: %v", remoteActorHTTPID, err)
	}

	// Then it has been fetched and saved in DB
	if diff := cmp.Diff(wantRequests, proxy.Requests()); diff != "" {
		t.Errorf("FetchActor(%q) sent requests with diff (-want,+got):\n%s",
			remoteActorHTTPID, diff)
	}
	if diff := cmp.Diff([]string{saved.APID()}, storedActorIDs(t, s)); diff != "" {
		t.Errorf("FetchActor(%q) saved actors with diff (-want,+got):\n%s", remoteActorHTTPID, diff)
	}

	// When fetching it a second time
	fromDB, err := FetchActor(ctx, s, remoteActorHTTPID, true)
	if err != nil {
		t.Fatalf("want: the second FetchActor(%q) returns no error; got: %v",
			remoteActorHTTPID, err)
	}

	// Then it's read from the DB
	if fromDB.APID() != remoteActorHTTPID {
		t.Errorf("want: the second FetchActor(%q) returns the ID %q; got: %q",
			remoteActorHTTPID, remoteActorHTTPID, fromDB.APID())
	}
	if diff := cmp.Diff([]string{remoteActorHTTPID}, storedActorIDs(t, s)); diff != "" {
		t.Errorf("the second FetchActor(%q) left actors with diff (-want,+got):\n%s",
			remoteActorHTTPID, diff)
	}
	if diff := cmp.Diff(wantRequests, proxy.Requests()); diff != "" {
		t.Errorf("the second FetchActor(%q) sent requests with diff (-want,+got):\n%s",
			remoteActorHTTPID, diff)
	}
}

// test_sqlalchemy_factory of the original.
func TestInsertedActorHasItsID(t *testing.T) {
	testdb.Open(t)
	s := newTestSession(t)
	actor := savedActor(t, remoteActorObject(nil), 0)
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

// The getters that give another value when the object has none.
func TestActorObjectFallbacks(t *testing.T) {
	setMediaConfig(t)
	full := ActorObject(remoteActorObject(RawObject{
		"endpoints": map[string]any{"sharedInbox": "https://remote.test/inbox"},
	}))
	bare := ActorObject(remoteActorObject(RawObject{"url": nil, "name": nil, "icon": nil}))
	tests := []struct {
		method string
		given  string
		call   func() (string, error)
		want   string
	}{
		{"URL", "url", full.URL, "https://remote.test/@alice"},
		{"URL", "no url", bare.URL, remoteActorID},
		{"DisplayName", "name", full.DisplayName, "Alice"},
		{"DisplayName", "no name", bare.DisplayName, "alice"},
		{"SharedInboxURL", "shared inbox", full.SharedInboxURL, "https://remote.test/inbox"},
		{"SharedInboxURL", "no endpoints", bare.SharedInboxURL, remoteActorID + "/inbox"},
		{
			"ProxiedIconURL", "icon", full.ProxiedIconURL,
			media.ProxiedMediaURL("https://remote.test/icon.png"),
		},
		{"ProxiedIconURL", "no icon", bare.ProxiedIconURL, mediaBaseURL + "/static/nopic.png"},
	}
	for _, tt := range tests {
		t.Run(tt.method+" with "+tt.given, func(t *testing.T) {
			got, err := tt.call()
			if err != nil {
				t.Fatalf("want: ActorObject.%s() with %s returns no error; got: %v",
					tt.method, tt.given, err)
			}
			if got != tt.want {
				t.Errorf("want: ActorObject.%s() with %s returns %q; got: %q",
					tt.method, tt.given, tt.want, got)
			}
		})
	}
}

// The port drops a tag or an attachment that is not an object (ADR 0060).
func TestActorObjectSkipsItemsThatAreNotObjects(t *testing.T) {
	item := map[string]any{"name": "a"}
	actor := ActorObject{"tag": []any{"x", item, 5.0}, "attachment": []any{"x", item, 5.0}}
	want := []RawObject{item}

	if diff := cmp.Diff(want, actor.Tags()); diff != "" {
		t.Errorf("ActorObject(%v).Tags() returned diff (-want,+got):\n%s", actor, diff)
	}
	if diff := cmp.Diff(want, actor.Attachments()); diff != "" {
		t.Errorf("ActorObject(%v).Attachments() returned diff (-want,+got):\n%s", actor, diff)
	}
}

func TestNewRemoteActor(t *testing.T) {
	given := "@alice@elsewhere.test"
	webfingerRequest := "http://" + webfingerRoute + "?resource=acct%3Aalice%40remote.test"
	tests := []struct {
		name         string
		changes      RawObject
		handle       *string // nil to look up the handle
		wantHandle   string
		wantRequests []string
		wantErr      bool
	}{
		{"given handle", nil, &given, given, nil, false},
		{"handle from WebFinger", nil, nil, "@alice@social.test", []string{webfingerRequest}, false},
		{"not an actor type", RawObject{"type": "Note"}, nil, "", nil, true},
		{"type in a list", RawObject{"type": []any{"Person"}}, nil, "", nil, true},
		{"no ID", RawObject{"id": nil}, nil, "", nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			proxy := testserver.NewProxy(t, map[string]testserver.Response{
				webfingerRoute: {Body: `{"subject": "acct:alice@social.test"}`},
			})
			object := remoteActorObject(tt.changes)

			got, err := NewRemoteActor(context.Background(), object, tt.handle)

			if diff := cmp.Diff(tt.wantRequests, proxy.Requests()); diff != "" {
				t.Errorf("NewRemoteActor(%v) sent requests with diff (-want,+got):\n%s", object, diff)
			}
			if (err != nil) != tt.wantErr {
				t.Fatalf("want: NewRemoteActor(%v) returns an error: %v; got: %v",
					object, tt.wantErr, err)
			}
			if tt.wantErr {
				return
			}
			want := &RemoteActor{
				ActorObject: ActorObject(object),
				apID:        remoteActorID,
				apType:      "Person",
				handle:      tt.wantHandle,
			}
			if diff := cmp.Diff(want, got, cmp.AllowUnexported(RemoteActor{})); diff != "" {
				t.Errorf("NewRemoteActor(%v) returned diff (-want,+got):\n%s", object, diff)
			}
		})
	}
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
		{"no subject", nil, testserver.Response{Body: `{}`}, remoteActorHandle, false},
		{
			"subject without acct", nil,
			testserver.Response{Body: `{"subject": "https://remote.test/alice"}`},
			remoteActorHandle, false,
		},
		{"document is not JSON", nil, testserver.Response{Body: `<html>`}, remoteActorHandle, false},
		{
			"error status", nil, testserver.Response{Status: http.StatusNotFound},
			remoteActorHandle, false,
		},
		{
			"connection closed", nil, testserver.Response{Status: testserver.StatusAbort},
			remoteActorHandle, false,
		},
		{
			"host in lower case without the port", RawObject{"id": "https://Remote.TEST:8443/u"},
			testserver.Response{Body: `{}`}, remoteActorHandle, false,
		},
		{"ID without a host", RawObject{"id": "urn:alice"}, subject, "", true},
		{"no user name", RawObject{"preferredUsername": nil}, subject, "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			testserver.NewProxy(t, map[string]testserver.Response{webfingerRoute: tt.webfinger})
			object := remoteActorObject(tt.changes)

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

// A done context ends the lookup with an error, where a failed request does not.
func TestHandleOfCanceled(t *testing.T) {
	testserver.NewProxy(t, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := handleOf(ctx, remoteActorObject(nil))

	if !errors.Is(err, context.Canceled) {
		t.Errorf("want: handleOf() with a canceled context returns context.Canceled; got: %v", err)
	}
}

func TestSaveActor(t *testing.T) {
	testdb.Open(t)
	testserver.NewProxy(t, remoteActorRoutes(t, remoteActorObject(nil)))
	s := newTestSession(t)
	ctx := context.Background()

	got, err := SaveActor(ctx, s, remoteActorObject(nil))
	if err != nil {
		t.Fatalf("want: SaveActor() returns no error; got: %v", err)
	}

	// SaveActor reads the row back: the database sets the ID and the times.
	if got.ID == 0 || got.CreatedAt.IsZero() || got.UpdatedAt.IsZero() {
		t.Errorf("want: SaveActor() sets the ID and the times; got: %d, %v, %v",
			got.ID, got.CreatedAt, got.UpdatedAt)
	}
	handle := remoteActorHandle
	want := &Actor{
		ID:           got.ID,
		CreatedAt:    got.CreatedAt,
		UpdatedAt:    got.UpdatedAt,
		APIDColumn:   remoteActorID,
		ActorObject:  ActorObject(remoteActorObject(nil)),
		APTypeColumn: "Person",
		HandleColumn: &handle,
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("SaveActor() returned diff (-want,+got):\n%s", diff)
	}
	if diff := cmp.Diff([]string{remoteActorID}, storedActorIDs(t, s)); diff != "" {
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
		{"no ID", RawObject{"id": nil}},
		{"no user name", RawObject{"preferredUsername": nil}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			testdb.Open(t)
			testserver.NewProxy(t, nil)
			s := newTestSession(t)
			object := remoteActorObject(tt.changes)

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
	deleted := savedActor(t, remoteActorObject(nil), 0)
	deleted.IsDeleted = true
	tests := []struct {
		name           string
		saved          *Actor // nil for no row
		actorID        string
		saveIfNotFound bool
		wantNotFound   bool
		wantErr        bool
	}{
		{
			"saved actor updated 23 hours ago", savedActor(t, remoteActorObject(nil), 23*time.Hour),
			remoteActorID, true, false, false,
		},
		{"deleted actor", deleted, remoteActorID, true, true, true},
		{"not saved and not to save", nil, remoteActorID, false, true, true},
		{"local actor", nil, localActorID, true, false, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setLocalActor(t)
			testdb.Open(t)
			proxy := testserver.NewProxy(t, nil)
			s := newTestSession(t)
			if tt.saved != nil {
				insertAndCommit(t, s, tt.saved)
			}

			got, err := FetchActor(context.Background(), s, tt.actorID, tt.saveIfNotFound)

			if (err != nil) != tt.wantErr {
				t.Fatalf("want: FetchActor(%q) returns an error: %v; got: %v",
					tt.actorID, tt.wantErr, err)
			}
			var notFound *ObjectNotFoundError
			if errors.As(err, &notFound) != tt.wantNotFound {
				t.Errorf("want: FetchActor(%q) returns *ObjectNotFoundError: %v; got: %v",
					tt.actorID, tt.wantNotFound, err)
			}
			if requests := proxy.Requests(); len(requests) != 0 {
				t.Errorf("want: FetchActor(%q) sends no request; got: %v", tt.actorID, requests)
			}
			if tt.wantErr {
				return
			}
			if diff := cmp.Diff(tt.saved, got); diff != "" {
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
		{"changed actor", fetchableActorObject(RawObject{"name": "Bob"}), "Bob"},
		{"unchanged hash", fetchableActorObject(RawObject{"discoverable": true}), "Alice"},
		{"failed refresh", nil, "Alice"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setHTTPSig(t)
			setLocalActor(t)
			testdb.Open(t)
			var routes map[string]testserver.Response
			if tt.response != nil {
				routes = remoteActorRoutes(t, tt.response)
			}
			testserver.NewProxy(t, routes)
			s := newTestSession(t)
			saved := savedActor(t, fetchableActorObject(nil), 25*time.Hour)
			insertAndCommit(t, s, saved)

			got, err := FetchActor(context.Background(), s, remoteActorHTTPID, true)
			if err != nil {
				t.Fatalf("want: FetchActor(%q) returns no error; got: %v", remoteActorHTTPID, err)
			}

			if got.Name() != tt.wantName {
				t.Errorf("want: FetchActor(%q).Name() returns %q; got: %q",
					remoteActorHTTPID, tt.wantName, got.Name())
			}
			wantUpdated := tt.response != nil
			if updated := got.UpdatedAt.After(saved.UpdatedAt); updated != wantUpdated {
				t.Errorf("want: FetchActor(%q) sets the update time: %v; got: %v",
					remoteActorHTTPID, wantUpdated, updated)
			}
		})
	}
}

func TestFetchActorNotSaved(t *testing.T) {
	const profileURL = "http://remote.test/@alice"
	tests := []struct {
		name    string
		saved   bool // the actor is saved under its ID
		actorID string
	}{
		{"new actor", false, remoteActorHTTPID},
		{"saved under the ID that the server gives", true, profileURL},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setHTTPSig(t)
			setLocalActor(t)
			testdb.Open(t)
			routes := remoteActorRoutes(t, fetchableActorObject(nil))
			routes["remote.test/@alice"] = routes[remoteActorRoute]
			testserver.NewProxy(t, routes)
			s := newTestSession(t)
			if tt.saved {
				insertAndCommit(t, s, savedActor(t, fetchableActorObject(nil), time.Hour))
			}

			got, err := FetchActor(context.Background(), s, tt.actorID, true)
			if err != nil {
				t.Fatalf("want: FetchActor(%q) returns no error; got: %v", tt.actorID, err)
			}

			if got.APID() != remoteActorHTTPID {
				t.Errorf("want: FetchActor(%q) returns the ID %q; got: %q",
					tt.actorID, remoteActorHTTPID, got.APID())
			}
			if diff := cmp.Diff([]string{remoteActorHTTPID}, storedActorIDs(t, s)); diff != "" {
				t.Errorf("FetchActor(%q) left actors with diff (-want,+got):\n%s", tt.actorID, diff)
			}
		})
	}
}

func TestUpdateActorIfNeeded(t *testing.T) {
	changed := remoteActorObject(RawObject{"name": "Bob", "type": "Service"})
	ignored := remoteActorObject(RawObject{"discoverable": true})
	// stored holds the columns that UpdateActorIfNeeded may change.
	type stored struct {
		Object ActorObject
		Handle string
		Type   string
	}
	tests := []struct {
		name   string
		object RawObject
		handle string
		want   stored
	}{
		{
			"changed actor", changed, "@alice@social.test",
			stored{ActorObject(changed), "@alice@social.test", "Service"},
		},
		{
			"unchanged hash", ignored, remoteActorHandle,
			stored{ActorObject(remoteActorObject(nil)), remoteActorHandle, "Person"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setLocalActor(t)
			testdb.Open(t)
			s := newTestSession(t)
			ctx := context.Background()
			saved := savedActor(t, remoteActorObject(nil), 48*time.Hour)
			insertAndCommit(t, s, saved)
			oldUpdatedAt := saved.UpdatedAt

			err := UpdateActorIfNeeded(ctx, s, saved, remoteActor(t, tt.object, tt.handle))
			if err != nil {
				t.Fatalf("want: UpdateActorIfNeeded() returns no error; got: %v", err)
			}

			if !saved.UpdatedAt.After(oldUpdatedAt) {
				t.Errorf("want: UpdateActorIfNeeded() sets a new update time; got: %v",
					saved.UpdatedAt)
			}
			// The row is fresh now, so FetchActor reads it without a request.
			row, err := FetchActor(ctx, s, remoteActorID, false)
			if err != nil {
				t.Fatalf("want: FetchActor(%q) returns no error; got: %v", remoteActorID, err)
			}
			got := stored{row.ActorObject, row.Handle(), row.APType()}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("UpdateActorIfNeeded() stored the actor with diff (-want,+got):\n%s", diff)
			}
		})
	}
}

func TestActorHash(t *testing.T) {
	base, err := ActorHash(remoteActor(t, remoteActorObject(nil), remoteActorHandle))
	if err != nil {
		t.Fatalf("want: ActorHash() returns no error; got: %v", err)
	}
	other := map[string]any{"type": "Other"}
	web := func(value string) []any {
		return []any{map[string]any{"type": "PropertyValue", "name": "Web", "value": value}}
	}
	tests := []struct {
		name     string
		actor    BaseActor
		wantSame bool
	}{
		{"saved actor", savedActor(t, remoteActorObject(nil), 0), true},
		{
			"field that is not hashed",
			remoteActor(t, remoteActorObject(RawObject{"discoverable": true}), remoteActorHandle),
			true,
		},
		{
			// The port skips it (ADR 0060).
			"attachment that is not an object",
			remoteActor(t, remoteActorObject(RawObject{
				"attachment": append(web("https://alice.test"), "x"),
			}), remoteActorHandle),
			true,
		},
		{
			"attachment that is not a PropertyValue",
			remoteActor(t, remoteActorObject(RawObject{
				"attachment": append(web("https://alice.test"), other),
			}), remoteActorHandle),
			true,
		},
		{
			"name",
			remoteActor(t, remoteActorObject(RawObject{"name": "Bob"}), remoteActorHandle),
			false,
		},
		{"handle", remoteActor(t, remoteActorObject(nil), "@alice@social.test"), false},
		{
			"attachment value",
			remoteActor(t, remoteActorObject(RawObject{"attachment": web("https://bob.test")}),
				remoteActorHandle),
			false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ActorHash(tt.actor)
			if err != nil {
				t.Fatalf("want: ActorHash() returns no error; got: %v", err)
			}
			if same := bytes.Equal(base, got); same != tt.wantSame {
				t.Errorf("want: ActorHash() gives the hash of the base actor: %v; got: %v",
					tt.wantSame, same)
			}
		})
	}
}

func TestActorHashErrors(t *testing.T) {
	withChanges := func(changes RawObject) BaseActor {
		return remoteActor(t, remoteActorObject(changes), remoteActorHandle)
	}
	noHandle := savedActor(t, remoteActorObject(nil), 0)
	noHandle.HandleColumn = nil
	tests := []struct {
		name  string
		actor BaseActor
	}{
		{"saved actor without a handle", noHandle},
		{"summary is not a string", withChanges(RawObject{"summary": 5.0})},
		{"no name and no user name", withChanges(RawObject{"name": nil, "preferredUsername": nil})},
		{"icon URL is not a string", withChanges(RawObject{"icon": map[string]any{"url": 5.0}})},
		{
			"PropertyValue without a value",
			withChanges(RawObject{"attachment": []any{
				map[string]any{"type": "PropertyValue", "name": "Web"},
			}}),
		},
		{"no public key", withChanges(RawObject{"publicKey": nil})},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := ActorHash(tt.actor); err == nil {
				t.Errorf("want: ActorHash(%v) returns an error; got: nil", tt.actor.APActor())
			}
		})
	}
}

func TestGetActorsMetadata(t *testing.T) {
	setLocalActor(t)
	testdb.Open(t)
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
	moved := savedActor(t, remoteActorObject(nil), time.Hour)
	insertAndCommit(t, s, moved)
	gone := savedActor(t, remoteActorObject(RawObject{"id": goneID}), time.Hour)
	gone.IsDeleted = true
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
		object := remoteActorObject(RawObject{"id": apID, "movedTo": movedTo})
		return remoteActor(t, object, "@a@remote.test")
	}
	actors := []BaseActor{
		actor(followerID, remoteActorID),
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
		followerID: {
			APActorID: followerID, IsFollower: true, InboxFollowAPID: &followerFollow,
			MovedTo: moved,
		},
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

func TestRemoteObjectFromRawObject(t *testing.T) {
	given := idActor{id: remoteActorID}
	tests := []struct {
		name      string
		object    RawObject
		wantActor string // the ID of the actor of the result
		wantErr   bool
	}{
		{
			"local actor wins over the given actor", RawObject{"attributedTo": localActorID},
			localActorID, false,
		},
		{"given actor", RawObject{"attributedTo": remoteActorID}, remoteActorID, false},
		{"given actor differs", RawObject{"attributedTo": "https://other.test/users/bob"}, "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setLocalActor(t)

			got, err := RemoteObjectFromRawObject(context.Background(), tt.object, given)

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
	testserver.NewProxy(t, remoteActorRoutes(t, fetchableActorObject(nil)))
	object := RawObject{"id": "https://remote.test/notes/1", "attributedTo": remoteActorHTTPID}

	got, err := RemoteObjectFromRawObject(context.Background(), object, nil)
	if err != nil {
		t.Fatalf("want: RemoteObjectFromRawObject(%v) returns no error; got: %v", object, err)
	}

	if diff := cmp.Diff(fetchableActorObject(nil), got.Actor().APActor()); diff != "" {
		t.Errorf("RemoteObjectFromRawObject(%v).Actor() returned diff (-want,+got):\n%s",
			object, diff)
	}
}
