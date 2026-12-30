package app

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/nevkontakte/microblog.go/internal/config"
	"github.com/nevkontakte/microblog.go/internal/testserver"
)

// localActorID is the ID of the local actor in the tests that wrap or unwrap an activity.
const localActorID = "https://me.example/"

// setLocalActorID sets config.ID for the test, and restores it when the test ends.
func setLocalActorID(t testing.TB) {
	t.Helper()
	old := config.ID
	config.ID = localActorID
	t.Cleanup(func() { config.ID = old })
}

// fakeActor is a BaseActor that knows only its followers collection. The embedded nil
// interface makes any other method panic.
type fakeActor struct {
	BaseActor
	followers string
}

func (a fakeActor) FollowersCollectionID() string { return a.followers }

func TestRawObjectTruthy(t *testing.T) {
	tests := []struct {
		name string
		obj  RawObject
		want bool
	}{
		{"missing key", RawObject{}, false},
		{"nil", RawObject{"k": nil}, false},
		{"false", RawObject{"k": false}, false},
		{"true", RawObject{"k": true}, true},
		{"empty string", RawObject{"k": ""}, false},
		{"string", RawObject{"k": "x"}, true},
		{"zero float", RawObject{"k": float64(0)}, false},
		{"float", RawObject{"k": 1.5}, true},
		{"zero int", RawObject{"k": 0}, false},
		{"int", RawObject{"k": 2}, true},
		{"empty list", RawObject{"k": []any{}}, false},
		{"list", RawObject{"k": []any{nil}}, true},
		{"empty map", RawObject{"k": map[string]any{}}, false},
		{"map", RawObject{"k": map[string]any{"a": 1}}, true},
		{"empty RawObject", RawObject{"k": RawObject{}}, false},
		{"RawObject", RawObject{"k": RawObject{"a": 1}}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.obj.Truthy("k"); got != tt.want {
				t.Errorf("want: RawObject(%v).Truthy(%q) returns %v; got: %v", tt.obj, "k", tt.want, got)
			}
		})
	}
}

func TestVisibilityEnumValue(t *testing.T) {
	// Each value is the output of VisibilityEnum.<name>.value in Python.
	tests := []struct {
		v    VisibilityEnum
		want string
	}{
		{VisibilityPublic, "public"},
		{VisibilityFollowersOnly, "followers-only"},
	}
	for _, tt := range tests {
		t.Run(string(tt.v), func(t *testing.T) {
			if got := tt.v.Value(); got != tt.want {
				t.Errorf("want: VisibilityEnum(%q).Value() returns %q; got: %q", tt.v, tt.want, got)
			}
		})
	}
}

func TestVisibilityEnumGetDisplayName(t *testing.T) {
	tests := []struct {
		v    VisibilityEnum
		want string
	}{
		{VisibilityPublic, "Public - sent to followers and visible on the homepage"},
		{VisibilityUnlisted, "Unlisted - like public, but hidden from the homepage"},
		{VisibilityFollowersOnly, "Followers only"},
		{VisibilityDirect, "Direct - only visible for mentioned actors"},
	}
	for _, tt := range tests {
		t.Run(string(tt.v), func(t *testing.T) {
			if got := tt.v.GetDisplayName(); got != tt.want {
				t.Errorf("want: VisibilityEnum(%q).GetDisplayName() returns %q; got: %q", tt.v, tt.want, got)
			}
		})
	}
}

func TestVisibilityEnumGetDisplayNameUnknownPanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Errorf("want: VisibilityEnum(%q).GetDisplayName() panics; got: no panic", "NOPE")
		}
	}()
	VisibilityEnum("NOPE").GetDisplayName()
}

func TestAsList(t *testing.T) {
	tests := []struct {
		name string
		in   any
		want []any
	}{
		{"list stays", []any{"a", "b"}, []any{"a", "b"}},
		{"empty list stays", []any{}, []any{}},
		{"string is wrapped", "a", []any{"a"}},
		{"object is wrapped", map[string]any{"id": "a"}, []any{map[string]any{"id": "a"}}},
		{"nil is wrapped", nil, []any{nil}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := AsList(tt.in)
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("AsList(%v) returned diff (-want,+got):\n%s", tt.in, diff)
			}
		})
	}
}

