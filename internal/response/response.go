// Package response writes two responses of Starlette 0.19.1: a redirect and a cookie. The
// routes of the original give them, and the standard library writes them in another way
// (ADR 0084).
package response

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// Redirect is RedirectResponse(redirectURL, status_code=status). It writes status with the
// header Location and an empty body.
//
// Location is redirectURL as url.URL.String writes it after url.Parse. In the path and in
// the fragment, this escapes a space, a non-ASCII byte and the bytes " < > \ ^ ` { | }, as
// RedirectResponse does. The Location is different from Starlette in these cases:
//   - The query stays as it is. Starlette escapes the same bytes in the query as in the
//     path.
//   - When the path or the fragment has a byte to escape, url.URL.String escapes all of
//     that part again. Then it can escape a byte that Starlette keeps, such as "(", and
//     decode an escape that Starlette keeps, such as "%2F". For example, "/a%2Fb(c) d"
//     becomes "/a/b%28c%29%20d", and Starlette writes "/a%2Fb(c)%20d".
//   - The scheme is in lower case, and a "#" at the end goes away.
//   - When redirectURL does not parse, for example because of a control character, it
//     stays as it is, as in http.Redirect. Starlette escapes the control character.
//
// http.Redirect is different: it makes a relative URL absolute, and it writes an HTML body
// for GET.
func Redirect(w http.ResponseWriter, redirectURL string, status int) {
	location := redirectURL
	// Starlette writes each URL, so the port does not refuse one that does not parse.
	if u, err := url.Parse(redirectURL); err == nil {
		location = u.String()
	}
	w.Header().Set("Location", location)
	w.Header().Set("Content-Length", "0")
	w.WriteHeader(status)
}

// SetCookie is Response.set_cookie(key, value) with the default arguments. It adds the
// header Set-Cookie as "<key>=<value>; Path=/; SameSite=lax".
//
// value must contain only the bytes that http.cookies does not quote. These are the
// letters, the digits and "!#$%&'*+-.^_`|~:". A signed token of
// config.URLSafeTimedSerializer has only these bytes. SetCookie returns an error for
// another value. http.SetCookie writes "SameSite=Lax", which is not the same header.
func SetCookie(w http.ResponseWriter, key, value string) error {
	for i := range len(value) {
		c := value[i]
		if 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' ||
			strings.IndexByte("!#$%&'*+-.^_`|~:", c) >= 0 {
			continue
		}
		return fmt.Errorf("set the cookie %s: the value has the byte %q, which needs quotes", key, c)
	}
	w.Header().Add("Set-Cookie", key+"="+value+"; Path=/; SameSite=lax")
	return nil
}
