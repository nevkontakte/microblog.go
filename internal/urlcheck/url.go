// Translated from app/utils/url.py.

// Package urlcheck makes URLs absolute and refuses URLs that point at private hosts.
package urlcheck

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"

	"github.com/nevkontakte/microblog.go/internal/config"
	"github.com/nevkontakte/microblog.go/internal/lru"
	"github.com/nevkontakte/microblog.go/internal/text"
)

// MakeAbs resolves rawURL against parent, as RFC 3986 says. An absolute rawURL, one with a
// scheme, comes back as it is. MakeAbs returns an error when rawURL or parent does not
// parse.
//
// The original keeps each rawURL that starts with "http", and replaces the path of parent
// with any other rawURL. The port checks the scheme and resolves the reference, so a
// relative or a network-path reference gives another URL (ADR 0048).
func MakeAbs(rawURL, parent string) (string, error) {
	ref, err := url.Parse(rawURL)
	if err != nil {
		return "", fmt.Errorf("make %q absolute against %s: %w", rawURL, parent, err)
	}
	if ref.IsAbs() {
		return rawURL, nil
	}
	base, err := url.Parse(parent)
	if err != nil {
		return "", fmt.Errorf("make %q absolute: parse the parent: %w", rawURL, err)
	}
	return base.ResolveReference(ref).String(), nil
}

// MakeAbsNonEmpty is MakeAbs, but it also returns an error when the result is empty.
func MakeAbsNonEmpty(rawURL, parent string) (string, error) {
	absURL, err := MakeAbs(rawURL, parent)
	if err != nil {
		return "", fmt.Errorf("make a non-empty absolute URL: %w", err)
	}
	if absURL == "" {
		return "", fmt.Errorf("missing URL: %q against %s gives an empty URL", rawURL, parent)
	}
	return absURL, nil
}

// InvalidURLError tells that CheckURL refused a URL, and why.
type InvalidURLError struct {
	URL    string
	Reason string
}

// Error gives the URL and the reason.
func (e *InvalidURLError) Error() string {
	return `"` + e.URL + `" is invalid: ` + e.Reason
}

type addrKey struct {
	hostname string
	port     int
}

// The caches that @functools.lru_cache makes for _getaddrinfo and check_url, with the same
// sizes.
//
// TODO(port): after parity, give the caches to the caller instead of keeping them global.
var (
	addrCache = lru.New[addrKey, netip.Addr](256)
	urlCache  = lru.New[string, struct{}](512)
)

func mustPrefixes(prefixes ...string) []netip.Prefix {
	result := make([]netip.Prefix, len(prefixes))
	for i, prefix := range prefixes {
		result[i] = netip.MustParsePrefix(prefix)
	}
	return result
}

// The networks that Python 3.11.18 counts as private (`is_private`), and the exceptions in
// them, for IPv4 and for IPv6.
var (
	privateNetworksV4 = mustPrefixes(
		"0.0.0.0/8", "10.0.0.0/8", "127.0.0.0/8", "169.254.0.0/16", "172.16.0.0/12",
		"192.0.0.0/24", "192.0.0.170/31", "192.0.2.0/24", "192.168.0.0/16", "198.18.0.0/15",
		"198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4", "255.255.255.255/32",
	)
	privateExceptionsV4 = mustPrefixes("192.0.0.9/32", "192.0.0.10/32")
	privateNetworksV6   = mustPrefixes(
		"::1/128", "::/128", "64:ff9b:1::/48", "100::/64", "2001::/23", "2001:db8::/32",
		"2002::/16", "3fff::/20", "fc00::/7", "fe80::/10",
	)
	privateExceptionsV6 = mustPrefixes(
		"2001:1::1/128", "2001:1::2/128", "2001:3::/32", "2001:4:112::/48", "2001:20::/28",
		"2001:30::/28",
	)
)

// isPrivate is `ipaddress.ip_address(addr).is_private`.
func isPrivate(addr netip.Addr) bool {
	// An IPv4-mapped address is as private as its IPv4 part. Prefix.Contains is false for an
	// address with a zone.
	addr = addr.Unmap().WithZone("")
	networks, exceptions := privateNetworksV6, privateExceptionsV6
	if addr.Is4() {
		networks, exceptions = privateNetworksV4, privateExceptionsV4
	}
	return containsAddr(networks, addr) && !containsAddr(exceptions, addr)
}

