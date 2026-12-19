package urlcheck_test

import (
	"context"
	"errors"
	"testing"

	"github.com/nevkontakte/microblog.go/internal/config"
	"github.com/nevkontakte/microblog.go/internal/urlcheck"
)

func TestMakeAbs(t *testing.T) {
	// The port resolves the reference (ADR 0048). The cases marked "Python:" give another
	// result in `make_abs(url, parent)` of app/utils/url.py, with Python 3.11.18. The other
	// cases give the same result.
	tests := []struct {
		name, url, parent, want string
	}{
		{"path with a query, the parent's query and fragment go", "/img.png?v=2", "https://h.com/a/b?q#f", "https://h.com/img.png?v=2"},
		{"relative path at the root", "img.png", "https://h.com", "https://h.com/img.png"},
		// Python: "https://h.com/img.png".
		{"relative path in a directory", "img.png", "https://h.com/a/b", "https://h.com/a/img.png"},
		// Python: "httpissilly.com/blah".
		{"relative path that starts with http", "httpissilly.com/blah", "https://h.com/a/b", "https://h.com/a/httpissilly.com/blah"},
		// Python: "https://h.com/../p".
		{"dot segments", "../p", "https://h.com/a/b", "https://h.com/p"},
		// Python: "https://h.com/?q=1".
		{"query only", "?q=1", "https://h.com/a/b?x=1#f", "https://h.com/a/b?q=1"},
		// Python: "https://h.com/a b/é".
		{"space and non-ASCII get escapes", "/a b/é", "https://h.com/x", "https://h.com/a%20b/%C3%A9"},
		{"escape stays", "/%41", "https://h.com", "https://h.com/%41"},
		{"absolute URL", "https://other/x", "https://h.com", "https://other/x"},
		// Python: "https://h.com/mailto:a@b.c".
		{"absolute URL with another scheme", "mailto:a@b.c", "https://h.com", "mailto:a@b.c"},
		// Python: "https://h.com//cdn/x".
		{"network-path reference", "//cdn/x", "https://h.com", "https://cdn/x"},
		{"user info, IPv6 host and port stay", "/x", "https://user@[::1]:8080/p", "https://user@[::1]:8080/x"},
		// Python: "https://h.com".
		{"empty URL gives the parent", "", "https://h.com/a?x=1#f", "https://h.com/a?x=1#f"},
		{"parent without a scheme", "/x", "h.com/a", "/x"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := urlcheck.MakeAbs(tt.url, tt.parent)
			if err != nil {
				t.Fatalf("want: MakeAbs(%q, %q) returns no error; got: %v", tt.url, tt.parent, err)
			}
			if got != tt.want {
				t.Errorf("want: MakeAbs(%q, %q) returns %q; got: %q", tt.url, tt.parent, tt.want, got)
			}
		})
	}
}

func TestMakeAbsError(t *testing.T) {
	tests := []struct {
		name, url, parent string
	}{
		// Python raises ValueError("Invalid IPv6 URL").
		{"parent with an unclosed bracket", "/x", "https://[::1/a"},
		// Python gives "https://h.com/x". url.Parse refuses the bad escape (ADR 0030).
		{"bad escape in the parent", "/x", "https://h.com/a%zz"},
		// Python gives "https://h.com/%zz". url.Parse refuses the bad escape (ADR 0030).
		{"bad escape in the URL", "/%zz", "https://h.com"},
		// Python gives "http://h.com/%zz", as it is (ADR 0048).
		{"bad escape in an absolute URL", "http://h.com/%zz", "https://h.com"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got, err := urlcheck.MakeAbs(tt.url, tt.parent); err == nil {
				t.Errorf("want: MakeAbs(%q, %q) returns an error; got: %q", tt.url, tt.parent, got)
			}
		})
	}
}

// result is what CheckURL gives for a URL.
type result string

const (
	valid   result = "no error"
	invalid result = "an InvalidURLError"
	failed  result = "another error" // Python raises ValueError
)

func resultOf(err error) result {
	var invalidErr *urlcheck.InvalidURLError
	switch {
	case err == nil:
		return valid
	case errors.As(err, &invalidErr):
		return invalid
	default:
		return failed
	}
}

