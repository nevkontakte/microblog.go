package webfinger_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/nevkontakte/microblog.go/internal/config"
	"github.com/nevkontakte/microblog.go/internal/httpclient"
	"github.com/nevkontakte/microblog.go/internal/webfinger"
)

// response is the answer of the test server for one path.
type response struct {
	status int
	body   string
}

// server is a plain HTTP server that answers each path with its entry in responses, and
// with 404 for any other path. It records the path and the query of each request.
type server struct {
	host string

	mu       sync.Mutex
	requests []string
}

func newServer(t *testing.T, responses map[string]response) *server {
	t.Helper()
	// urlcheck.CheckURL refuses the loopback address of the server, except in debug mode.
	config.Debug = true
	t.Cleanup(func() { config.Debug = false })

	s := &server{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.requests = append(s.requests, r.URL.RequestURI())
		s.mu.Unlock()
		resp, ok := responses[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(resp.status)
		w.Write([]byte(strings.ReplaceAll(resp.body, "HOST", s.host)))
	}))
	t.Cleanup(srv.Close)
	s.host = strings.TrimPrefix(srv.URL, "http://")
	return s
}

// seen gives the requests that the server got. The https requests fail at the TLS
// handshake, so the server never sees them.
func (s *server) seen() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.requests...)
}

const aliceDocument = `{
	"subject": "acct:alice@HOST",
	"links": [
		{"rel": "http://webfinger.net/rel/profile-page", "type": "text/html", "href": "http://HOST/@alice"},
		{"rel": "self", "type": "application/activity+json", "href": "http://HOST/users/alice"},
		{"rel": "http://ostatus.org/schema/1.0/subscribe", "template": "http://HOST/authorize?uri={uri}"}
	]
}`

func TestGetActorURL(t *testing.T) {
	tests := []struct {
		name string
		// resource has HOST in place of the host of the server.
		resource string
	}{
		{"handle with a leading @", "@alice@HOST"},
		{"handle", "alice@HOST"},
		{"acct URI", "acct:alice@HOST"},
		{"spaces around the handle", "  @alice@HOST\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := newServer(t, map[string]response{"/.well-known/webfinger": {200, aliceDocument}})
			resource := strings.ReplaceAll(tt.resource, "HOST", srv.host)

			got, err := webfinger.GetActorURL(context.Background(), resource)
			if err != nil {
				t.Fatalf("want: GetActorURL(%q) returns no error; got: %v", resource, err)
			}
			if want := "http://" + srv.host + "/users/alice"; got != want {
				t.Errorf("want: GetActorURL(%q) returns %q; got: %q", resource, want, got)
			}
			wantRequests := []string{"/.well-known/webfinger?resource=acct%3Aalice%40" + strings.ReplaceAll(srv.host, ":", "%3A")}
			if diff := cmp.Diff(wantRequests, srv.seen()); diff != "" {
				t.Errorf("GetActorURL(%q) sent requests with diff (-want,+got):\n%s", resource, diff)
			}
		})
	}
}

func TestGetRemoteFollowTemplate(t *testing.T) {
	srv := newServer(t, map[string]response{"/.well-known/webfinger": {200, aliceDocument}})
	resource := "@alice@" + srv.host

	got, err := webfinger.GetRemoteFollowTemplate(context.Background(), resource)
	if err != nil {
		t.Fatalf("want: GetRemoteFollowTemplate(%q) returns no error; got: %v", resource, err)
	}
	if want := "http://" + srv.host + "/authorize?uri={uri}"; got != want {
		t.Errorf("want: GetRemoteFollowTemplate(%q) returns %q; got: %q", resource, want, got)
	}
}

