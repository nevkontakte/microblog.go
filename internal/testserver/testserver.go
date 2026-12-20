// Package testserver serves fixed HTTP responses to the tests of the packages that fetch
// remote documents. Only tests import it.
package testserver

import (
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

// Response is the answer of the server for one path.
type Response struct {
	// Status is the HTTP status. 0 means 200.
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
		s.mu.Lock()
		s.requests = append(s.requests, r.URL.RequestURI())
		s.mu.Unlock()
		resp, ok := routes[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		for name, values := range resp.Header {
			for _, v := range values {
				// Header.Add would change the case of the name.
				w.Header()[name] = append(w.Header()[name], s.replace(v))
			}
		}
		if resp.Status != 0 {
			w.WriteHeader(resp.Status)
		}
		// The test reads what the client got. An error here is a client that went away.
		_, _ = w.Write([]byte(s.replace(resp.Body)))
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

// replace replaces Placeholder in text with the host of the server.
func (s *Server) replace(text string) string {
	return strings.ReplaceAll(text, Placeholder, s.Host)
}
