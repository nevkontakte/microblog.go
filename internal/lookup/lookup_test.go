// Tests of app/lookup.py, translated in lookup.go.

package lookup_test

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/nevkontakte/microblog.go/internal/app"
	"github.com/nevkontakte/microblog.go/internal/config"
	"github.com/nevkontakte/microblog.go/internal/key"
	"github.com/nevkontakte/microblog.go/internal/lookup"
	"github.com/nevkontakte/microblog.go/internal/testserver"
	"github.com/nevkontakte/microblog.go/internal/urlcheck"
)

// The documents of the tests, on a host that only a testserver.Proxy serves. The IDs have
// the scheme http, because the proxy refuses https.
const (
	actorID     = "http://remote.test/users/alice"
	actorHandle = "@alice@remote.test"
	noteID      = "http://remote.test/notes/1"
	createID    = "http://remote.test/activities/1"
	pageURL     = "http://remote.test/page"

	actorRoute     = "remote.test/users/alice"
	noteRoute      = "remote.test/notes/1"
	createRoute    = "remote.test/activities/1"
	pageRoute      = "remote.test/page"
	webfingerRoute = "remote.test/.well-known/webfinger"

	webfingerRequest = "http://" + webfingerRoute + "?resource=acct%3Aalice%40remote.test"
)

// setLocalActor sets the local actor and the key that signs the requests of the test.
func setLocalActor(t testing.TB) {
	t.Helper()
	oldPath, oldAuth, oldActor := config.KeyPath, app.Auth, app.LocalActor
	t.Cleanup(func() { config.KeyPath, app.Auth, app.LocalActor = oldPath, oldAuth, oldActor })

	config.KeyPath = filepath.Join(t.TempDir(), "key.pem")
	if err := key.GenerateKey(config.KeyPath); err != nil {
		t.Fatalf("want: key.GenerateKey() returns no error; got: %v", err)
	}
	if err := app.InitHTTPSig(); err != nil {
		t.Fatalf("want: app.InitHTTPSig() returns no error; got: %v", err)
	}
	handle := "@me@me.example"
	actor, err := app.NewRemoteActor(context.Background(),
		app.RawObject{"id": "https://me.example", "type": "Person"}, &handle)
	if err != nil {
		t.Fatalf("want: app.NewRemoteActor() of the local actor returns no error; got: %v", err)
	}
	app.LocalActor = actor
}

// document returns the response with the JSON of object.
func document(t testing.TB, object app.RawObject) testserver.Response {
	t.Helper()
	body, err := json.Marshal(object)
	if err != nil {
		t.Fatalf("want: json.Marshal(%v) returns no error; got: %v", object, err)
	}
	return testserver.Response{Body: string(body)}
}

// page returns a response with the body and the content type.
func page(contentType, body string) testserver.Response {
	return testserver.Response{Header: http.Header{"Content-Type": {contentType}}, Body: body}
}

// routes returns the responses for the actor, its WebFinger document and the note, with
// the changes.
func routes(t testing.TB, changes map[string]testserver.Response) map[string]testserver.Response {
	t.Helper()
	all := map[string]testserver.Response{
		actorRoute: document(t, app.RawObject{
			"id": actorID, "type": "Person", "preferredUsername": "alice",
		}),
		webfingerRoute: {Body: `{"subject": "acct:alice@remote.test", "links": [` +
			`{"rel": "self", "type": "application/activity+json", "href": "` + actorID + `"}]}`},
		noteRoute: document(t, app.RawObject{
			"id": noteID, "type": "Note", "attributedTo": actorID,
		}),
	}
	maps.Copy(all, changes)
	return all
}

func TestLookupActor(t *testing.T) {
	// A URL whose path has a mention. re.match of the original does not find it, because it
	// is not at the start.
	const mentionURL = "http://remote.test/web/@bob@other.test"
	tests := []struct {
		name         string
		query        string
		wantRequests []string
	}{
		{"URL", actorID, []string{actorID, webfingerRequest}},
		{
			"URL with a mention in its path",
			mentionURL,
			[]string{mentionURL, webfingerRequest},
		},
		{
			"handle with a leading @",
			actorHandle,
			[]string{webfingerRequest, actorID, webfingerRequest},
		},
		{
			"handle without a leading @, with space around it",
			" \talice@remote.test\n",
			[]string{webfingerRequest, actorID, webfingerRequest},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setLocalActor(t)
			all := routes(t, nil)
			all["remote.test/web/@bob@other.test"] = all[actorRoute]
			proxy := testserver.NewProxy(t, all)

			actor, object, err := lookup.Lookup(context.Background(), nil, tt.query)
			if err != nil {
				t.Fatalf("want: Lookup(%q) returns no error; got: %v", tt.query, err)
			}
			if object != nil {
				t.Errorf("want: Lookup(%q) returns no object; got: %v", tt.query, object.APObject())
			}
			if actor == nil {
				t.Fatalf("want: Lookup(%q) returns an actor; got: nil", tt.query)
			}
			if got := actor.APID(); got != actorID {
				t.Errorf("want: Lookup(%q) returns the actor %q; got: %q", tt.query, actorID, got)
			}
			if got := actor.Handle(); got != actorHandle {
				t.Errorf("want: Lookup(%q) returns the handle %q; got: %q",
					tt.query, actorHandle, got)
			}
			if diff := cmp.Diff(tt.wantRequests, proxy.Requests()); diff != "" {
				t.Errorf("Lookup(%q) sent requests with diff (-want,+got):\n%s", tt.query, diff)
			}
		})
	}
}