func TestGetID(t *testing.T) {
	tests := []struct {
		name    string
		in      any
		want    string
		wantErr bool
	}{
		{"string", "https://a.example/1", "https://a.example/1", false},
		{"map", map[string]any{"id": "https://a.example/2"}, "https://a.example/2", false},
		{"RawObject", RawObject{"id": "https://a.example/3"}, "https://a.example/3", false},
		{"missing id", map[string]any{"type": "Note"}, "", true},
		{"missing id in RawObject", RawObject{}, "", true},
		{"id is not a string", RawObject{"id": 5.0}, "", true},
		{"number", 5.0, "", true},
		{"nil", nil, "", true},
		{"list", []any{"a"}, "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := GetID(tt.in)
			if (err != nil) != tt.wantErr {
				t.Fatalf("want: GetID(%v) returns an error: %v; got: %v", tt.in, tt.wantErr, err)
			}
			if got != tt.want {
				t.Errorf("want: GetID(%v) returns %q; got: %q", tt.in, tt.want, got)
			}
		})
	}
}

func TestObjectVisibility(t *testing.T) {
	const followers = "https://me.example/followers"
	tests := []struct {
		name     string
		activity RawObject
		actor    fakeActor
		want     VisibilityEnum
	}{
		{"public in to", RawObject{"to": []any{ASPublic}, "cc": []any{followers}}, fakeActor{followers: followers}, VisibilityPublic},
		{"public in to as string", RawObject{"to": ASPublic}, fakeActor{followers: followers}, VisibilityPublic},
		{"public in cc", RawObject{"to": []any{followers}, "cc": []any{ASPublic}}, fakeActor{followers: followers}, VisibilityUnlisted},
		{"public in cc as string", RawObject{"cc": ASPublic}, fakeActor{followers: followers}, VisibilityUnlisted},
		{"followers in to", RawObject{"to": []any{followers}}, fakeActor{followers: followers}, VisibilityFollowersOnly},
		{"followers in cc", RawObject{"to": []any{"https://a.example/u"}, "cc": []any{followers}}, fakeActor{followers: followers}, VisibilityFollowersOnly},
		{"direct to one actor", RawObject{"to": []any{"https://a.example/u"}}, fakeActor{followers: followers}, VisibilityDirect},
		{"direct without audience", RawObject{}, fakeActor{followers: followers}, VisibilityDirect},
		{"direct when the actor has no followers collection", RawObject{"to": []any{""}}, fakeActor{}, VisibilityDirect},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ObjectVisibility(tt.activity, tt.actor); got != tt.want {
				t.Errorf("want: ObjectVisibility(%v) returns %q; got: %q", tt.activity, tt.want, got)
			}
		})
	}
}

func TestGetActorID(t *testing.T) {
	tests := []struct {
		name     string
		activity RawObject
		want     string
		wantErr  bool
	}{
		{"attributedTo string", RawObject{"attributedTo": "https://a.example/u"}, "https://a.example/u", false},
		{"attributedTo list", RawObject{"attributedTo": []any{"https://a.example/u", "https://b.example/u"}}, "https://a.example/u", false},
		{"attributedTo object", RawObject{"attributedTo": map[string]any{"id": "https://a.example/u"}}, "https://a.example/u", false},
		{"attributedTo wins over actor", RawObject{"attributedTo": "https://a.example/u", "actor": "https://b.example/u"}, "https://a.example/u", false},
		{"actor string", RawObject{"actor": "https://b.example/u"}, "https://b.example/u", false},
		{"actor object", RawObject{"actor": RawObject{"id": "https://b.example/u"}}, "https://b.example/u", false},
		{"empty attributedTo", RawObject{"attributedTo": []any{}, "actor": "https://b.example/u"}, "", true},
		{"no actor", RawObject{"type": "Note"}, "", true},
		{"bad attributedTo", RawObject{"attributedTo": 5.0}, "", true},
		{"bad actor", RawObject{"actor": 5.0}, "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := GetActorID(tt.activity)
			if (err != nil) != tt.wantErr {
				t.Fatalf("want: GetActorID(%v) returns an error: %v; got: %v", tt.activity, tt.wantErr, err)
			}
			if got != tt.want {
				t.Errorf("want: GetActorID(%v) returns %q; got: %q", tt.activity, tt.want, got)
			}
		})
	}
}

