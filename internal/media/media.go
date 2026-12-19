// Translated from app/media.py.

// Package media makes and checks the URLs of the media proxy.
package media

import (
	"encoding/base64"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/nevkontakte/microblog.go/internal/config"
)

// Size is the side, in pixels, of the square that the media proxy resizes an image to fit
// in: the larger of its width and height becomes at most the size (Pillow's
// thumbnail((size, size))).
type Size int

const (
	// SizeIcon is the size of avatars (app/actor.py, app/utils/facepile.py).
	SizeIcon Size = 50
	// SizeImage is the size of the images of a post: attachments and inline images
	// (app/ap_object.py, app/templates.py).
	SizeImage Size = 740
)

// SupportedResize lists the sizes that the media proxy supports. The original supports
// only these two.
var SupportedResize = []Size{SizeIcon, SizeImage}

const (
	// ExpiryPeriod is the length of one period of a proxy URL.
	ExpiryPeriod = 24 * time.Hour
	// ExpiryLength is the number of periods that a proxy URL is valid.
	ExpiryLength = 7
)

// now gives the current time. Tests set it.
var now = time.Now

// InvalidProxySignatureError is the error of a proxy URL that is not valid.
type InvalidProxySignatureError struct {
	Msg string
}

func (e *InvalidProxySignatureError) Error() string {
	return e.Msg
}

// proxiedMediaSig signs the expiry and the URL. expires is the start of a period. The
// signature covers the number of the period, which the URL also holds.
func proxiedMediaSig(expires time.Time, url string) string {
	hm := config.HMACSHA256()
	hm.Write([]byte(strconv.Itoa(int(expires.Sub(time.Unix(0, 0)) / ExpiryPeriod))))
	hm.Write([]byte("|"))
	hm.Write([]byte(url))
	return base64.URLEncoding.EncodeToString(hm.Sum(nil))
}

// VerifyProxiedMediaSig checks the signature of a proxy URL and that it is not expired.
// expires is the start of the period whose number the URL holds.
func VerifyProxiedMediaSig(expires time.Time, url, sig string) error {
	expected := proxiedMediaSig(expires, url)
	if now().Truncate(ExpiryPeriod).After(expires) || sig != expected {
		return &InvalidProxySignatureError{Msg: "invalid or expired media"}
	}
	return nil
}

// ProxiedMediaURL gives the URL of the media proxy for a remote URL. A local URL stays as
// it is.
//
// TODO(post-parity): make the media proxy a MediaProxy type, and the proxy URL a
// ProxiedMediaURL type, with methods (migration/post-parity/media-proxy-types.md).
func ProxiedMediaURL(url string) string {
	if strings.HasPrefix(url, config.BaseURL) {
		return url
	}
	// Truncate counts periods from the zero time. The zero time and the Unix epoch are both
	// at midnight UTC, so the periods are the days of the original, int(time.time() / 86400).
	expires := now().Truncate(ExpiryPeriod).Add(ExpiryLength * ExpiryPeriod)
	sig := proxiedMediaSig(expires, url)

	return config.BaseURL +
		fmt.Sprintf("/proxy/media/%d/%s/", int(expires.Sub(time.Unix(0, 0))/ExpiryPeriod), sig) +
		base64.URLEncoding.EncodeToString([]byte(url))
}

// ResizedMediaURL gives the URL of the media proxy for the image resized to size. It
// panics for a size that is not in SupportedResize, because the callers give only
// constants. The proxy route checks the size of a URL that it gets.
func ResizedMediaURL(url string, size Size) string {
	if !slices.Contains(SupportedResize, size) {
		panic(fmt.Sprintf("Unsupported resize %d", size))
	}
	if strings.HasPrefix(url, config.BaseURL) {
		return url
	}
	return ProxiedMediaURL(url) + fmt.Sprintf("/%d", size)
}

// PORT STATUS: confidence=high todos=0