func TestGetActorURLWithoutResult(t *testing.T) {
	tests := []struct {
		name      string
		responses map[string]response
	}{
		{"no WebFinger and no host-meta", nil},
		{"410 Gone", map[string]response{"/.well-known/webfinger": {410, ""}}},
		{"403 Forbidden", map[string]response{"/.well-known/webfinger": {403, ""}}},
		{"document without links", map[string]response{"/.well-known/webfinger": {200, `{"subject": "acct:alice@HOST"}`}}},
		{"null document", map[string]response{"/.well-known/webfinger": {200, `null`}}},
		{"no self link", map[string]response{"/.well-known/webfinger": {200, `{"links": [{"rel": "self", "type": "text/html", "href": "http://HOST/@alice"}]}`}}},
		{"host-meta without an lrdd link", map[string]response{"/.well-known/host-meta": {200, `<?xml version="1.0"?>
<XRD xmlns="http://docs.oasis-open.org/ns/xri/xrd-1.0"><Link rel="other" template="http://HOST/x?resource={uri}"/></XRD>`}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := newServer(t, tt.responses)
			resource := "@alice@" + srv.host

			got, err := webfinger.GetActorURL(context.Background(), resource)
			if err != nil {
				t.Fatalf("want: GetActorURL(%q) returns no error; got: %v", resource, err)
			}
			if got != "" {
				t.Errorf("want: GetActorURL(%q) returns \"\"; got: %q", resource, got)
			}
		})
	}
}

func TestWebfingerViaHostMeta(t *testing.T) {
	srv := newServer(t, map[string]response{
		"/.well-known/host-meta": {200, `<?xml version="1.0" encoding="UTF-8"?>
<XRD xmlns="http://docs.oasis-open.org/ns/xri/xrd-1.0">
  <Link rel="lrdd" template="http://HOST/finger?resource={uri}"/>
</XRD>`},
		"/finger": {200, aliceDocument},
	})
	resource := "@alice@" + srv.host

	got, err := webfinger.GetActorURL(context.Background(), resource)
	if err != nil {
		t.Fatalf("want: GetActorURL(%q) returns no error; got: %v", resource, err)
	}
	if want := "http://" + srv.host + "/users/alice"; got != want {
		t.Errorf("want: GetActorURL(%q) returns %q; got: %q", resource, want, got)
	}
	// The resource of the request replaces the "{uri}" placeholder of the template, as httpx
	// replaces a parameter of the URL that params also has.
	host := strings.ReplaceAll(srv.host, ":", "%3A")
	wantRequests := []string{
		"/.well-known/webfinger?resource=acct%3Aalice%40" + host,
		"/.well-known/host-meta",
		"/finger?resource=acct%3Aalice%40" + host,
	}
	if diff := cmp.Diff(wantRequests, srv.seen()); diff != "" {
		t.Errorf("GetActorURL(%q) sent requests with diff (-want,+got):\n%s", resource, diff)
	}
}

func TestTemplateFromHostMeta(t *testing.T) {
	tests := []struct {
		name, declaration string
	}{
		{"UTF-8", `<?xml version="1.0" encoding="UTF-8"?>`},
		// Python's ET.fromstring(resp.text) ignores the declared encoding of a str.
		{"another declared encoding", `<?xml version="1.0" encoding="ISO-8859-1"?>`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := newServer(t, map[string]response{"/.well-known/host-meta": {200, tt.declaration + `
<XRD xmlns="http://docs.oasis-open.org/ns/xri/xrd-1.0">
  <Link rel="other" template="http://HOST/other?resource={uri}"/>
  <Link rel="lrdd" template="http://HOST/finger?resource={uri}"/>
  <Link rel="lrdd" template="http://HOST/second?resource={uri}"/>
</XRD>`}})

			got, err := webfinger.TemplateFromHostMeta(context.Background(), srv.host)
			if err != nil {
				t.Fatalf("want: TemplateFromHostMeta(%q) returns no error; got: %v", srv.host, err)
			}
			if want := "http://" + srv.host + "/finger?resource={uri}"; got != want {
				t.Errorf("want: TemplateFromHostMeta(%q) returns %q; got: %q", srv.host, want, got)
			}
		})
	}
}

