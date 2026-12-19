package httpclient_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/unicode"
	"golang.org/x/text/encoding/unicode/utf32"

	"github.com/nevkontakte/microblog.go/internal/config"
	"github.com/nevkontakte/microblog.go/internal/httpclient"
)

func TestResponseText(t *testing.T) {
	// Probe: `ascii(httpx.Response(200, headers={"content-type": ct}, content=body).text)`,
	// with httpx 0.23.0.
	tests := []struct{ name, contentType, body, want string }{
		{"no charset, UTF-8", "", "café ☃", "café ☃"},
		{"utf-8", "text/plain; charset=utf-8", "café ☃", "café ☃"},
		// Go and Python give charset names other meanings (ADR 0038). This
		// case asserts the port's result, not Python's (Python gives "café").
		{"latin-1, unknown to Go", "text/plain; charset=latin-1", "caf\xe9", "caf\uFFFD"},
		{"iso-8859-1", "text/plain; charset=ISO-8859-1", "caf\xe9", "café"},
		// Go and Python give charset names other meanings (ADR 0038). This
		// case asserts the port's result, not Python's (Python gives U+0080).
		// Go reads the label as windows-1252, the WHATWG meaning.
		{"iso-8859-1, C1 control", "text/plain; charset=iso-8859-1", "a\x80b", "a€b"},
		{"quoted charset", `text/plain; charset="iso-8859-1"`, "caf\xe9", "café"},
		{"unknown charset falls back to UTF-8", "text/plain; charset=nonsense", "café ☃", "café ☃"},
		{"invalid UTF-8 without charset", "", "caf\xe9", "caf\uFFFD"},
		{"empty body", "text/plain; charset=latin-1", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp := &httpclient.Response{
				Header: http.Header{"Content-Type": {tt.contentType}},
				Body:   []byte(tt.body),
			}
			if got := resp.Text(); got != tt.want {
				t.Errorf("want: Response.Text() returns %q; got: %q", tt.want, got)
			}
		})
	}
}

func TestResponseJSON(t *testing.T) {
	// Probe: `httpx.Response(200, headers=..., content=body).json()`, with httpx 0.23.0.
	// In the table, `enc` encodes `body` (nil leaves the bytes as they are). Also probed:
	// UTF-32 with and without a BOM, in both byte orders, gives the same text, and invalid
	// UTF-8 without a charset raises `UnicodeDecodeError`.
	const body = `{"k": "café ☃"}`
	tests := []struct {
		name, contentType, body string
		enc                     encoding.Encoding
		want                    string
		wantErr                 bool
	}{
		{"UTF-8", "", body, nil, "café ☃", false},
		{"UTF-8 with a BOM", "", "\xef\xbb\xbf" + body, nil, "café ☃", false},
		{"UTF-16 with a BOM, no charset", "", body, unicode.UTF16(unicode.LittleEndian, unicode.UseBOM), "café ☃", false},
		{"UTF-16LE without a BOM, no charset", "", body, unicode.UTF16(unicode.LittleEndian, unicode.IgnoreBOM), "café ☃", false},
		{"UTF-16BE without a BOM, no charset", "", body, unicode.UTF16(unicode.BigEndian, unicode.IgnoreBOM), "café ☃", false},
		// Go and Python give charset names other meanings (ADR 0038). This
		// case asserts the port's result, not Python's (Python gives "café").
		{"latin-1 charset, unknown to Go", "application/json; charset=latin-1", `{"k": "café"}`, charmap.ISO8859_1, "caf\uFFFD", false},
		{"UTF-32 with a BOM, no charset", "", body, utf32.UTF32(utf32.LittleEndian, utf32.UseBOM), "café ☃", false},
		{"UTF-32 BE with a BOM, no charset", "", body, utf32.UTF32(utf32.BigEndian, utf32.UseBOM), "café ☃", false},
		{"UTF-32LE without a BOM, no charset", "", body, utf32.UTF32(utf32.LittleEndian, utf32.IgnoreBOM), "café ☃", false},
		{"UTF-32BE without a BOM, no charset", "", body, utf32.UTF32(utf32.BigEndian, utf32.IgnoreBOM), "café ☃", false},
		{"invalid UTF-8, no charset", "", "{\"k\": \"caf\xe9\"}", nil, "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := []byte(tt.body)
			if tt.enc != nil {
				var err error
				if data, err = tt.enc.NewEncoder().Bytes(data); err != nil {
					t.Fatalf("want: encoding the body of %q returns no error; got: %v", tt.name, err)
				}
			}
			resp := &httpclient.Response{Header: http.Header{"Content-Type": {tt.contentType}}, Body: data}
			var got map[string]string
			err := resp.JSON(&got)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("want: Response.JSON() returns an error; got: no error, value %q", got["k"])
				}
				return
			}
			if err != nil {
				t.Fatalf("want: Response.JSON() returns no error; got: %v", err)
			}
			if got["k"] != tt.want {
				t.Errorf("want: Response.JSON() decodes k as %q; got: %q", tt.want, got["k"])
			}
		})
	}
}