func TestCheckURL(t *testing.T) {
	// Probe: `is_url_valid(url)` of app/utils/url.py, with Python 3.11.18, DEBUG off and no
	// blocked servers. CheckURL gives an InvalidURLError where is_url_valid returns False.
	// Each host is an IP address, or the URL is refused before the DNS lookup, so no case
	// needs the network.
	tests := []struct {
		name, url string
		want      result
	}{
		{"loopback", "http://127.0.0.1/", invalid},
		{"private network", "https://10.1.2.3/x", invalid},
		{"public address", "https://8.8.8.8/", valid},
		{"upper-case scheme", "HTTPS://8.8.8.8/", valid},
		{"user info and port", "https://user:pw@8.8.8.8:443/", valid},
		{"port 0 gives the default port", "https://8.8.8.8:0/", valid},
		{"port out of range", "https://8.8.8.8:99999/", failed},
		{"not HTTP", "ftp://8.8.8.8/", invalid},
		{"localhost in capitals", "https://LOCALHOST/", invalid},
		{"no host", "https:///x", invalid},
		{"onion service", "https://x.onion/", invalid},
		{"IPv6 loopback", "https://[::1]/", invalid},
		{"IPv4-mapped loopback", "https://[::ffff:127.0.0.1]/", invalid},
		{"IPv4-mapped public address", "https://[::ffff:8.8.8.8]/", valid},
		{"public IPv6 address", "https://[2001:4860:4860::8888]/", valid},
		{"link-local address with a zone", "https://[fe80::1%25eth0]/", invalid},
		{"exception in 192.0.0.0/24", "https://192.0.0.9/", valid},
		{"shared address space is not private", "https://100.64.0.1/", valid},
		{"IPv6 documentation", "https://[2001:db8::1]/", invalid},
		{"IPv6 documentation 3fff::/20", "https://[3fff::1]/", invalid},
		{"local-use IPv4/IPv6 translation", "https://[64:ff9b:1::1]/", invalid},
		{"exception in 2001::/23", "https://[2001:20::1]/", valid},
		// url.Parse and urlparse differ on the cases that follow. ADR 0030 tolerates the
		// differences. These cases assert the port's results.
		//
		// Python gives true. url.Parse refuses the URL, so it has no host.
		{"bad percent-escape in the path", "https://8.8.8.8/a%zz", invalid},
		{"leading spaces", "  https://8.8.8.8/", invalid},
		{"tab in the scheme", "ht\ttps://8.8.8.8/", invalid},
		// Python raises ValueError. url.Parse refuses the URL, so it has no host.
		{"port that is not a number", "https://8.8.8.8:8a/", invalid},
		{"unclosed bracket", "https://[::1/", invalid},
		{"IPv4 address in brackets", "https://[1.2.3.4]/", invalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := urlcheck.CheckURL(context.Background(), tt.url)
			if got := resultOf(err); got != tt.want {
				t.Errorf("want: CheckURL(%q) returns %s; got: %v", tt.url, tt.want, err)
			}
		})
	}
}

func TestIsHostnameBlocked(t *testing.T) {
	// Probe: `is_hostname_blocked(hostname)` of app/utils/url.py, with BLOCKED_SERVERS
	// {"bad.example", "evil"}.
	config.BlockedServers = map[string]struct{}{"bad.example": {}, "evil": {}}
	t.Cleanup(func() { config.BlockedServers = map[string]struct{}{} })
	tests := []struct {
		hostname string
		want     bool
	}{
		{"bad.example", true},
		{"sub.bad.example", true},
		{"a.b.bad.example", true},
		{"notbad.example", false},
		{"bad.example.com", false},
		{"example", false},
		{"evil", true},
		{"x.evil", true},
		{"evil.x", false},
		{"", false},
	}
	for _, tt := range tests {
		if got := urlcheck.IsHostnameBlocked(tt.hostname); got != tt.want {
			t.Errorf("want: IsHostnameBlocked(%q) returns %v; got: %v", tt.hostname, tt.want, got)
		}
	}
}