func TestWebfingerURLResource(t *testing.T) {
	srv := newServer(t, map[string]response{"/.well-known/webfinger": {200, aliceDocument}})
	resource := "http://" + srv.host + "/users/alice"

	got, err := webfinger.Webfinger(context.Background(), resource)
	if err != nil {
		t.Fatalf("want: Webfinger(%q) returns no error; got: %v", resource, err)
	}
	want := &webfinger.Resource{Links: webfinger.Links{
		{Rel: "http://webfinger.net/rel/profile-page", Type: "text/html", Href: "http://" + srv.host + "/@alice"},
		{Rel: "self", Type: "application/activity+json", Href: "http://" + srv.host + "/users/alice"},
		{Rel: "http://ostatus.org/schema/1.0/subscribe", Template: "http://" + srv.host + "/authorize?uri={uri}"},
	}}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Webfinger(%q) returned diff (-want,+got):\n%s", resource, diff)
	}
	wantRequests := []string{"/.well-known/webfinger?resource=http%3A%2F%2F" + strings.ReplaceAll(srv.host, ":", "%3A") + "%2Fusers%2Falice"}
	if diff := cmp.Diff(wantRequests, srv.seen()); diff != "" {
		t.Errorf("Webfinger(%q) sent requests with diff (-want,+got):\n%s", resource, diff)
	}
}

func TestResourceLookups(t *testing.T) {
	const subscribe = "http://ostatus.org/schema/1.0/subscribe"
	tests := []struct {
		name         string
		links        webfinger.Links
		wantActor    string
		wantTemplate string
	}{
		{"no links", nil, "", ""},
		{
			"first match wins",
			webfinger.Links{
				{Rel: "self", Type: "application/activity+json", Href: "https://a/1"},
				{Rel: "self", Type: "application/activity+json", Href: "https://a/2"},
				{Rel: subscribe, Template: "https://a/t1?uri={uri}"},
				{Rel: subscribe, Template: "https://a/t2?uri={uri}"},
			},
			"https://a/1",
			"https://a/t1?uri={uri}",
		},
		{
			"self link of another type",
			webfinger.Links{
				{Rel: "self", Type: "text/html", Href: "https://a/html"},
				{Rel: "self", Type: "application/activity+json", Href: "https://a/ap"},
			},
			"https://a/ap",
			"",
		},
		{
			"subscribe link of any type",
			webfinger.Links{{Rel: subscribe, Type: "text/html", Template: "https://a/t?uri={uri}"}},
			"",
			"https://a/t?uri={uri}",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := &webfinger.Resource{Links: tt.links}
			if got := r.ActorURL(); got != tt.wantActor {
				t.Errorf("want: Resource.ActorURL() returns %q; got: %q", tt.wantActor, got)
			}
			if got := r.RemoteFollowTemplate(); got != tt.wantTemplate {
				t.Errorf("want: Resource.RemoteFollowTemplate() returns %q; got: %q", tt.wantTemplate, got)
			}
		})
	}
}

func TestWebfingerErrors(t *testing.T) {
	tests := []struct {
		name      string
		resource  string
		responses map[string]response
		// clientErr is true when the error must be an *httpclient.ClientError.
		clientErr bool
	}{
		{"no host in the resource", "alice", nil, false},
		{"server error", "alice@HOST", map[string]response{"/.well-known/webfinger": {500, ""}}, true},
		{"document that is not JSON", "alice@HOST", map[string]response{"/.well-known/webfinger": {200, "<html>"}}, false},
		{"href that is not a string", "alice@HOST", map[string]response{"/.well-known/webfinger": {200, `{"links": [{"rel": "self", "href": 1}]}`}}, false},
		{"links that is not a list", "alice@HOST", map[string]response{"/.well-known/webfinger": {200, `{"links": "none"}`}}, false},
		{"host-meta that is not XML", "alice@HOST", map[string]response{"/.well-known/host-meta": {200, "{}"}}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := newServer(t, tt.responses)
			resource := strings.ReplaceAll(tt.resource, "HOST", srv.host)

			doc, err := webfinger.Webfinger(context.Background(), resource)
			if err == nil {
				t.Fatalf("want: Webfinger(%q) returns an error; got: %+v", resource, doc)
			}
			var clientErr *httpclient.ClientError
			if got := errors.As(err, &clientErr); got != tt.clientErr {
				t.Errorf("want: the error of Webfinger(%q) is a ClientError: %v; got: %v", resource, tt.clientErr, err)
			}
		})
	}
}