func TestResponseLinks(t *testing.T) {
	// Probe: `list(httpx.Response(200, headers=[("Link", v) for v in header]).links.items())`,
	// with httpx 0.23.0.
	type params = map[string]string
	tests := []struct {
		name   string
		header []string
		want   []httpclient.Link
	}{
		{"no header", nil, nil},
		{
			"one link",
			[]string{`<https://example.com/wm>; rel="webmention"`},
			[]httpclient.Link{{Key: "webmention", URL: "https://example.com/wm", Params: params{"rel": "webmention"}}},
		},
		{
			"two links, unquoted rel",
			[]string{`<https://a/1>; rel="me", <https://a/2>; rel=webmention`},
			[]httpclient.Link{
				{Key: "me", URL: "https://a/1", Params: params{"rel": "me"}},
				{Key: "webmention", URL: "https://a/2", Params: params{"rel": "webmention"}},
			},
		},
		{
			"repeated header",
			[]string{`<https://a/1>; rel="me"`, `<https://a/2>; rel="webmention"`},
			[]httpclient.Link{
				{Key: "me", URL: "https://a/1", Params: params{"rel": "me"}},
				{Key: "webmention", URL: "https://a/2", Params: params{"rel": "webmention"}},
			},
		},
		{
			"empty repeated header adds a link with an empty key",
			[]string{"", `<https://a/2>; rel=webmention`},
			[]httpclient.Link{
				{Key: "", URL: "", Params: params{}},
				{Key: "webmention", URL: "https://a/2", Params: params{"rel": "webmention"}},
			},
		},
		{
			"repeated rel keeps its place and takes the last link",
			[]string{`<https://a/1>; rel="me", <https://a/2>; rel="other", <https://a/3>; rel="me"`},
			[]httpclient.Link{
				{Key: "me", URL: "https://a/3", Params: params{"rel": "me"}},
				{Key: "other", URL: "https://a/2", Params: params{"rel": "other"}},
			},
		},
		{
			"no rel, keyed by URL",
			[]string{`<https://a/1>; type="text/html"`},
			[]httpclient.Link{{Key: "https://a/1", URL: "https://a/1", Params: params{"type": "text/html"}}},
		},
		{
			"url parameter replaces the target",
			[]string{`<https://a/1>; url=https://b; rel=me`},
			[]httpclient.Link{{Key: "me", URL: "https://b", Params: params{"url": "https://b", "rel": "me"}}},
		},
		{
			"a parameter with two equals signs ends the parameters",
			[]string{`<https://a/1>; rel="a=b"; title=x`},
			[]httpclient.Link{{Key: "https://a/1", URL: "https://a/1", Params: params{}}},
		},
		{
			"comma and angle bracket in a quoted value split the link",
			[]string{`<https://a/1>; title="x, <y>"`},
			[]httpclient.Link{
				{Key: "https://a/1", URL: "https://a/1", Params: params{"title": "x"}},
				{Key: "y", URL: "y", Params: params{}},
			},
		},
		{
			"no space after the comma, no parameters",
			[]string{`<https://a/1>,<https://a/2>; rel=webmention`},
			[]httpclient.Link{
				{Key: "https://a/1", URL: "https://a/1", Params: params{}},
				{Key: "webmention", URL: "https://a/2", Params: params{"rel": "webmention"}},
			},
		},
		{
			"quotes around the header",
			[]string{` '<https://a/1>; rel=webmention' `},
			[]httpclient.Link{{Key: "webmention", URL: "https://a/1", Params: params{"rel": "webmention"}}},
		},
		{
			"empty URL",
			[]string{`<>; rel="webmention"`},
			[]httpclient.Link{{Key: "webmention", URL: "", Params: params{"rel": "webmention"}}},
		},
		{
			"empty rel, keyed by URL",
			[]string{`<https://a/1>; rel=""`},
			[]httpclient.Link{{Key: "https://a/1", URL: "https://a/1", Params: params{"rel": ""}}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp := &httpclient.Response{Header: http.Header{"Link": tt.header}}
			if diff := cmp.Diff(tt.want, resp.Links()); diff != "" {
				t.Errorf("Response.Links() returned diff (-want,+got):\n%s", diff)
			}
		})
	}
}

