package testserver_test

import (
	"io"
	"net/http"
	"testing"

	"github.com/google/go-cmp/cmp"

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
