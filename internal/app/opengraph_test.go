// Tests of app/utils/opengraph.py, translated in opengraph.go.

package app

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/nevkontakte/microblog.go/internal/database/testdb"
	"github.com/nevkontakte/microblog.go/internal/httpclient"
	"github.com/nevkontakte/microblog.go/internal/testserver"
)

// ogPage returns an HTML page with the title and the content of its head.
func ogPage(title, head string) string {
	return "<!DOCTYPE html><html><head><title>" + title + "</title>" + head + "</head><body></body></html>"
}

// ogTag returns a meta tag of an Open Graph property.
func ogTag(property, content string) string {
	return `<meta property="og:` + property + `" content="` + content + `">`
}

// In debug mode, CheckURL refuses only the URLs that are not http or https.
func TestScrapOGMeta(t *testing.T) {
	// The debug mode of testserver keeps CheckURL from a DNS lookup.
	testserver.NewProxy(t, nil)
	const page = "https://blog.test/posts/1"
	image, description := "https://blog.test/img/a.png", "About it"
	plain := &OpenGraphMeta{URL: page, Title: "T", SiteName: "blog.test"}
	tests := []struct {
		name, rawURL, html string
		want               *OpenGraphMeta
		wantErr            bool
	}{
		{
			"all the properties",
			page,
			ogPage("T", ogTag("url", "https://blog.test/canonical")+ogTag("title", "OG title")+
				ogTag("image", "/img/a.png")+ogTag("description", description)+
				ogTag("site_name", "The Blog")),
			&OpenGraphMeta{
				URL: "https://blog.test/canonical", Title: "OG title", Image: &image,
				Description: &description, SiteName: "The Blog",
			},
			false,
		},
		{
			// str.strip of Python also removes a no-break space.
			"no properties", "https://BLOG.test/posts/1", ogPage("\u00a0 T \n", ""),
			&OpenGraphMeta{URL: "https://BLOG.test/posts/1", Title: "T", SiteName: "blog.test"},
			false,
		},
		{"empty property", page, ogPage("T", ogTag("title", "")), plain, false},
		{
			"property in the body", page,
			"<html><head><title>T</title></head><body>" + ogTag("title", "No") + "</body></html>",
			plain, false,
		},
		{
			"refused URLs", page,
			ogPage("T", ogTag("url", "ftp://blog.test/a")+ogTag("image", "ftp://blog.test/a.png")),
			plain, false,
		},
		{
			"URLs that do not parse", page,
			ogPage("T", ogTag("url", "http://[::1")+ogTag("image", "http://[::1")),
			plain, false,
		},
		{"no title", page, "<html><head></head></html>", nil, true},
		{"no host and no site name", "/posts/1", ogPage("T", ""), nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ScrapOGMeta(context.Background(), tt.rawURL, tt.html)
			if (err != nil) != tt.wantErr {
				t.Fatalf("want: ScrapOGMeta(%q) returns an error: %v; got: %v", tt.rawURL, tt.wantErr, err)
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("ScrapOGMeta(%q) returned diff (-want,+got):\n%s", tt.rawURL, diff)
			}
		})
	}
}

// htmlResponse returns the response of an HTML page.
func htmlResponse(body string) testserver.Response {
	return testserver.Response{
		Header: http.Header{"Content-Type": {"text/html; charset=utf-8"}},
		Body:   body,
	}
}

func TestOGMetaFromURL(t *testing.T) {
	tests := []struct {
		name       string
		response   testserver.Response
		wantTitle  string // "" means no data.
		wantStatus int    // The status of an *httpclient.ClientError, or 0 for no error.
	}{
		{"HTML page", htmlResponse(ogPage("T", "")), "T", 0},
		{"not HTML", testserver.Response{
			Header: http.Header{"Content-Type": {"text/plain"}}, Body: ogPage("T", ""),
		}, "", 0},
		{"page that the scrape refuses", htmlResponse("<p>no title</p>"), "", 0},
		{"error status", testserver.Response{Status: http.StatusNotFound}, "", http.StatusNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := testserver.New(t, map[string]testserver.Response{"/page": tt.response})

			got, err := ogMetaFromURL(context.Background(), srv.URL("/page"))

			var clientErr *httpclient.ClientError
			switch {
			case tt.wantStatus == 0 && err != nil:
				t.Fatalf("want: ogMetaFromURL() returns no error; got: %v", err)
			case tt.wantStatus != 0 && (!errors.As(err, &clientErr) || clientErr.Response.StatusCode != tt.wantStatus):
				t.Fatalf("want: ogMetaFromURL() returns a ClientError of status %d; got: %v",
					tt.wantStatus, err)
			}
			var want *OpenGraphMeta
			if tt.wantTitle != "" {
				want = &OpenGraphMeta{URL: srv.URL("/page"), Title: tt.wantTitle, SiteName: "127.0.0.1"}
			}
			if diff := cmp.Diff(want, got); diff != "" {
				t.Errorf("ogMetaFromURL() returned diff (-want,+got):\n%s", diff)
			}
		})
	}
}