func TestClientError(t *testing.T) {
	// Probe: `str(e)` of the `HTTPStatusError` that `raise_for_status` raises, for a request
	// of `http://example.com/a?b=1`, with httpx 0.23.0. In `want`, %s is the URL.
	tests := []struct {
		name     string
		status   int
		location string
		want     string
	}{
		{"404", 404, "", "Client error '404 Not Found' for url '%s'\nFor more information check: https://httpstatuses.com/404"},
		{"500", 500, "", "Server error '500 Internal Server Error' for url '%s'\nFor more information check: https://httpstatuses.com/500"},
		{"301 with a location", 301, "/x", "Redirect response '301 Moved Permanently' for url '%s'\nRedirect location: '/x'\nFor more information check: https://httpstatuses.com/301"},
		{"302 without a location", 302, "", "Redirect response '302 Found' for url '%s'\nFor more information check: https://httpstatuses.com/302"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tt.location != "" {
					w.Header().Set("Location", tt.location)
				}
				w.WriteHeader(tt.status)
			}))
			defer srv.Close()
			target := srv.URL + "/a?b=1"

			resp, err := httpclient.NewClient(time.Second, 0, false, false).Do(newGet(t, target))
			if err != nil {
				t.Fatalf("want: Client.Do(GET %s) returns no error; got: %v", target, err)
			}
			err = resp.RaiseForStatus()
			var clientErr *httpclient.ClientError
			if !errors.As(err, &clientErr) {
				t.Fatalf("want: Response.RaiseForStatus() returns a ClientError; got: %v", err)
			}
			if want := fmt.Sprintf(tt.want, target); err.Error() != want {
				t.Errorf("want: ClientError.Error() returns %q; got: %q", want, err.Error())
			}
		})
	}
}

func TestIsHTTPError(t *testing.T) {
	// Probe: `issubclass(cls, httpx.HTTPError)` is true for `HTTPStatusError`, `ReadTimeout` and
	// `TooManyRedirects`, and false for `ValueError`.
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"ClientError", &httpclient.ClientError{Response: &httpclient.Response{}}, true},
		{"transport error", &url.Error{Op: "Get", URL: "http://example.com", Err: io.ErrUnexpectedEOF}, true},
		{"wrapped ClientError", fmt.Errorf("fetch: %w", &httpclient.ClientError{Response: &httpclient.Response{}}), true},
		{"other error", errors.New("boom"), false},
		{"nil", nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := httpclient.IsHTTPError(tt.err); got != tt.want {
				t.Errorf("want: httpclient.IsHTTPError(%v) returns %v; got: %v", tt.err, tt.want, got)
			}
		})
	}
}

