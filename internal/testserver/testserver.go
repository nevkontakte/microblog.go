// Package testserver serves fixed HTTP responses to the tests of the packages that fetch
// remote documents. Only tests import it.
package testserver

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/nevkontakte/microblog.go/internal/config"
)

// Placeholder stands for the host and the port of the server, as "127.0.0.1:43210", in a
// header value or a body of a Response. The server replaces it before it answers.
const Placeholder = "HOST"

// StatusAbort is a Response status that closes the connection without a response, so that
// the client gets a transport error.
const StatusAbort = -1

// Response is the answer of the server for one path.
type Response struct {
	// Status is the HTTP status. 0 means 200, and StatusAbort closes the connection.
	Status int
	// Header holds the headers of the response. The server sends each name as it is
	// written here, so that a test can send a name in an unusual case, as "LinK". It
	// replaces Placeholder in each value.
	Header http.Header
	// Body is the body of the response. The server replaces Placeholder in it.
	Body string
}

// Server is a plain HTTP server on the loopback address. It answers each path with its
// Response, and records each request.
type Server struct {
	// Host is the host and the port of the server, as "127.0.0.1:43210".
	Host string

	mu       sync.Mutex
	requests []string
	bodies   []string
}

// New starts a server that answers each path of routes with its Response, and other paths
// with 404. The keys of routes are paths without a query, as "/.well-known/webfinger".
//
// New turns on config.Debug, because urlcheck.CheckURL refuses the loopback address
// otherwise. t.Cleanup closes the server and turns config.Debug off. Tests that use New
// must not run in parallel.
//
// TODO(port): config.Debug is global state (STYLE.md 2.4). After parity, give CheckURL
// the setting as an argument, so that the tests can run in parallel.
func New(t testing.TB, routes map[string]Response) *Server {
	t.Helper()
	config.Debug = true
	t.Cleanup(func() { config.Debug = false })

	s := &Server{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("want: io.ReadAll() of the body of %s returns no error; got: %v", r.URL, err)
		}
		s.mu.Lock()
		s.requests = append(s.requests, r.URL.RequestURI())
		s.bodies = append(s.bodies, string(body))
		s.mu.Unlock()
		resp, ok := routes[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		write(w, resp, s.replace)
	}))
	t.Cleanup(srv.Close)
	s.Host = strings.TrimPrefix(srv.URL, "http://")
	return s
}

// URL gives the http URL of path on the server, as "http://127.0.0.1:43210/page".
func (s *Server) URL(path string) string {
	return "http://" + s.Host + path
}

// Requests gives the request URIs (the path and the query) that the server got, in the
// order of arrival. An https request fails at the TLS handshake, so the server does not see
// it.
func (s *Server) Requests() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.requests...)
}

// Bodies gives the bodies of the requests that the server got, in the order of arrival.
// A request without a body gives "".
func (s *Server) Bodies() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.bodies...)
}

// write sends resp, with replace applied to each header value and to the body.
func write(w http.ResponseWriter, resp Response, replace func(string) string) {
	if resp.Status == StatusAbort {
		panic(http.ErrAbortHandler)
	}
	for name, values := range resp.Header {
		for _, v := range values {
			// Header.Add would change the case of the name.
			w.Header()[name] = append(w.Header()[name], replace(v))
		}
	}
	if resp.Status != 0 {
		w.WriteHeader(resp.Status)
	}
	// The test reads what the client got. An error here is a client that went away.
	_, _ = w.Write([]byte(replace(resp.Body)))
}

// replace replaces Placeholder in text with the host of the server.
func (s *Server) replace(text string) string {
	return strings.ReplaceAll(text, Placeholder, s.Host)
}

// Proxy is an HTTP proxy on the loopback address that answers for remote hosts, such as
// "remote.test". Use it for code that sends its requests to port 80 or 443 of a host, so
// that a Server cannot answer them. It answers each http request with its Response, and
// records it. It refuses each https request (a CONNECT), so the client gets an error.
type Proxy struct {
	mu       sync.Mutex
	requests []string
}

// NewProxy starts a proxy that answers each host and path of routes with its Response, and
// other URLs with 404. The keys of routes are a host and a path without a query, as
// "remote.test/users/alice". Placeholder is not replaced.
//
// NewProxy sets the proxy variables of the test (t.Setenv), so that each client that
// httpclient.NewClient makes during the test uses the proxy. The clients never use a proxy
// for the loopback address, so a Server works as before. Like New, it turns on
// config.Debug. Tests that use NewProxy must not run in parallel.
func NewProxy(t testing.TB, routes map[string]Response) *Proxy {
	t.Helper()
	config.Debug = true
	t.Cleanup(func() { config.Debug = false })

	p := &Proxy{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodConnect {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		p.mu.Lock()
		p.requests = append(p.requests, r.URL.String())
		p.mu.Unlock()
		resp, ok := routes[r.URL.Host+r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		write(w, resp, func(text string) string { return text })
	}))
	t.Cleanup(srv.Close)
	for _, name := range []string{"HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy"} {
		t.Setenv(name, srv.URL)
	}
	t.Setenv("NO_PROXY", "")
	t.Setenv("no_proxy", "")
	return p
}

// Requests gives the full URLs of the http requests that the proxy got, in the order of
// arrival, as "http://remote.test/users/alice".
func (p *Proxy) Requests() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.requests...)
}