// linkingNote returns a note of the remote actor with the content and the tags.
func linkingNote(t testing.TB, content string, tags ...any) *RemoteObject {
	t.Helper()
	object := RawObject{
		"type": "Note", "id": "https://remote.test/notes/1", "attributedTo": remoteActorID,
		"content": content, "tag": tags,
	}
	note, err := NewRemoteObject(object, remoteActor(t, remoteActorObject(nil), remoteActorHandle))
	if err != nil {
		t.Fatalf("want: NewRemoteObject() returns no error; got: %v", err)
	}
	return note
}

// link returns the HTML of a link to target.
func link(target string) string {
	return `<a href="` + target + `">x</a>`
}

func TestExternalURLs(t *testing.T) {
	setHTTPSig(t)
	setLocalActor(t)
	testdb.Open(t)
	// Debug mode, and a 404 for the actor that is not saved.
	testserver.NewProxy(t, nil)
	s := newTestSession(t)
	const bobID = "https://remote.test/users/bob"
	const missingID = "http://gone.test/users/carol"
	insertAndCommit(t, s, savedActor(t, remoteActorObject(RawObject{
		"id": bobID, "url": "https://other.test/@bob",
	}), 0))
	mentionOf := func(href string) map[string]any {
		return map[string]any{"type": "Mention", "href": href}
	}

	note := linkingNote(t,
		link("https://other.test/page")+link("http://other.test/doc.html")+
			link("https://REMOTE.test/same-host")+link("https://other.test/a.png")+
			link("/relative")+link("ftp://other.test/file")+link("http://[::1")+"<a>no href</a>"+
			link("https://tags.test/t/x")+link(localActorID)+
			link("https://other.test/@bob")+link(bobID)+link(missingID),
		map[string]any{"type": "Hashtag", "href": "https://tags.test/t/x"},
		mentionOf(localActorID), mentionOf(bobID), mentionOf(missingID))

	got, err := ExternalURLs(context.Background(), s, note)
	if err != nil {
		t.Fatalf("want: ExternalURLs() returns no error; got: %v", err)
	}
	want := map[string]struct{}{"https://other.test/page": {}, "http://other.test/doc.html": {}}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("ExternalURLs() returned diff (-want,+got):\n%s", diff)
	}
}

func TestExternalURLsRefusesAMentionWithoutHref(t *testing.T) {
	note := linkingNote(t, "", map[string]any{"type": "Mention"})

	if got, err := ExternalURLs(context.Background(), nil, note); err == nil {
		t.Errorf("want: ExternalURLs() returns an error; got: %v", got)
	}
}

func TestOGMetaFromNote(t *testing.T) {
	srv := testserver.New(t, map[string]testserver.Response{
		"/a": htmlResponse(ogPage("A", "")),
		"/b": htmlResponse(ogPage("B", ogTag("description", "About B")+ogTag("image", "/b.png"))),
	})
	// The pages are linked in another order than the one of their URLs.
	note := linkingNote(t, link(srv.URL("/b"))+link(srv.URL("/missing"))+link(srv.URL("/a")))

	got, err := OGMetaFromNote(context.Background(), nil, note)
	if err != nil {
		t.Fatalf("want: OGMetaFromNote() returns no error; got: %v", err)
	}
	want := []map[string]any{
		{"url": srv.URL("/a"), "title": "A", "image": nil, "description": nil, "site_name": "127.0.0.1"},
		{
			"url": srv.URL("/b"), "title": "B", "image": srv.URL("/b.png"),
			"description": "About B", "site_name": "127.0.0.1",
		},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("OGMetaFromNote() returned diff (-want,+got):\n%s", diff)
	}
}

func TestOGMetaFromNoteWithoutLinks(t *testing.T) {
	got, err := OGMetaFromNote(context.Background(), nil, linkingNote(t, "<p>Hi</p>"))
	if err != nil {
		t.Fatalf("want: OGMetaFromNote() returns no error; got: %v", err)
	}
	if diff := cmp.Diff([]map[string]any{}, got); diff != "" {
		t.Errorf("OGMetaFromNote() returned diff (-want,+got):\n%s", diff)
	}
}