func TestGetObjectID(t *testing.T) {
	tests := []struct {
		name     string
		activity RawObject
		want     string
		wantErr  bool
	}{
		{"string", RawObject{"object": "https://a.example/1"}, "https://a.example/1", false},
		{"object", RawObject{"object": map[string]any{"id": "https://a.example/2"}}, "https://a.example/2", false},
		{"RawObject", RawObject{"object": RawObject{"id": "https://a.example/3"}}, "https://a.example/3", false},
		{"no object", RawObject{"type": "Like"}, "", true},
		{"object without id", RawObject{"object": RawObject{}}, "", true},
		{"bad object", RawObject{"object": 5.0}, "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := GetObjectID(tt.activity)
			if (err != nil) != tt.wantErr {
				t.Fatalf("want: GetObjectID(%v) returns an error: %v; got: %v", tt.activity, tt.wantErr, err)
			}
			if got != tt.want {
				t.Errorf("want: GetObjectID(%v) returns %q; got: %q", tt.activity, tt.want, got)
			}
		})
	}
}

func TestRemoveContext(t *testing.T) {
	t.Run("removes the context in a copy", func(t *testing.T) {
		in := RawObject{"@context": ASCtx, "id": "a", "type": "Note"}
		got := RemoveContext(in)
		want := RawObject{"id": "a", "type": "Note"}
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("RemoveContext(%v) returned diff (-want,+got):\n%s", in, diff)
		}
		if _, ok := in["@context"]; !ok {
			t.Errorf("want: RemoveContext leaves the argument unchanged; got: %v", in)
		}
	})
	t.Run("without a context", func(t *testing.T) {
		in := RawObject{"id": "a"}
		got := RemoveContext(in)
		if diff := cmp.Diff(in, got); diff != "" {
			t.Errorf("RemoveContext(%v) returned diff (-want,+got):\n%s", in, diff)
		}
	})
}

func TestWrapObject(t *testing.T) {
	setLocalActorID(t)
	tests := []struct {
		name    string
		in      RawObject
		want    RawObject
		wantErr bool
	}{
		{
			name: "create",
			in: RawObject{
				"@context": ASCtx, "id": "https://me.example/o/1", "type": "Note", "published": "2024-01-02T03:04:05Z",
				"to": []any{ASPublic}, "cc": []any{"https://me.example/followers"},
			},
			want: RawObject{
				"@context":  ASExtendedCtx,
				"actor":     localActorID,
				"to":        []any{ASPublic},
				"cc":        []any{"https://me.example/followers"},
				"id":        "https://me.example/o/1/activity",
				"object":    RawObject{"id": "https://me.example/o/1", "type": "Note", "published": "2024-01-02T03:04:05Z", "to": []any{ASPublic}, "cc": []any{"https://me.example/followers"}},
				"published": "2024-01-02T03:04:05Z",
				"type":      "Create",
			},
		},
		{
			name: "create without audience",
			in:   RawObject{"id": "https://me.example/o/2", "type": "Note", "published": "p"},
			want: RawObject{
				"@context":  ASExtendedCtx,
				"actor":     localActorID,
				"to":        []any{},
				"cc":        []any{},
				"id":        "https://me.example/o/2/activity",
				"object":    RawObject{"id": "https://me.example/o/2", "type": "Note", "published": "p"},
				"published": "p",
				"type":      "Create",
			},
		},
		{
			name: "update",
			in:   RawObject{"id": "https://me.example/o/3", "type": "Note", "published": "p", "updated": "u"},
			want: RawObject{
				"@context":  ASExtendedCtx,
				"actor":     localActorID,
				"to":        []any{},
				"cc":        []any{},
				"id":        "https://me.example/o/3/update_activity/u",
				"object":    RawObject{"id": "https://me.example/o/3", "type": "Note", "published": "p", "updated": "u"},
				"published": "p",
				"updated":   "u",
				"type":      "Update",
			},
		},
		{name: "no id", in: RawObject{"published": "p"}, wantErr: true},
		{name: "id is not a string", in: RawObject{"id": 1.0, "published": "p"}, wantErr: true},
		{name: "no published", in: RawObject{"id": "https://me.example/o/4"}, wantErr: true},
		{name: "updated is not a string", in: RawObject{"id": "https://me.example/o/5", "published": "p", "updated": 1.0}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := WrapObject(tt.in)
			if (err != nil) != tt.wantErr {
				t.Fatalf("want: WrapObject(%v) returns an error: %v; got: %v", tt.in, tt.wantErr, err)
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("WrapObject(%v) returned diff (-want,+got):\n%s", tt.in, diff)
			}
		})
	}
}

