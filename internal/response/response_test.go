package response_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/nevkontakte/microblog.go/internal/response"
)

func TestRedirect(t *testing.T) {
	// Where no comment says otherwise, the values come from Starlette 0.19.1:
	// RedirectResponse(url, status_code=302).raw_headers
	tests := []struct {
		url  string
		want string
	}{
		{"/admin/stream", "/admin/stream"},
		{"https://a.example/x y?q=1&r=a+b#f", "https://a.example/x%20y?q=1&r=a+b#f"},
		{"é~_.-|^`{}\"<>\\", "%C3%A9~_.-%7C%5E%60%7B%7D%22%3C%3E%5C"},
		// The URL does not parse, and it stays as it is.
		{"%2F%zz", "%2F%zz"},
		// Starlette writes "a%09b%0Ac".
		{"a\tb\nc", "a\tb\nc"},
		// Starlette writes "/a?q=x%20y".
		{"/a?q=x y", "/a?q=x y"},
		// Starlette writes "/a%2Fb(c)%20d".
		{"/a%2Fb(c) d", "/a/b%28c%29%20d"},
	}
	for _, tt := range tests {
		t.Run(tt.url, func(t *testing.T) {
			w := httptest.NewRecorder()
			response.Redirect(w, tt.url, http.StatusFound)

			want := http.Header{"Location": {tt.want}, "Content-Length": {"0"}}
			if diff := cmp.Diff(want, w.Header()); diff != "" {
				t.Errorf("response.Redirect(%q) wrote headers with diff (-want,+got):\n%s",
					tt.url, diff)
			}
			if w.Code != http.StatusFound || w.Body.Len() != 0 {
				t.Errorf("want: response.Redirect(%q) writes 302 and no body; got: %d and %q",
					tt.url, w.Code, w.Body.String())
			}
		})
	}
}

func TestSetCookie(t *testing.T) {
	// The value comes from Starlette 0.19.1: Response().set_cookie("session", value).
	w := httptest.NewRecorder()
	if err := response.SetCookie(w, "session", "eyJpc19sb2dnZWRfaW4iOnRydWV9.Y7.abc-_"); err != nil {
		t.Fatalf("want: response.SetCookie returns no error; got: %v", err)
	}
	want := []string{"session=eyJpc19sb2dnZWRfaW4iOnRydWV9.Y7.abc-_; Path=/; SameSite=lax"}
	if diff := cmp.Diff(want, w.Header().Values("Set-Cookie")); diff != "" {
		t.Errorf("response.SetCookie wrote Set-Cookie with diff (-want,+got):\n%s", diff)
	}
}

func TestSetCookieRefusesAValueThatNeedsQuotes(t *testing.T) {
	// Python's http.cookies writes session="a b" for this value.
	w := httptest.NewRecorder()
	if err := response.SetCookie(w, "session", "a b"); err == nil {
		t.Errorf("want: response.SetCookie(%q) returns an error; got: nil", "a b")
	}
	if got := w.Header().Values("Set-Cookie"); len(got) != 0 {
		t.Errorf("want: response.SetCookie(%q) adds no header; got: %q", "a b", got)
	}
}
