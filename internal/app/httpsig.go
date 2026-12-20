// Translated from app/httpsig.py.

package app

import (
	"net/http"

	"github.com/nevkontakte/microblog.go/internal/key"
)

// HTTPXSigAuth signs the requests of the server with the key of the local actor, with an
// HTTP signature (draft-cavage-http-signatures).
type HTTPXSigAuth struct {
	key *key.Key
}

// AuthFlow signs the request r: it sets the headers Date, Digest (when body is not
// empty) and Signature. body is the body of r, which AuthFlow cannot read from r. It
// returns an error when the signature fails.
func (a *HTTPXSigAuth) AuthFlow(r *http.Request, body []byte) error {
	panic("TODO(port): declaration")
}

// Auth signs the requests of the server. InitHTTPSig sets it.
//
// TODO(port): global state from the original (auth), for a change after parity.
var Auth *HTTPXSigAuth

// InitHTTPSig loads the key of the local actor from config.KeyPath, and sets Auth. It
// returns an error when the key file cannot be read or parsed.
func InitHTTPSig() error {
	panic("TODO(port): declaration")
}

// PORT STATUS: confidence=medium todos=1 declarations-only