func TestLookupObject(t *testing.T) {
	embeddedNote := app.RawObject{"id": noteID, "type": "Note", "attributedTo": actorID}
	tests := []struct {
		name         string
		query        string
		changes      map[string]testserver.Response
		wantRequests []string
	}{
		{"note", noteID, nil, []string{noteID, actorID, webfingerRequest}},
		{
			"type list",
			noteID,
			map[string]testserver.Response{noteRoute: document(t, app.RawObject{
				"id": noteID, "type": []any{"Note"}, "attributedTo": actorID,
			})},
			[]string{noteID, actorID, webfingerRequest},
		},
		{
			"Create with its object",
			createID,
			map[string]testserver.Response{createRoute: document(t, app.RawObject{
				"id": createID, "type": "Create", "actor": actorID, "object": embeddedNote,
			})},
			[]string{createID, actorID, webfingerRequest},
		},
		{
			"Create with the ID of its object",
			createID,
			map[string]testserver.Response{createRoute: document(t, app.RawObject{
				"id": createID, "type": "Create", "actor": actorID, "object": noteID,
			})},
			[]string{createID, noteID, actorID, webfingerRequest},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setLocalActor(t)
			proxy := testserver.NewProxy(t, routes(t, tt.changes))

			actor, object, err := lookup.Lookup(context.Background(), nil, tt.query)
			if err != nil {
				t.Fatalf("want: Lookup(%q) returns no error; got: %v", tt.query, err)
			}
			if actor != nil {
				t.Errorf("want: Lookup(%q) returns no actor; got: %q", tt.query, actor.APID())
			}
			if object == nil {
				t.Fatalf("want: Lookup(%q) returns an object; got: nil", tt.query)
			}
			if got := object.APObject()["id"]; got != noteID {
				t.Errorf("want: Lookup(%q) returns the object %q; got: %v", tt.query, noteID, got)
			}
			if got := object.Actor().APID(); got != actorID {
				t.Errorf("want: Lookup(%q) returns an object of %q; got: %q",
					tt.query, actorID, got)
			}
			if diff := cmp.Diff(tt.wantRequests, proxy.Requests()); diff != "" {
				t.Errorf("Lookup(%q) sent requests with diff (-want,+got):\n%s", tt.query, diff)
			}
		})
	}
}

func TestLookupAlternate(t *testing.T) {
	const link = `<link rel="alternate" type="application/activity+json" href="` + noteID + `">`
	tests := []struct {
		name         string
		html         string
		wantRequests []string
	}{
		{"link element", link, []string{pageURL, noteID, actorID, webfingerRequest}},
		// html5lib parses the content of <noscript> as elements, so
		// mf2py.parse(doc="<noscript><link ...></noscript>")["alternates"] has the link.
		{
			"link in noscript",
			"<noscript>" + link + "</noscript>",
			[]string{pageURL, noteID, actorID, webfingerRequest},
		},
		// mf2py.parse(doc=...)["alternates"] lists each of these links in this order, and
		// the original fetches each one of the ActivityPub type: the last one wins.
		{
			"several alternates",
			`<a rel="me alternate" type="application/activity+json" href="` + actorID + `">a</a>` +
				`<link rel="alternate" type="application/rss+xml" href="http://remote.test/feed">` +
				link,
			[]string{pageURL, actorID, noteID, actorID, webfingerRequest},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setLocalActor(t)
			proxy := testserver.NewProxy(t, routes(t, map[string]testserver.Response{
				pageRoute: page("text/html; charset=utf-8", tt.html),
			}))

			actor, object, err := lookup.Lookup(context.Background(), nil, pageURL)
			if err != nil {
				t.Fatalf("want: Lookup(%q) returns no error; got: %v", pageURL, err)
			}
			if actor != nil {
				t.Errorf("want: Lookup(%q) returns no actor; got: %q", pageURL, actor.APID())
			}
			if object == nil {
				t.Fatalf("want: Lookup(%q) returns an object; got: nil", pageURL)
			}
			if got := object.APObject()["id"]; got != noteID {
				t.Errorf("want: Lookup(%q) returns the object %q; got: %v", pageURL, noteID, got)
			}
			if diff := cmp.Diff(tt.wantRequests, proxy.Requests()); diff != "" {
				t.Errorf("Lookup(%q) sent requests with diff (-want,+got):\n%s", pageURL, diff)
			}
		})
	}
}

