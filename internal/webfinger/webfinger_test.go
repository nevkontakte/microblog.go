package webfinger_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/nevkontakte/microblog.go/internal/httpclient"
	"github.com/nevkontakte/microblog.go/internal/testserver"
	"github.com/nevkontakte/microblog.go/internal/webfinger"
)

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
			srv := testserver.New(t, map[string]testserver.Response{"/.well-known/webfinger": {Status: 200, Body: aliceDocument}})
			resource := strings.ReplaceAll(tt.resource, "HOST", srv.Host)

			got, err := webfinger.GetActorURL(context.Background(), resource)
			if err != nil {
				t.Fatalf("want: GetActorURL(%q) returns no error; got: %v", resource, err)
			}
			if want := "http://" + srv.Host + "/users/alice"; got != want {
				t.Errorf("want: GetActorURL(%q) returns %q; got: %q", resource, want, got)
			}
			wantRequests := []string{"/.well-known/webfinger?resource=acct%3Aalice%40" + strings.ReplaceAll(srv.Host, ":", "%3A")}
			if diff := cmp.Diff(wantRequests, srv.Requests()); diff != "" {
				t.Errorf("GetActorURL(%q) sent requests with diff (-want,+got):\n%s", resource, diff)
			}
		})
	}
}

func TestGetRemoteFollowTemplate(t *testing.T) {
	srv := testserver.New(t, map[string]testserver.Response{"/.well-known/webfinger": {Status: 200, Body: aliceDocument}})
	resource := "@alice@" + srv.Host

	got, err := webfinger.GetRemoteFollowTemplate(context.Background(), resource)
	if err != nil {
		t.Fatalf("want: GetRemoteFollowTemplate(%q) returns no error; got: %v", resource, err)
	}
	if want := "http://" + srv.Host + "/authorize?uri={uri}"; got != want {
		t.Errorf("want: GetRemoteFollowTemplate(%q) returns %q; got: %q", resource, want, got)
	}
}

