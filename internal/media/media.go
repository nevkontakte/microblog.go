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

// SupportedResize lists the widths, in pixels, that the media proxy resizes images to.
var SupportedResize = []int{50, 740}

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

func proxiedMediaSig(expires int, url string) string {
	hm := config.HMACSHA256()
	hm.Write([]byte(strconv.Itoa(expires)))
	hm.Write([]byte("|"))
	hm.Write([]byte(url))
	return base64.URLEncoding.EncodeToString(hm.Sum(nil))
}

// VerifyProxiedMediaSig checks the signature of a proxy URL and that it is not expired.
func VerifyProxiedMediaSig(expires int, url, sig string) error {
	current := int(now().Sub(time.Unix(0, 0)) / ExpiryPeriod)
	expected := proxiedMediaSig(expires, url)
	if current > expires || sig != expected {
		return &InvalidProxySignatureError{Msg: "invalid or expired media"}
	}
	return nil
}

// ProxiedMediaURL gives the URL of the media proxy for a remote URL. A local URL stays as
// it is.
func ProxiedMediaURL(url string) string {
	if strings.HasPrefix(url, config.BaseURL) {
		return url
	}
	expires := int(now().Sub(time.Unix(0, 0))/ExpiryPeriod) + ExpiryLength
	sig := proxiedMediaSig(expires, url)

	return config.BaseURL +
		fmt.Sprintf("/proxy/media/%d/%s/", expires, sig) +
		base64.URLEncoding.EncodeToString([]byte(url))
}

// ResizedMediaURL gives the URL of the media proxy for the image resized to size pixels.
// It panics for a size that is not in SupportedResize.
func ResizedMediaURL(url string, size int) string {
	if !slices.Contains(SupportedResize, size) {
		panic(fmt.Sprintf("Unsupported resize %d", size))
	}
	if strings.HasPrefix(url, config.BaseURL) {
		return url
	}
	return ProxiedMediaURL(url) + fmt.Sprintf("/%d", size)
}

// PORT STATUS: confidence=high todos=0