func TestLookupNotAnObject(t *testing.T) {
	const link = `<link rel="alternate" type="application/activity+json" href="` + noteID + `">`
	tests := []struct {
		name    string
		query   string
		changes map[string]testserver.Response
		// wantURL is the URL of the *app.NotAnObjectError.
		wantURL      string
		wantRequests []string
	}{
		{
			"handle without an actor URL",
			actorHandle,
			map[string]testserver.Response{
				webfingerRoute: {Body: `{"subject": "acct:alice@remote.test"}`},
			},
			"",
			[]string{webfingerRequest},
		},
		{
			"page that is not HTML",
			pageURL,
			map[string]testserver.Response{pageRoute: page("text/plain", link)},
			pageURL,
			[]string{pageURL},
		},
		{
			"HTML without an alternate",
			pageURL,
			map[string]testserver.Response{pageRoute: page("text/html", "<p>Hello</p>")},
			pageURL,
			[]string{pageURL},
		},
		// An empty dict is false in Python, so the original raises the first error.
		{
			"alternate that is an empty object",
			pageURL,
			map[string]testserver.Response{
				pageRoute: page("text/html", link),
				noteRoute: {Body: `{}`},
			},
			pageURL,
			[]string{pageURL, noteID},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setLocalActor(t)
			proxy := testserver.NewProxy(t, routes(t, tt.changes))

			_, _, err := lookup.Lookup(context.Background(), nil, tt.query)

			var notAnObject *app.NotAnObjectError
			if !errors.As(err, &notAnObject) {
				t.Fatalf("want: Lookup(%q) returns an *app.NotAnObjectError; got: %v", tt.query, err)
			}
			if notAnObject.URL != tt.wantURL {
				t.Errorf("want: the error of Lookup(%q) has the URL %q; got: %q",
					tt.query, tt.wantURL, notAnObject.URL)
			}
			if diff := cmp.Diff(tt.wantRequests, proxy.Requests()); diff != "" {
				t.Errorf("Lookup(%q) sent requests with diff (-want,+got):\n%s", tt.query, diff)
			}
		})
	}
}

func TestLookupErrors(t *testing.T) {
	isNotFound := func(err error) bool { return errors.As(err, new(*app.ObjectNotFoundError)) }
	isInvalidURL := func(err error) bool { return errors.As(err, new(*urlcheck.InvalidURLError)) }
	anyError := func(err error) bool { return err != nil }
	tests := []struct {
		name  string
		query string
		// document is the response for noteID.
		document testserver.Response
		// wantErr tells whether the error is the expected one.
		wantErr func(error) bool
	}{
		{"handle without a host", "@alice", testserver.Response{}, anyError},
		{"not found", noteID, testserver.Response{Status: http.StatusNotFound}, isNotFound},
		{"query that is not a URL", "hello", testserver.Response{}, isInvalidURL},
		{
			"relative alternate",
			noteID,
			page("text/html", `<link rel="alternate" type="application/activity+json" href="/r">`),
			isInvalidURL,
		},
		{
			"alternate that is not found",
			noteID,
			page("text/html", `<link rel="alternate" type="application/activity+json" `+
				`href="http://remote.test/gone">`),
			isNotFound,
		},
		{"no type", noteID, document(t, app.RawObject{"id": noteID}), anyError},
		{"empty type list", noteID, document(t, app.RawObject{"type": []any{}}), anyError},
		// RemoteActor of the original raises ValueError when "type" is a list.
		{
			"actor type in a list",
			noteID,
			document(t, app.RawObject{"id": actorID, "type": []any{"Person"}}),
			anyError,
		},
		{
			"Create without an object",
			noteID,
			document(t, app.RawObject{"type": "Create", "actor": actorID}),
			anyError,
		},
		{"object without an actor", noteID, document(t, app.RawObject{"type": "Note"}), anyError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setLocalActor(t)
			testserver.NewProxy(t, routes(t, map[string]testserver.Response{noteRoute: tt.document}))

			actor, object, err := lookup.Lookup(context.Background(), nil, tt.query)

			if !tt.wantErr(err) {
				t.Errorf("want: Lookup(%q) returns the error of the case %q; got: %v",
					tt.query, tt.name, err)
			}
			if actor != nil || object != nil {
				t.Errorf("want: Lookup(%q) returns no result; got: actor %v, object %v",
					tt.query, actor, object)
			}
		})
	}
}