func TestGetActorURLWithoutResult(t *testing.T) {
	tests := []struct {
		name      string
		responses map[string]testserver.Response
	}{
		{"no WebFinger and no host-meta", nil},
		{"410 Gone", map[string]testserver.Response{"/.well-known/webfinger": {Status: 410, Body: ""}}},
		{"403 Forbidden", map[string]testserver.Response{"/.well-known/webfinger": {Status: 403, Body: ""}}},
		{"document without links", map[string]testserver.Response{"/.well-known/webfinger": {Status: 200, Body: `{"subject": "acct:alice@HOST"}`}}},
		{"null document", map[string]testserver.Response{"/.well-known/webfinger": {Status: 200, Body: `null`}}},
		{"no self link", map[string]testserver.Response{"/.well-known/webfinger": {Status: 200, Body: `{"links": [{"rel": "self", "type": "text/html", "href": "http://HOST/@alice"}]}`}}},
		{"host-meta without an lrdd link", map[string]testserver.Response{"/.well-known/host-meta": {Status: 200, Body: `<?xml version="1.0"?>
<XRD xmlns="http://docs.oasis-open.org/ns/xri/xrd-1.0"><Link rel="other" template="http://HOST/x?resource={uri}"/></XRD>`}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := testserver.New(t, tt.responses)
			resource := "@alice@" + srv.Host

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
	srv := testserver.New(t, map[string]testserver.Response{
		"/.well-known/host-meta": {Status: 200, Body: `<?xml version="1.0" encoding="UTF-8"?>
<XRD xmlns="http://docs.oasis-open.org/ns/xri/xrd-1.0">
  <Link rel="lrdd" template="http://HOST/finger?resource={uri}"/>
</XRD>`},
		"/finger": {Status: 200, Body: aliceDocument},
	})
	resource := "@alice@" + srv.Host

	got, err := webfinger.GetActorURL(context.Background(), resource)
	if err != nil {
		t.Fatalf("want: GetActorURL(%q) returns no error; got: %v", resource, err)
	}
	if want := "http://" + srv.Host + "/users/alice"; got != want {
		t.Errorf("want: GetActorURL(%q) returns %q; got: %q", resource, want, got)
	}
	// The resource of the request replaces the "{uri}" placeholder of the template, as httpx
	// replaces a parameter of the URL that params also has.
	host := strings.ReplaceAll(srv.Host, ":", "%3A")
	wantRequests := []string{
		"/.well-known/webfinger?resource=acct%3Aalice%40" + host,
		"/.well-known/host-meta",
		"/finger?resource=acct%3Aalice%40" + host,
	}
	if diff := cmp.Diff(wantRequests, srv.Requests()); diff != "" {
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
			srv := testserver.New(t, map[string]testserver.Response{"/.well-known/host-meta": {Status: 200, Body: tt.declaration + `
<XRD xmlns="http://docs.oasis-open.org/ns/xri/xrd-1.0">
  <Link rel="other" template="http://HOST/other?resource={uri}"/>
  <Link rel="lrdd" template="http://HOST/finger?resource={uri}"/>
  <Link rel="lrdd" template="http://HOST/second?resource={uri}"/>
</XRD>`}})

			got, err := webfinger.TemplateFromHostMeta(context.Background(), srv.Host)
			if err != nil {
				t.Fatalf("want: TemplateFromHostMeta(%q) returns no error; got: %v", srv.Host, err)
			}
			if want := "http://" + srv.Host + "/finger?resource={uri}"; got != want {
				t.Errorf("want: TemplateFromHostMeta(%q) returns %q; got: %q", srv.Host, want, got)
			}
		})
	}
}

func TestWebfingerURLResource(t *testing.T) {
	srv := testserver.New(t, map[string]testserver.Response{"/.well-known/webfinger": {Status: 200, Body: aliceDocument}})
	resource := "http://" + srv.Host + "/users/alice"

	got, err := webfinger.Webfinger(context.Background(), resource)
	if err != nil {
		t.Fatalf("want: Webfinger(%q) returns no error; got: %v", resource, err)
	}
	want := &webfinger.Resource{Links: webfinger.Links{
		{Rel: "http://webfinger.net/rel/profile-page", Type: "text/html", Href: "http://" + srv.Host + "/@alice"},
		{Rel: "self", Type: "application/activity+json", Href: "http://" + srv.Host + "/users/alice"},
		{Rel: "http://ostatus.org/schema/1.0/subscribe", Template: "http://" + srv.Host + "/authorize?uri={uri}"},
	}}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Webfinger(%q) returned diff (-want,+got):\n%s", resource, diff)
	}
	wantRequests := []string{"/.well-known/webfinger?resource=http%3A%2F%2F" + strings.ReplaceAll(srv.Host, ":", "%3A") + "%2Fusers%2Falice"}
	if diff := cmp.Diff(wantRequests, srv.Requests()); diff != "" {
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
		responses map[string]testserver.Response
		// clientErr is true when the error must be an *httpclient.ClientError.
		clientErr bool
	}{
		{"no host in the resource", "alice", nil, false},
		{"server error", "alice@HOST", map[string]testserver.Response{"/.well-known/webfinger": {Status: 500, Body: ""}}, true},
		{"document that is not JSON", "alice@HOST", map[string]testserver.Response{"/.well-known/webfinger": {Status: 200, Body: "<html>"}}, false},
		{"href that is not a string", "alice@HOST", map[string]testserver.Response{"/.well-known/webfinger": {Status: 200, Body: `{"links": [{"rel": "self", "href": 1}]}`}}, false},
		{"links that is not a list", "alice@HOST", map[string]testserver.Response{"/.well-known/webfinger": {Status: 200, Body: `{"links": "none"}`}}, false},
		{"host-meta that is not XML", "alice@HOST", map[string]testserver.Response{"/.well-known/host-meta": {Status: 200, Body: "{}"}}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := testserver.New(t, tt.responses)
			resource := strings.ReplaceAll(tt.resource, "HOST", srv.Host)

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
