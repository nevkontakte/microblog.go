// Tests of app/redirect.py, translated in redirect.go.

package web_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/nevkontakte/microblog.go/internal/web"
)

// callRedirect calls Server.redirect with url, on an instance of adminInstance.
func callRedirect(t testing.TB, url string) (*httptest.ResponseRecorder, error) {
	t.Helper()
	adminInstance(t, nil)
	return adminGet(t, func(s *web.Server, w http.ResponseWriter, r *http.Request) error {
		return web.Redirect(s, w, r, url)
	}, "/admin/indieauth")
}

func TestRedirect(t *testing.T) {
	const url = "https://client.example/callback?state=abc"

	w, err := callRedirect(t, url)
	if err != nil {
		t.Fatalf("want: Server.redirect(%q) returns no error; got: %v", url, err)
	}

	if w.Code != http.StatusOK {
		t.Errorf("want: Server.redirect(%q) answers the status 200; got: %d", url, w.Code)
	}
	if diff := cmp.Diff("0;url="+url, w.Header().Get("Refresh")); diff != "" {
		t.Errorf("Server.redirect(%q) Refresh returned diff (-want,+got):\n%s", url, diff)
	}
	wantLink := `<a href="` + url + `">` + url + `</a>`
	if body := w.Body.String(); !strings.Contains(body, wantLink) {
		t.Errorf("want: the page of Server.redirect(%q) has %q; got: %q", url, wantLink, body)
	}
}