func TestWrapObjectIfNeeded(t *testing.T) {
	setLocalActorID(t)
	tests := []struct {
		name     string
		in       RawObject
		wantType any // the "type" of the result, nil when an error is wanted
		wantSame bool
		wantErr  bool
	}{
		{name: "Note", in: RawObject{"type": "Note", "id": "https://me.example/o/1", "published": "p"}, wantType: "Create"},
		{name: "Article", in: RawObject{"type": "Article", "id": "https://me.example/o/2", "published": "p"}, wantType: "Create"},
		{name: "Question", in: RawObject{"type": "Question", "id": "https://me.example/o/3", "published": "p"}, wantType: "Create"},
		{name: "Question update", in: RawObject{"type": "Question", "id": "https://me.example/o/3", "published": "p", "updated": "u"}, wantType: "Update"},
		{name: "other type is unchanged", in: RawObject{"type": "Like", "id": "https://me.example/o/4"}, wantType: "Like", wantSame: true},
		{name: "no type", in: RawObject{"id": "https://me.example/o/5"}, wantErr: true},
		{name: "wrap fails", in: RawObject{"type": "Note"}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := WrapObjectIfNeeded(tt.in)
			if (err != nil) != tt.wantErr {
				t.Fatalf("want: WrapObjectIfNeeded(%v) returns an error: %v; got: %v", tt.in, tt.wantErr, err)
			}
			if tt.wantErr {
				return
			}
			if got["type"] != tt.wantType {
				t.Errorf("want: WrapObjectIfNeeded(%v) returns the type %q; got: %q", tt.in, tt.wantType, got["type"])
			}
			if tt.wantSame {
				if diff := cmp.Diff(tt.in, got); diff != "" {
					t.Errorf("WrapObjectIfNeeded(%v) returned diff (-want,+got):\n%s", tt.in, diff)
				}
			}
		})
	}
}

