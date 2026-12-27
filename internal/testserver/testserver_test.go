package testserver_test

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/nevkontakte/microblog.go/internal/httpclient"
	"github.com/nevkontakte/microblog.go/internal/testserver"
)

func TestServer(t *testing.T) {
	srv := testserver.New(t, map[string]testserver.Response{
		"/page":     {Header: http.Header{"Link": {"<http://HOST/wm>; rel=webmention"}}, Body: "at HOST"},
		"/case":     {Header: http.Header{"LinK": {"<http://HOST/wm>; rel=webmention"}}},
		"/redirect": {Status: http.StatusFound, Header: http.Header{"Location": {"/page"}}},
	})

	tests := []struct {
		path       string
		wantStatus int
		wantLink   string
		wantBody   string
	}{
		{"/page?a=1", http.StatusOK, "<http://" + srv.Host + "/wm>; rel=webmention", "at " + srv.Host},
		{"/redirect", http.StatusOK, "<http://" + srv.Host + "/wm>; rel=webmention", "at " + srv.Host},
		// The client reads a header name in any case.
		{"/case", http.StatusOK, "<http://" + srv.Host + "/wm>; rel=webmention", ""},
		{"/other", http.StatusNotFound, "", "404 page not found\n"},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			resp, err := http.Get(srv.URL(tt.path))
			if err != nil {
				t.Fatalf("want: GET %s returns no error; got: %v", tt.path, err)
			}
			defer resp.Body.Close()
			body, err := io.ReadAll(resp.Body)
			if err != nil {
				t.Fatalf("want: the body of GET %s reads; got: %v", tt.path, err)
			}
			if resp.StatusCode != tt.wantStatus {
				t.Errorf("want: GET %s returns status %d; got: %d", tt.path, tt.wantStatus, resp.StatusCode)
			}
			if got := resp.Header.Get("Link"); got != tt.wantLink {
				t.Errorf("want: GET %s returns the Link header %q; got: %q", tt.path, tt.wantLink, got)
			}
			if got := string(body); got != tt.wantBody {
				t.Errorf("want: GET %s returns the body %q; got: %q", tt.path, tt.wantBody, got)
			}
		})
	}

	want := []string{"/page?a=1", "/redirect", "/page", "/case", "/other"}
	if diff := cmp.Diff(want, srv.Requests()); diff != "" {
		t.Errorf("Server.Requests() returned diff (-want,+got):\n%s", diff)
	}
}

func TestServerBodies(t *testing.T) {
	srv := testserver.New(t, nil)

	for _, body := range []string{"first", "", "third"} {
		resp, err := http.Post(srv.URL("/inbox"), "text/plain", strings.NewReader(body))
		if err != nil {
			t.Fatalf("want: POST /inbox with %q returns no error; got: %v", body, err)
		}
		defer resp.Body.Close()
	}

	want := []string{"first", "", "third"}
	if diff := cmp.Diff(want, srv.Bodies()); diff != "" {
		t.Errorf("Server.Bodies() returned diff (-want,+got):\n%s", diff)
	}
}

func TestProxy(t *testing.T) {
	proxy := testserver.NewProxy(t, map[string]testserver.Response{
		"remote.test/page":  {Body: "remote page"},
		"remote.test/abort": {Status: testserver.StatusAbort},
	})
	client := httpclient.NewClient(5*time.Second, 0, true, true)
	defer client.CloseIdleConnections()
	ctx := context.Background()

	// First, so that the connection is new: net/http sends a GET again when a connection
	// that it used before closes.
	if _, err := client.Get(ctx, "http://remote.test/abort", nil); err == nil {
		t.Errorf("want: Client.Get(http://remote.test/abort) returns an error; got: nil")
	}
	resp, err := client.Get(ctx, "http://remote.test/page", nil)
	if err != nil {
		t.Fatalf("want: Client.Get(http://remote.test/page) returns no error; got: %v", err)
	}
	if got := resp.Text(); got != "remote page" {
		t.Errorf("want: the proxy answers %q for http://remote.test/page; got: %q", "remote page", got)
	}
	resp, err = client.Get(ctx, "http://remote.test/other", nil)
	if err != nil {
		t.Fatalf("want: Client.Get(http://remote.test/other) returns no error; got: %v", err)
	}
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("want: the proxy answers 404 for an unknown URL; got: %d", resp.StatusCode)
	}
	if _, err := client.Get(ctx, "https://remote.test/page", nil); err == nil {
		t.Errorf("want: Client.Get(https://remote.test/page) returns an error; got: nil")
	}

	want := []string{
		"http://remote.test/abort", "http://remote.test/page", "http://remote.test/other",
	}
	if diff := cmp.Diff(want, proxy.Requests()); diff != "" {
		t.Errorf("Proxy.Requests() returned diff (-want,+got):\n%s", diff)
	}
}
