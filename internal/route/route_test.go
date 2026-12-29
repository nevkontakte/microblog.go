package route

import (
	"crypto/tls"
	"net/http/httptest"
	"testing"

	"github.com/nevkontakte/microblog.go/internal/config"
)

func TestPath(t *testing.T) {
	tests := []struct {
		name      string
		route     Name
		params    []string
		notesPath string
		want      string
	}{
		{name: "no parameter", route: JSONFeed, want: "/feed.json"},
		{name: "prefix of the admin router", route: Logout, want: "/admin/logout"},
		{
			name:   "parameters",
			route:  ArticleBySlug,
			params: []string{"slug", "hello", "short_id", "abc"},
			want:   "/articles/abc/hello",
		},
		{
			name:   "a value is quoted",
			route:  TagByName,
			params: []string{"tag", "a b/é"},
			want:   "/t/a%20b%2F%C3%A9",
		},
		{name: "the default index", route: Index, notesPath: "/", want: "/"},
		{name: "a custom homepage moves the index", route: Index, notesPath: "/notes", want: "/notes"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.notesPath != "" {
				setNotesPath(t, tt.notesPath)
			}
			got := Path(tt.route, tt.params...)
			if got != tt.want {
				t.Errorf("want: route.Path(%q, %q) returns %q; got: %q", tt.route, tt.params, tt.want, got)
			}
		})
	}
}

func TestPathPanics(t *testing.T) {
	tests := []struct {
		name   string
		route  Name
		params []string
	}{
		{name: "unknown name", route: "no_such_route"},
		{name: "missing parameter", route: OutboxByPublicID},
		{name: "unknown parameter", route: JSONFeed, params: []string{"public_id", "abc"}},
		{name: "odd number of params", route: OutboxByPublicID, params: []string{"public_id"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Errorf("want: route.Path(%q, %q) panics; got: no panic", tt.route, tt.params)
				}
			}()
			Path(tt.route, tt.params...)
		})
	}
}

func TestURL(t *testing.T) {
	tests := []struct {
		name string
		host string
		tls  bool
		want string
	}{
		{name: "http", host: "example.com", want: "http://example.com/o/abc"},
		{name: "https with a port", host: "example.com:8443", tls: true, want: "https://example.com:8443/o/abc"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/", nil)
			r.Host = tt.host
			if tt.tls {
				r.TLS = &tls.ConnectionState{}
			}
			got := URL(r, OutboxByPublicID, "public_id", "abc")
			if got != tt.want {
				t.Errorf("want: route.URL(%s, %q) returns %q; got: %q", tt.host, OutboxByPublicID, tt.want, got)
			}
		})
	}
}

func TestRequestURL(t *testing.T) {
	const target = "https://example.com/t/caf%C3%A9?q=a%20b"

	got := RequestURL(httptest.NewRequest("GET", target, nil))

	if got != target {
		t.Errorf("want: route.RequestURL(%q) returns %q; got: %q", target, target, got)
	}
}

func TestRequestBaseURL(t *testing.T) {
	const target, want = "https://example.com:8443/o/abc?page=2", "https://example.com:8443/"

	got := RequestBaseURL(httptest.NewRequest("GET", target, nil))

	if got != want {
		t.Errorf("want: route.RequestBaseURL(%q) returns %q; got: %q", target, want, got)
	}
}

// setNotesPath sets the notes path of the navigation bar for the test, and restores it at
// the end of the test.
func setNotesPath(t testing.TB, path string) {
	t.Helper()
	saved := config.NavBar.NotesPath
	config.NavBar.NotesPath = path
	t.Cleanup(func() { config.NavBar.NotesPath = saved })
}