func TestUnwrapActivity(t *testing.T) {
	setLocalActorID(t)
	note := RawObject{
		"id": "https://me.example/o/1", "type": "Note", "published": "p",
		"attributedTo": localActorID, "to": []any{ASPublic},
	}
	wrapped, err := WrapObject(note)
	if err != nil {
		t.Fatalf("want: WrapObject(%v) returns no error; got: %v", note, err)
	}

	tests := []struct {
		name    string
		in      RawObject
		want    RawObject
		wantErr bool
	}{
		{"round trip of WrapObject", wrapped, note, false},
		{
			name: "update with object as map",
			in: RawObject{
				"type": "Update", "actor": "https://a.example/u",
				"object": map[string]any{"id": "https://a.example/1", "attributedTo": "https://a.example/u"},
			},
			want: RawObject{"id": "https://a.example/1", "attributedTo": "https://a.example/u"},
		},
		{
			name: "other type is unchanged",
			in:   RawObject{"type": "Follow", "actor": "https://a.example/u", "object": "https://b.example/u"},
			want: RawObject{"type": "Follow", "actor": "https://a.example/u", "object": "https://b.example/u"},
		},
		{
			name:    "actors differ",
			in:      RawObject{"type": "Create", "actor": "https://a.example/u", "object": RawObject{"attributedTo": "https://evil.example/u"}},
			wantErr: true,
		},
		{name: "no type", in: RawObject{"actor": "https://a.example/u"}, wantErr: true},
		{name: "object is an ID", in: RawObject{"type": "Create", "actor": "https://a.example/u", "object": "https://a.example/1"}, wantErr: true},
		{name: "object has no actor", in: RawObject{"type": "Create", "actor": "https://a.example/u", "object": RawObject{}}, wantErr: true},
		{name: "activity has no actor", in: RawObject{"type": "Create", "object": RawObject{"attributedTo": "https://a.example/u"}}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := UnwrapActivity(tt.in)
			if (err != nil) != tt.wantErr {
				t.Fatalf("want: UnwrapActivity(%v) returns an error: %v; got: %v", tt.in, tt.wantErr, err)
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("UnwrapActivity(%v) returned diff (-want,+got):\n%s", tt.in, diff)
			}
		})
	}
}

// fetchErrorKind names the most specific fetch error type that err matches, in the order of
// the subtypes before FetchError.
func fetchErrorKind(err error) string {
	var gone *ObjectIsGoneError
	var notFound *ObjectNotFoundError
	var unavailable *ObjectUnavailableError
	var notObject *NotAnObjectError
	var fetchErr *FetchError
	switch {
	case err == nil:
		return "none"
	case errors.As(err, &gone):
		return "ObjectIsGoneError"
	case errors.As(err, &notFound):
		return "ObjectNotFoundError"
	case errors.As(err, &unavailable):
		return "ObjectUnavailableError"
	case errors.As(err, &notObject):
		return "NotAnObjectError"
	case errors.As(err, &fetchErr):
		return "FetchError"
	default:
		return "other"
	}
}

func TestFetch(t *testing.T) {
	tests := []struct {
		path     string
		resp     testserver.Response
		wantKind string
		want     RawObject
	}{
		{"/object", testserver.Response{Body: `{"id": "https://a.example/1", "type": "Note", "content": "hi"}`}, "none", RawObject{"id": "https://a.example/1", "type": "Note", "content": "hi"}},
		{"/created", testserver.Response{Status: http.StatusCreated, Body: `{"id": "https://a.example/2"}`}, "none", RawObject{"id": "https://a.example/2"}},
		{"/gone", testserver.Response{Status: http.StatusGone, Body: "gone"}, "ObjectIsGoneError", nil},
		{"/missing", testserver.Response{Status: http.StatusNotFound, Body: "missing"}, "ObjectNotFoundError", nil},
		{"/unauth", testserver.Response{Status: http.StatusUnauthorized, Body: "unauth"}, "ObjectUnavailableError", nil},
		{"/forbidden", testserver.Response{Status: http.StatusForbidden, Body: "forbidden"}, "ObjectUnavailableError", nil},
		{"/broken", testserver.Response{Status: http.StatusInternalServerError, Body: "broken"}, "FetchError", nil},
		{"/list", testserver.Response{Body: `[1, 2]`}, "NotAnObjectError", nil},
		{"/string", testserver.Response{Body: `"text"`}, "NotAnObjectError", nil},
		{"/null", testserver.Response{Body: `null`}, "NotAnObjectError", nil},
		{"/html", testserver.Response{Body: `<html></html>`}, "NotAnObjectError", nil},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			srv := testserver.New(t, map[string]testserver.Response{tt.path: tt.resp})
			got, err := Fetch(context.Background(), srv.URL(tt.path), nil, true)
			if kind := fetchErrorKind(err); kind != tt.wantKind {
				t.Fatalf("want: Fetch(%q) returns the error type %s; got: %s (%v)", tt.path, tt.wantKind, kind, err)
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("Fetch(%q) returned diff (-want,+got):\n%s", tt.path, diff)
			}
		})
	}
}