func TestRedirects(t *testing.T) {
	// Probe: `httpx.AsyncClient(follow_redirects=...)` on a chain of 302 redirects. A chain of
	// 20 redirects works, one of 21 raises `TooManyRedirects` (an `HTTPError`), and without
	// `follow_redirects` the 302 response comes back with its `Location`.
	tests := []struct {
		name            string
		redirects       int
		followRedirects bool
		wantStatus      int // 0 stands for an error
		wantLocation    string
	}{
		{"20 redirects", 20, true, 200, ""},
		{"21 redirects", 21, true, 0, ""},
		{"no following", 3, false, 302, "/1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hop, _ := strconv.Atoi(strings.TrimPrefix(r.URL.Path, "/"))
				if hop >= tt.redirects {
					return
				}
				http.Redirect(w, r, "/"+strconv.Itoa(hop+1), http.StatusFound)
			}))
			defer srv.Close()

			resp, err := httpclient.NewClient(time.Second, 0, tt.followRedirects, false).Do(newGet(t, srv.URL))
			if tt.wantStatus == 0 {
				if !httpclient.IsHTTPError(err) {
					t.Fatalf("want: Client.Do() returns an HTTP error; got: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("want: Client.Do() returns no error; got: %v", err)
			}
			if resp.StatusCode != tt.wantStatus || resp.Header.Get("Location") != tt.wantLocation {
				t.Errorf("want: Client.Do() returns status %d with the location %q; got: %d with %q",
					tt.wantStatus, tt.wantLocation, resp.StatusCode, resp.Header.Get("Location"))
			}
		})
	}
}

func TestRedirectHeaders(t *testing.T) {
	// Probe: `httpx.AsyncClient(follow_redirects=True)` on a chain of 302 redirects, with
	// httpx 0.23.0. Every request carries `Accept: */*` unless the caller sets an Accept, and
	// no Referer unless the caller sets one. The caller's headers stay on each hop.
	tests := []struct {
		name        string
		header      http.Header
		wantAccept  string
		wantReferer string
	}{
		{"no headers", nil, "*/*", ""},
		{"caller Accept", http.Header{"Accept": {"text/html"}}, "text/html", ""},
		{"caller Referer", http.Header{"Referer": {"http://x.test/r"}}, "*/*", "http://x.test/r"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			type seen struct{ path, accept, referer string }
			var got []seen
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				got = append(got, seen{r.URL.Path, r.Header.Get("Accept"), r.Header.Get("Referer")})
				hop, _ := strconv.Atoi(strings.TrimPrefix(r.URL.Path, "/"))
				if hop < 2 {
					http.Redirect(w, r, "/"+strconv.Itoa(hop+1), http.StatusFound)
				}
			}))
			defer srv.Close()

			req, err := http.NewRequest("GET", srv.URL+"/0", nil)
			if err != nil {
				t.Fatalf("want: http.NewRequest() returns no error; got: %v", err)
			}
			for k, v := range tt.header {
				req.Header[k] = v
			}
			if _, err := httpclient.NewClient(time.Second, 0, true, false).Do(req); err != nil {
				t.Fatalf("want: Client.Do() returns no error; got: %v", err)
			}

			if len(got) != 3 {
				t.Fatalf("want: Client.Do() follows 2 redirects, so the server sees 3 requests; got: %d", len(got))
			}
			for _, g := range got {
				if g.accept != tt.wantAccept || g.referer != tt.wantReferer {
					t.Errorf("want: Client.Do() sends the request to %s with Accept %q and Referer %q; got: %q and %q",
						g.path, tt.wantAccept, tt.wantReferer, g.accept, g.referer)
				}
			}
		})
	}
}

// Probe: a `httpx.ReadTimeout` is raised when the server stops sending the body, and it is
// an `HTTPError`.
func TestBodyReadTimeout(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "100")
		io.WriteString(w, "partial")
		w.(http.Flusher).Flush()
		<-release
	}))
	// The deferred calls run in reverse order: the handler is released before Close waits for it.
	defer srv.Close()
	defer close(release)

	_, err := httpclient.NewClient(200*time.Millisecond, 0, false, false).Do(newGet(t, srv.URL))

	var netErr net.Error
	if !errors.As(err, &netErr) || !netErr.Timeout() {
		t.Fatalf("want: Client.Do() returns an error with Timeout() true; got: %v", err)
	}
	if !httpclient.IsHTTPError(err) {
		t.Errorf("want: httpclient.IsHTTPError(%v) returns true; got: false", err)
	}
}

// zeros is an endless request body.
type zeros struct{}

func (zeros) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