func containsAddr(prefixes []netip.Prefix, addr netip.Addr) bool {
	for _, prefix := range prefixes {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

// lookupAddr gives the first address of hostname, or hostname itself when it is an IP
// address. port is only part of the cache key, as in _getaddrinfo: it does not change the
// lookup. It caches the result.
func lookupAddr(ctx context.Context, hostname string, port int) (netip.Addr, error) {
	key := addrKey{hostname, port}
	if cached, ok := addrCache.Get(key); ok {
		return cached, nil
	}

	addr, err := netip.ParseAddr(hostname)
	if err != nil {
		addrs, err := net.DefaultResolver.LookupIPAddr(ctx, hostname)
		if err != nil {
			return netip.Addr{}, fmt.Errorf("resolve %s: %w", hostname, err)
		}
		// Python takes the first result of socket.getaddrinfo. The resolver gives only IPs of 4
		// or 16 bytes, so AddrFromSlice cannot fail.
		addr, _ = netip.AddrFromSlice(addrs[0].IP)
		addr = addr.Unmap().WithZone(addrs[0].Zone)
		slog.DebugContext(ctx, fmt.Sprintf("DNS lookup: %s -> %s", hostname, addr))
	}

	addrCache.Put(key, addr)
	return addr, nil
}

// CheckURL is basic SSRF protection. It returns an InvalidURLError when rawURL does not
// parse, its scheme is not http or https, or its host is missing, localhost, blocked
// (IsHostnameBlocked), an onion service or a private address. When config.Debug is set, it
// accepts every http or https URL. It returns another error when the port is out of range
// or the DNS lookup fails. It caches the URLs that it accepts.
func CheckURL(ctx context.Context, rawURL string) error {
	if _, ok := urlCache.Get(rawURL); ok {
		return nil
	}

	slog.DebugContext(ctx, "check_url url='"+rawURL+"'")
	parsed, err := url.Parse(rawURL)
	if err != nil {
		// url.Parse refuses some URLs that urlparse reads, such as a bad escape. Such a URL
		// takes the path of a URL without a host (ADR 0030).
		return &InvalidURLError{rawURL, err.Error()}
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return &InvalidURLError{rawURL, "the scheme is not http or https"}
	}

	// In debug mode, allow requests to localhost, to test the federation with local
	// instances.
	if config.Debug {
		return nil
	}

	hostname := text.PyLower(parsed.Hostname())
	if hostname == "" {
		return &InvalidURLError{rawURL, "it has no host"}
	}
	if hostname == "localhost" {
		return &InvalidURLError{rawURL, "the host is localhost"}
	}
	if IsHostnameBlocked(hostname) {
		return &InvalidURLError{rawURL, hostname + " is blocked"}
	}
	if strings.HasSuffix(hostname, ".onion") {
		return &InvalidURLError{rawURL, "it is an onion service"}
	}

	// url.Parse refuses a port that is not a number, where Python raises ValueError later.
	port := 0
	if p := parsed.Port(); p != "" {
		port, err = strconv.Atoi(p)
		if err != nil || port > 65535 {
			return fmt.Errorf("check URL %q: port out of range 0-65535", rawURL)
		}
	}
	if port == 0 {
		port = 443
		if parsed.Scheme == "http" {
			port = 80
		}
	}
	addr, err := lookupAddr(ctx, hostname, port)
	if err != nil {
		return fmt.Errorf("check URL %q: %w", rawURL, err)
	}
	slog.DebugContext(ctx, fmt.Sprintf("ip_address='%s'", addr))
	if isPrivate(addr) {
		return &InvalidURLError{rawURL, "it points to the private address " + addr.String()}
	}

	urlCache.Put(rawURL, struct{}{})
	return nil
}

// IsHostnameBlocked tells whether hostname, or a domain that contains it, is in
// config.BlockedServers. hostname must be in lower case, as urlparse gives it.
func IsHostnameBlocked(hostname string) bool {
	for {
		if _, ok := config.BlockedServers[hostname]; ok {
			return true
		}
		_, parent, found := strings.Cut(hostname, ".")
		if !found {
			return false
		}
		hostname = parent
	}
}

// PORT STATUS: confidence=medium todos=1