func TestFetchErrorsMatchFetchError(t *testing.T) {
	tests := []struct {
		path       string
		resp       testserver.Response
		wantStatus int
		wantText   string
	}{
		{"/gone", testserver.Response{Status: http.StatusGone}, http.StatusGone, ""},
		{"/missing", testserver.Response{Status: http.StatusNotFound}, http.StatusNotFound, ""},
		{"/forbidden", testserver.Response{Status: http.StatusForbidden}, http.StatusForbidden, ""},
		{"/broken", testserver.Response{Status: http.StatusBadGateway, Body: "oops"}, http.StatusBadGateway, "oops"},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			srv := testserver.New(t, map[string]testserver.Response{tt.path: tt.resp})
			rawURL := srv.URL(tt.path)
			_, err := Fetch(context.Background(), rawURL, nil, true)
			var fetchErr *FetchError
			if !errors.As(err, &fetchErr) {
				t.Fatalf("want: Fetch(%q) returns an error that matches *FetchError; got: %v", tt.path, err)
			}
			if fetchErr.URL != rawURL {
				t.Errorf("want: FetchError.URL is %q; got: %q", rawURL, fetchErr.URL)
			}
			if fetchErr.Resp == nil || fetchErr.Resp.StatusCode != tt.wantStatus {
				t.Fatalf("want: FetchError.Resp has the status %d; got: %v", tt.wantStatus, fetchErr.Resp)
			}
			if diff := cmp.Diff(tt.wantText, fetchErr.Resp.Text()); diff != "" {
				t.Errorf("FetchError.Resp.Text() returned diff (-want,+got):\n%s", diff)
			}
		})
	}
}

func TestFetchParams(t *testing.T) {
	tests := []struct {
		name   string
		params map[string]any
		want   string
	}{
		{"nil params", nil, "/page"},
		{"empty params", map[string]any{}, "/page"},
		{"one param", map[string]any{"page": true}, "/page?page=true"},
		{"number and string", map[string]any{"min_id": "abc", "limit": 20}, "/page?limit=20&min_id=abc"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := testserver.New(t, map[string]testserver.Response{
				"/page": {Body: `{"type": "OrderedCollectionPage"}`},
			})
			if _, err := Fetch(context.Background(), srv.URL("/page"), tt.params, true); err != nil {
				t.Fatalf("want: Fetch(%q, %v) returns no error; got: %v", "/page", tt.params, err)
			}
			if diff := cmp.Diff([]string{tt.want}, srv.Requests()); diff != "" {
				t.Errorf("Fetch(%q, %v) sent requests with diff (-want,+got):\n%s", "/page", tt.params, diff)
			}
		})
	}
}

func TestFetchRefusesInvalidURL(t *testing.T) {
	_, err := Fetch(context.Background(), "ftp://a.example/object", nil, true)
	if err == nil {
		t.Fatalf("want: Fetch(%q) returns an error; got: nil", "ftp://a.example/object")
	}
	if kind := fetchErrorKind(err); kind != "other" {
		t.Errorf("want: Fetch(%q) returns an error that is no fetch error; got: %s", "ftp://a.example/object", kind)
	}
}