func TestWriteTimeout(t *testing.T) {
	// The peer accepts the connection and never reads, so the socket buffers fill and a
	// write blocks. httpx stops it with its write timeout.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("want: net.Listen() returns no error; got: %v", err)
	}
	defer ln.Close()
	accepted := make(chan net.Conn, 1)
	go func() {
		if conn, err := ln.Accept(); err == nil {
			accepted <- conn
		}
	}()
	defer func() {
		select {
		case conn := <-accepted:
			conn.Close()
		default:
		}
	}()

	req, err := http.NewRequest(http.MethodPost, "http://"+ln.Addr().String()+"/inbox", zeros{})
	if err != nil {
		t.Fatalf("want: http.NewRequest() returns no error; got: %v", err)
	}
	_, err = httpclient.NewClient(200*time.Millisecond, 0, false, false).Do(req)

	var netErr net.Error
	if !errors.As(err, &netErr) || !netErr.Timeout() {
		t.Fatalf("want: Client.Do(POST) returns an error with Timeout() true; got: %v", err)
	}
}

// newGet makes a GET request for target.
func newGet(t *testing.T, target string) *http.Request {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, target, nil)
	if err != nil {
		t.Fatalf("want: http.NewRequest(GET, %q) returns no error; got: %v", target, err)
	}
	return req
}

func TestRaiseForStatusSuccess(t *testing.T) {
	// Probe: `raise_for_status()` returns None for each status from 200 to 299.
	for _, status := range []int{200, 204, 299} {
		resp := &httpclient.Response{StatusCode: status}
		if err := resp.RaiseForStatus(); err != nil {
			t.Errorf("want: Response.RaiseForStatus() returns no error for status %d; got: %v", status, err)
		}
	}
}

func TestIsSuccess(t *testing.T) {
	tests := []struct {
		status int
		want   bool
	}{
		{199, false},
		{200, true},
		{299, true},
		{300, false},
		{404, false},
	}
	for _, tt := range tests {
		resp := &httpclient.Response{StatusCode: tt.status}
		if got := resp.IsSuccess(); got != tt.want {
			t.Errorf("want: Response.IsSuccess() returns %v for status %d; got: %v", tt.want, tt.status, got)
		}
	}
}

func TestGet(t *testing.T) {
	tests := []struct {
		name   string
		path   string
		params url.Values
		// want is the path and the query that the server gets.
		want string
	}{
		{"nil params keep the query", "/p?b=2&a=1", nil, "/p?b=2&a=1"},
		{"params replace a parameter of the URL", "/p?resource=old&x=1", url.Values{"resource": {"new"}}, "/p?resource=new&x=1"},
		{"params add a parameter", "/p", url.Values{"resource": {"acct:a@b"}}, "/p?resource=acct%3Aa%40b"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			requests := make(chan string, 1)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests <- r.URL.RequestURI()
			}))
			t.Cleanup(srv.Close)
			client := httpclient.NewClient(5*time.Second, 0, false, false)
			t.Cleanup(client.CloseIdleConnections)

			resp, err := client.Get(context.Background(), srv.URL+tt.path, tt.params)
			if err != nil {
				t.Fatalf("want: Client.Get(%q, %v) returns no error; got: %v", tt.path, tt.params, err)
			}
			if !resp.IsSuccess() {
				t.Errorf("want: Client.Get(%q, %v) returns a 2xx status; got: %d", tt.path, tt.params, resp.StatusCode)
			}
			if got := <-requests; got != tt.want {
				t.Errorf("want: Client.Get(%q, %v) requests %q; got: %q", tt.path, tt.params, tt.want, got)
			}
		})
	}
}

func TestDoUserAgent(t *testing.T) {
	userAgents := make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		userAgents <- r.UserAgent()
	}))
	t.Cleanup(srv.Close)
	client := httpclient.NewClient(5*time.Second, 0, false, false)
	t.Cleanup(client.CloseIdleConnections)

	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, srv.URL, nil)
	if err != nil {
		t.Fatalf("want: http.NewRequestWithContext(%q) returns no error; got: %v", srv.URL, err)
	}
	req.Header.Set("User-Agent", "other")
	if _, err := client.Do(req); err != nil {
		t.Fatalf("want: Client.Do() returns no error; got: %v", err)
	}
	if got := <-userAgents; got != config.UserAgent {
		t.Errorf("want: Client.Do() sends the User-Agent %q in place of the one of the request; got: %q", config.UserAgent, got)
	}
}