func TestParseCollection(t *testing.T) {
	tests := []struct {
		name    string
		payload RawObject
		level   int
		limit   int
		want    []any
		wantErr bool
	}{
		{
			name:    "OrderedCollection with orderedItems",
			payload: RawObject{"type": "OrderedCollection", "orderedItems": []any{"a", "b"}},
			want:    []any{"a", "b"},
		},
		{
			name:    "Collection with items",
			payload: RawObject{"type": "Collection", "items": []any{"a", map[string]any{"id": "b"}}},
			want:    []any{"a", map[string]any{"id": "b"}},
		},
		{
			name:    "orderedItems wins over items",
			payload: RawObject{"type": "OrderedCollection", "orderedItems": []any{"a"}, "items": []any{"b"}},
			want:    []any{"a"},
		},
		{
			name:    "empty orderedItems",
			payload: RawObject{"type": "OrderedCollection", "orderedItems": []any{}},
			want:    []any{},
		},
		{
			name:    "collection without items or pages",
			payload: RawObject{"type": "OrderedCollection", "totalItems": 3.0},
			want:    nil,
		},
		{
			name: "first page inline",
			payload: RawObject{"type": "OrderedCollection", "first": map[string]any{
				"type": "OrderedCollectionPage", "orderedItems": []any{"a", "b"}, "items": []any{"c"},
			}},
			want: []any{"a", "b", "c"},
		},
		{
			name: "first page as RawObject",
			payload: RawObject{"type": "OrderedCollection", "first": RawObject{
				"type": "OrderedCollectionPage", "orderedItems": []any{"a"},
			}},
			want: []any{"a"},
		},
		{
			name:    "page at a deeper level",
			payload: RawObject{"type": "OrderedCollectionPage", "orderedItems": []any{"a", "b"}},
			level:   1,
			want:    []any{"a", "b"},
		},
		{
			name:    "CollectionPage with items",
			payload: RawObject{"type": "CollectionPage", "items": []any{"a"}},
			level:   2,
			want:    []any{"a"},
		},
		{
			name:    "page reaches the limit and does not fetch next",
			payload: RawObject{"type": "OrderedCollectionPage", "orderedItems": []any{"a", "b", "c"}, "next": "https://a.example/next"},
			level:   1,
			limit:   2,
			want:    []any{"a", "b", "c"},
		},
		{
			name:    "recursion limit",
			payload: RawObject{"type": "OrderedCollectionPage", "orderedItems": []any{"a"}},
			level:   4,
			wantErr: true,
		},
		{name: "no payload", payload: nil, wantErr: true},
		{name: "empty payload", payload: RawObject{}, wantErr: true},
		{name: "no type", payload: RawObject{"orderedItems": []any{"a"}}, wantErr: true},
		{name: "empty type", payload: RawObject{"type": ""}, wantErr: true},
		{name: "type is not a string", payload: RawObject{"type": []any{"OrderedCollection"}, "orderedItems": []any{"a"}}, wantErr: true},
		{name: "unexpected type at level 0", payload: RawObject{"type": "OrderedCollectionPage", "orderedItems": []any{"a"}}, wantErr: true},
		{name: "unexpected type at a deeper level", payload: RawObject{"type": "Note"}, level: 1, wantErr: true},
		{name: "orderedItems is not a list", payload: RawObject{"type": "OrderedCollection", "orderedItems": "a"}, wantErr: true},
		{name: "items is not a list", payload: RawObject{"type": "Collection", "items": "a"}, wantErr: true},
		{name: "first is not a URL or an object", payload: RawObject{"type": "Collection", "first": 5.0}, wantErr: true},
		{
			name:    "orderedItems of first is not a list",
			payload: RawObject{"type": "Collection", "first": RawObject{"orderedItems": "a"}},
			wantErr: true,
		},
		{
			name:    "next of first is not a URL",
			payload: RawObject{"type": "Collection", "first": RawObject{"next": 5.0}},
			wantErr: true,
		},
		{
			name:    "next of a page is not a URL",
			payload: RawObject{"type": "OrderedCollectionPage", "orderedItems": []any{"a"}, "next": 5.0},
			level:   1,
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseCollection(context.Background(), "", tt.payload, tt.level, tt.limit)
			if (err != nil) != tt.wantErr {
				t.Fatalf("want: ParseCollection(%v) returns an error: %v; got: %v", tt.payload, tt.wantErr, err)
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("ParseCollection(%v) returned diff (-want,+got):\n%s", tt.payload, diff)
			}
		})
	}
}
