// Translated from app/httpsig.py.

package app

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/http/httpguts"
	"golang.org/x/text/encoding/charmap"

	"github.com/nevkontakte/microblog.go/internal/config"
	"github.com/nevkontakte/microblog.go/internal/database"
	"github.com/nevkontakte/microblog.go/internal/datetime"
	"github.com/nevkontakte/microblog.go/internal/httperror"
	"github.com/nevkontakte/microblog.go/internal/key"
	"github.com/nevkontakte/microblog.go/internal/text"
	"github.com/nevkontakte/microblog.go/internal/urlcheck"
)

// keyCache holds the public keys of remote actors, by key ID.
//
// TODO(port): global state from the original (_KEY_CACHE), for a change after parity.
var keyCache = &lfuKeyCache{entries: map[string]*keyCacheEntry{}}

// keyCacheSize is the number of keys that an lfuKeyCache holds.
const keyCacheSize = 256

// lfuKeyCache is the cachetools.LFUCache of the original, for public keys by key ID. A
// Put of a new key into a full cache removes the least frequently used key, and of equal
// ones the oldest. It is safe for concurrent use.
type lfuKeyCache struct {
	mu      sync.Mutex
	entries map[string]*keyCacheEntry
	added   int // The number of keys ever added.
}

type keyCacheEntry struct {
	value *key.Key
	uses  int // The number of Get and Put calls.
	added int // The position of the key in the order of addition.
}

// Get returns the key with the ID keyID, and false when the cache does not have it.
func (c *lfuKeyCache) Get(keyID string) (*key.Key, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[keyID]
	if !ok {
		return nil, false
	}
	e.uses++
	return e.value, true
}

// Put sets k as the key with the ID keyID.
func (c *lfuKeyCache) Put(keyID string, k *key.Key) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.entries[keyID]; ok {
		e.value = k
		e.uses++
		return
	}
	if len(c.entries) >= keyCacheSize {
		c.evict()
	}
	c.added++
	c.entries[keyID] = &keyCacheEntry{value: k, uses: 1, added: c.added}
}

// evict removes the least frequently used key. The caller holds c.mu.
func (c *lfuKeyCache) evict() {
	var victimID string
	var victim *keyCacheEntry
	for keyID, e := range c.entries {
		if victim == nil || e.uses < victim.uses ||
			e.uses == victim.uses && e.added < victim.added {
			victimID, victim = keyID, e
		}
	}
	delete(c.entries, victimID)
}

// buildSignedString returns the text that an HTTP signature signs, and the date of the
// signature.
//
// signedHeaders is the list of the signed headers, separated by spaces, as the parameter
// "headers" of the Signature header has it. header gives the value of a header of the
// request, and false when the request does not have it. bodyDigest is the value of the
// Digest header of the body, or "" when the request has no body. sigData holds the
// parameters of the Signature header: "(created)" and "(expires)" read it.
//
// The date is nil when signedHeaders has neither "(created)" nor "date". It returns an
// error when a signed header or parameter is missing, and when the date does not parse.
func buildSignedString(
	signedHeaders, method, path string,
	header func(name string) (string, bool),
	bodyDigest string,
	sigData map[string]string,
) (string, *time.Time, error) {
	var signatureDate *time.Time
	out := []string{}
	for _, signedHeader := range strings.Split(signedHeaders, " ") {
		switch signedHeader {
		case "(created)":
			value, ok := sigData["created"]
			if !ok {
				return "", nil, errors.New("read the date of the signature: no created parameter")
			}
			created, err := strconv.Atoi(strings.TrimSpace(value))
			if err != nil {
				return "", nil, fmt.Errorf("parse the created parameter %q: %w", value, err)
			}
			// BUG(port): the original labels the local time of the server as UTC, so the
			// date is wrong when the time zone of the server is not UTC.
			local := time.Unix(int64(created), 0)
			if local.Year() < 1 || local.Year() > 9999 {
				return "", nil, fmt.Errorf("created parameter %d is out of range", created)
			}
			date := time.Date(local.Year(), local.Month(), local.Day(), local.Hour(),
				local.Minute(), local.Second(), 0, time.UTC)
			signatureDate = &date
		case "date":
			value, ok := header("date")
			if !ok {
				return "", nil, errors.New("read the date of the signature: no date header")
			}
			date, err := http.ParseTime(value)
			if err != nil {
				date, err = time.Parse(time.RFC1123Z, value)
			}
			if err != nil {
				return "", nil, fmt.Errorf("parse the date header %q: %w", value, err)
			}
			signatureDate = &date
		}

		switch {
		case signedHeader == "(request-target)":
			// BUG(port): the request target has no query, and its path is decoded.
			out = append(out, "(request-target): "+strings.ToLower(method)+" "+path)
		case signedHeader == "digest" && bodyDigest != "":
			out = append(out, "digest: "+bodyDigest)
		case signedHeader == "(created)" || signedHeader == "(expires)":
			name := signedHeader[1 : len(signedHeader)-1]
			value, ok := sigData[name]
			if !ok {
				return "", nil, fmt.Errorf("sign %s: no %s parameter", signedHeader, name)
			}
			out = append(out, signedHeader+": "+value)
		default:
			value, ok := header(signedHeader)
			if !ok {
				return "", nil, fmt.Errorf("sign the header %q: the request does not have it",
					signedHeader)
			}
			out = append(out, signedHeader+": "+value)
		}
	}
	return strings.Join(out, "\n"), signatureDate, nil
}

// requestHeader returns the header lookup of r for buildSignedString. The lookup ignores
// the case of the name and gives the first value. It also gives "host", which net/http
// does not keep in r.Header.
func requestHeader(r *http.Request) func(name string) (string, bool) {
	return func(name string) (string, bool) {
		if strings.EqualFold(name, "host") {
			// An incoming request has r.Host. An outgoing request can have only r.URL.Host.
			if r.Host != "" {
				return r.Host, true
			}
			return r.URL.Host, r.URL.Host != ""
		}
		values := r.Header.Values(name)
		if len(values) == 0 {
			return "", false
		}
		return values[0], true
	}
}

// latin1 returns the header value s with each byte decoded as latin-1, as Starlette
// decodes the headers of an incoming request.
func latin1(s string) string {
	// Each byte is a latin-1 character, so the decoder cannot fail.
	decoded, _ := charmap.ISO8859_1.NewDecoder().String(s)
	return decoded
}

// parseSigHeader returns the parameters of the value val of a Signature header, without
// the quotes of the values. It returns nil for an empty val. It returns an error when a
// part of val has no "=".
func parseSigHeader(val string) (map[string]string, error) {
	if val == "" {
		return nil, nil
	}
	out := map[string]string{}
	for _, data := range strings.Split(val, ",") {
		k, v, found := strings.Cut(data, "=")
		if !found {
			// BUG(port): as in the original, a bad Signature header gives a 500.
			return nil, fmt.Errorf("no \"=\" in %q", data)
		}
		// BUG(port): a value without quotes, such as "created=1", loses its first and last
		// characters.
		if len(v) >= 2 {
			out[k] = v[1 : len(v)-1]
		} else {
			out[k] = ""
		}
	}
	return out, nil
}

// verifyH reports whether signature is the RSA PKCS#1 v1.5 SHA-256 signature of
// signedString that the private key of pubkey made. The DigestInfo of the signature can
// have the NULL parameters of SHA-256 or omit them.
func verifyH(signedString string, signature []byte, pubkey *rsa.PublicKey) bool {
	digest := sha256.Sum256([]byte(signedString))
	// pkcs1_15.py of pycryptodome accepts both DER prefixes of the DigestInfo, with and
	// without NULL. rsa accepts only the first one with crypto.SHA256, so give it the
	// whole DigestInfo with crypto.Hash(0).
	for _, prefix := range []string{
		"\x30\x31\x30\x0d\x06\x09\x60\x86\x48\x01\x65\x03\x04\x02\x01\x05\x00\x04\x20",
		"\x30\x2f\x30\x0b\x06\x09\x60\x86\x48\x01\x65\x03\x04\x02\x01\x04\x20",
	} {
		digestInfo := append([]byte(prefix), digest[:]...)
		if rsa.VerifyPKCS1v15(pubkey, crypto.Hash(0), digestInfo, signature) == nil {
			return true
		}
	}
	return false
}

// bodyDigest returns the value of the Digest header of body: "SHA-256=" and the hash in
// base64.
func bodyDigest(body []byte) string {
	h := sha256.Sum256(body)
	return "SHA-256=" + base64.StdEncoding.EncodeToString(h[:])
}

// getPublicKey returns the public key with the ID keyID. It reads the key from the cache,
// then from a saved actor, and else fetches it. When shouldSkipCache is true, it always
// fetches the key, and updates and commits the saved actor of the key.
//
// It returns the errors of Fetch, wrapped, so errors.As finds their type. It returns an
// error when the fetched document has no usable key or another key, and when the database
// fails.
func getPublicKey(
	ctx context.Context,
	dbSession *database.Session,
	keyID string,
	shouldSkipCache bool,
) (*key.Key, error) {
	if !shouldSkipCache {
		if cachedKey, ok := keyCache.Get(keyID); ok {
			slog.InfoContext(ctx, fmt.Sprintf("Key %s found in cache", keyID))
			return cachedKey, nil
		}
	}

	// Check if the key belongs to an actor already in DB
	actorID, _, _ := strings.Cut(keyID, "#")
	existingActor := &Actor{}
	err := dbSession.QueryRow(ctx,
		[]any{
			&existingActor.ID, database.Time(&existingActor.CreatedAt),
			database.Time(&existingActor.UpdatedAt), &existingActor.APIDColumn,
			database.JSON(&existingActor.ActorObject), &existingActor.APTypeColumn,
			&existingActor.HandleColumn, &existingActor.IsBlocked, &existingActor.IsDeleted,
			&existingActor.AreAnnouncesHiddenFromStream,
		},
		"SELECT actor.id, actor.created_at, actor.updated_at, actor.ap_id, actor.ap_actor, "+
			"actor.ap_type, actor.handle, actor.is_blocked, actor.is_deleted, "+
			"actor.are_announces_hidden_from_stream FROM actor WHERE actor.ap_id = ?",
		actorID)
	if errors.Is(err, sql.ErrNoRows) {
		existingActor = nil
	} else if err != nil {
		return nil, fmt.Errorf("query the actor of the key %s: %w", keyID, err)
	}
	if !shouldSkipCache && existingActor != nil {
		publicKeyID, err := existingActor.PublicKeyID()
		if err != nil {
			return nil, fmt.Errorf("read the key ID of the saved actor %s: %w", actorID, err)
		}
		if publicKeyID == keyID {
			k := key.NewKey(existingActor.APID(), keyID)
			publicKeyPEM, err := existingActor.PublicKeyAsPEM()
			if err != nil {
				return nil, fmt.Errorf("read the public key of the saved actor %s: %w",
					actorID, err)
			}
			if err := k.LoadPub(publicKeyPEM); err != nil {
				return nil, fmt.Errorf("load the public key of the saved actor %s: %w",
					actorID, err)
			}
			slog.InfoContext(ctx, fmt.Sprintf("Found %s on an existing actor", keyID))
			keyCache.Put(keyID, k)
			return k, nil
		}
	}

	// Fetch it

	// Without signing the request as if it's the first contact, the 2 servers
	// might race to fetch each other key
	actor, err := Fetch(ctx, keyID, nil, true)
	var unavailable *ObjectUnavailableError
	if errors.As(err, &unavailable) {
		actor, err = Fetch(ctx, keyID, nil, false)
	}
	if err != nil {
		return nil, fmt.Errorf("fetch the key %s: %w", keyID, err)
	}

	apType, ok := actor["type"]
	if !ok {
		return nil, fmt.Errorf("no type in the document of the key %s", keyID)
	}
	var k *key.Key
	if apType == "Key" {
		// The Key is not embedded in the Person
		owner, ok := actor["owner"].(string)
		if !ok {
			return nil, fmt.Errorf("key %s: owner is not a string: %v", keyID, actor["owner"])
		}
		// A null id is not an error: KeyID then gives the owner and "#main-key".
		rawID, ok := actor["id"]
		id, isString := rawID.(string)
		if !ok || rawID != nil && !isString {
			return nil, fmt.Errorf("key %s: id is not a string: %v", keyID, rawID)
		}
		k = key.NewKey(owner, id)
		publicKeyPEM, ok := actor["publicKeyPem"].(string)
		if !ok {
			return nil, fmt.Errorf("key %s: publicKeyPem is not a string: %v",
				keyID, actor["publicKeyPem"])
		}
		if err := k.LoadPub(publicKeyPEM); err != nil {
			return nil, fmt.Errorf("load the public key of the Key %s: %w", keyID, err)
		}
	} else {
		owner, ok := actor["id"].(string)
		if !ok {
			return nil, fmt.Errorf("actor of the key %s: id is not a string: %v",
				keyID, actor["id"])
		}
		publicKey, ok := asObject(actor["publicKey"])
		if !ok {
			return nil, fmt.Errorf("actor of the key %s: publicKey is not an object: %v",
				keyID, actor["publicKey"])
		}
		// A null id is not an error: KeyID then gives the owner and "#main-key".
		rawID, ok := publicKey["id"]
		id, isString := rawID.(string)
		if !ok || rawID != nil && !isString {
			return nil, fmt.Errorf("actor of the key %s: publicKey.id is not a string: %v",
				keyID, rawID)
		}
		k = key.NewKey(owner, id)
		publicKeyPEM, ok := publicKey["publicKeyPem"].(string)
		if !ok {
			return nil, fmt.Errorf("actor of the key %s: publicKeyPem is not a string: %v",
				keyID, publicKey["publicKeyPem"])
		}
		if err := k.LoadPub(publicKeyPEM); err != nil {
			return nil, fmt.Errorf("load the public key of the actor of %s: %w", keyID, err)
		}
	}

	// Ensure the right key was fetch
	// TODO: some server have the key ID `http://` but fetching it return `https`
	if keyID != k.KeyID() && keyID != k.Owner {
		// BUG(port): for a Key document, which has no "publicKey", the original raises
		// KeyError in place of this error.
		return nil, fmt.Errorf("failed to fetch requested key %s: got %v",
			keyID, actor["publicKey"])
	}

	if shouldSkipCache && apType != "Key" && existingActor != nil {
		// We had to skip the cache, which means the actor key probably changed
		// and we want to update our cached version
		ra, err := NewRemoteActor(ctx, actor, nil)
		if err != nil {
			return nil, fmt.Errorf("make the actor of the new key %s: %w", keyID, err)
		}
		if err := UpdateActorIfNeeded(ctx, dbSession, existingActor, ra); err != nil {
			return nil, fmt.Errorf("update the actor of the new key %s: %w", keyID, err)
		}
		if err := dbSession.Commit(ctx); err != nil {
			return nil, fmt.Errorf("commit the actor of the new key %s: %w", keyID, err)
		}
	}

	keyCache.Put(keyID, k)
	return k, nil
}

// HTTPSigInfo is the result of the check of the HTTP signature of a request.
type HTTPSigInfo struct {
	// HasValidSignature reports whether the request has a signature that the key of its
	// keyId made.
	HasValidSignature bool
	// SignedByAPActorID is the ID of the owner of the key, or nil when no signature was
	// checked. It is set also when the signature is not valid.
	SignedByAPActorID *string

	// IsAPActorGone reports whether the fetch of the key gave status 404 or 410.
	IsAPActorGone bool
	// IsUnsupportedAlgorithm reports whether the algorithm of the signature is missing or
	// is not rsa-sha256 or hs2019.
	IsUnsupportedAlgorithm bool
	// IsExpired reports whether the signature has no date or is older than 12 hours.
	IsExpired bool
	// IsFromBlockedServer reports whether the host of the keyId is blocked.
	IsFromBlockedServer bool

	// Server is the host name of the keyId, in lower case, or nil when it is not known.
	Server *string
}

// isUnknownActorDelete reports whether the request r with the body body is a POST to an
// inbox of a Delete of an actor that is not saved, by that actor. It returns an error when
// the body is not an activity that it can read, and when the database fails.
func isUnknownActorDelete(
	ctx context.Context, r *http.Request, dbSession *database.Session, body []byte,
) (bool, error) {
	if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/inbox") {
		return false, nil
	}

	var activity RawObject
	if err := json.Unmarshal(body, &activity); err != nil {
		return false, fmt.Errorf("decode the activity of the inbox: %w", err)
	}
	rawActor, ok := activity["actor"]
	if !ok {
		return false, errors.New("the activity of the inbox has no actor")
	}
	actorID, err := GetID(rawActor)
	if err != nil {
		return false, fmt.Errorf("get the ID of the actor of the activity: %w", err)
	}
	apType, ok := activity["type"]
	if !ok {
		return false, errors.New("the activity of the inbox has no type")
	}
	apTypes := AsList(apType)
	if len(apTypes) == 0 {
		return false, errors.New("the type of the activity of the inbox is an empty list")
	}
	if apTypes[0] != "Delete" {
		return false, nil
	}
	object, ok := activity["object"]
	if !ok {
		return false, errors.New("the Delete activity has no object")
	}
	objectID, err := GetID(object)
	if err != nil {
		return false, fmt.Errorf("get the ID of the object of the Delete: %w", err)
	}
	if actorID != objectID {
		return false, nil
	}

	var id int64
	err = dbSession.QueryRow(ctx, []any{&id},
		"SELECT actor.id FROM actor WHERE actor.ap_id = ?", actorID)
	if errors.Is(err, sql.ErrNoRows) {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("query the actor %s of the Delete: %w", actorID, err)
	}
	return false, nil
}

// HTTPSigChecker checks the HTTP signature of the request r. It reads the body of r, and
// replaces r.Body, so the caller can read the body again. It can fetch the key of the
// signature, and commits an update of the saved actor of the key.
//
// A request that fails the check is not an error: see HTTPSigInfo. It returns an
// *httperror.ServerError with status 202 for a Delete of an actor that is not saved, by
// that actor, sent to an inbox. It returns other errors for a Signature header that it
// cannot read, a signed header that the request does not have, a date that does not
// parse, and the context error when ctx is done.
func HTTPSigChecker(
	ctx context.Context, r *http.Request, dbSession *database.Session,
) (HTTPSigInfo, error) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return HTTPSigInfo{}, fmt.Errorf("read the body to check its signature: %w", err)
	}
	r.Body = io.NopCloser(bytes.NewReader(body))

	hsig, err := parseSigHeader(latin1(r.Header.Get("Signature")))
	if err != nil {
		return HTTPSigInfo{}, fmt.Errorf("parse the Signature header: %w", err)
	}
	if len(hsig) == 0 {
		slog.InfoContext(ctx, "No HTTP signature found")
		return HTTPSigInfo{HasValidSignature: false}, nil
	}

	keyID, ok := hsig["keyId"]
	if !ok {
		slog.InfoContext(ctx, "Missing keyId")
		return HTTPSigInfo{
			HasValidSignature: false,
		}, nil
	}

	var server *string
	if u, err := url.Parse(keyID); err == nil {
		if host := text.PyLower(u.Hostname()); host != "" {
			server = &host
		}
	}
	// BUG(port): a keyId without a host gives a 500 when the server blocks any server.
	if server == nil && len(config.BlockedServers) > 0 {
		return HTTPSigInfo{}, fmt.Errorf("check the server of the key %q: it has no host", keyID)
	}
	if server != nil && urlcheck.IsHostnameBlocked(*server) {
		return HTTPSigInfo{
			HasValidSignature:   false,
			Server:              server,
			IsFromBlockedServer: true,
		}, nil
	}

	if alg := hsig["algorithm"]; alg != "rsa-sha256" && alg != "hs2019" {
		// BUG(port): the message gives the result of the test, always True, and not the
		// algorithm.
		slog.InfoContext(ctx, "Unsupported HTTP sig algorithm: True")
		return HTTPSigInfo{
			HasValidSignature:      false,
			IsUnsupportedAlgorithm: true,
			Server:                 server,
		}, nil
	}

	// Try to drop Delete activity spams early on, this prevent making an extra
	// HTTP requests trying to fetch an unavailable actor to verify the HTTP sig
	drop, err := isUnknownActorDelete(ctx, r, dbSession, body)
	if drop {
		slog.InfoContext(ctx, fmt.Sprintf("Dropping Delete activity early for body=%q", body))
		return HTTPSigInfo{}, &httperror.ServerError{
			Status: http.StatusAccepted, Detail: "Accepted",
		}
	}
	if err != nil {
		if ctx.Err() != nil {
			return HTTPSigInfo{}, fmt.Errorf("check for Delete spam: %w", err)
		}
		slog.ErrorContext(ctx, "Failed to check for Delete spam", "error", err)
	}

	// logger.debug(f"hsig={hsig}")
	signedHeaders, ok := hsig["headers"]
	if !ok {
		// BUG(port): as in the original, a signature without "headers" gives a 500.
		return HTTPSigInfo{}, errors.New("the Signature header has no headers parameter")
	}
	digest := ""
	if len(body) > 0 {
		digest = bodyDigest(body)
	}
	header := requestHeader(r)
	// BUG(port): as in the original, a non-ASCII byte of a signed header is hashed as
	// latin-1 decoded and UTF-8 encoded.
	latin1Header := func(name string) (string, bool) {
		value, ok := header(name)
		return latin1(value), ok
	}
	signedString, signatureDate, err := buildSignedString(
		signedHeaders,
		r.Method,
		r.URL.Path,
		latin1Header,
		digest,
		hsig,
	)
	if err != nil {
		return HTTPSigInfo{}, fmt.Errorf("build the signed string of the request: %w", err)
	}

	// Sanity checks on the signature date
	if signatureDate == nil || datetime.Now().Sub(*signatureDate) > 12*time.Hour {
		var loggedDate any
		if signatureDate != nil {
			loggedDate = *signatureDate
		}
		slog.InfoContext(ctx, fmt.Sprintf("Signature expired: signature_date=%v", loggedDate))
		return HTTPSigInfo{
			HasValidSignature: false,
			IsExpired:         true,
			Server:            server,
		}, nil
	}

	k, err := getPublicKey(ctx, dbSession, keyID, false)
	if err != nil {
		var gone *ObjectIsGoneError
		var notFound *ObjectNotFoundError
		if errors.As(err, &gone) || errors.As(err, &notFound) {
			slog.InfoContext(ctx, "Actor is gone or not found")
			return HTTPSigInfo{HasValidSignature: false, IsAPActorGone: true}, nil
		}
		if ctx.Err() != nil {
			return HTTPSigInfo{}, fmt.Errorf("get the key of the signature: %w", err)
		}
		slog.ErrorContext(ctx, "Failed to fetch HTTP sig key "+keyID, "error", err)
		return HTTPSigInfo{HasValidSignature: false}, nil
	}

	// BUG(port): as in the original, a signature that is missing or is not base64 gives a
	// 500, after the fetch of the key.
	encodedSignature, ok := hsig["signature"]
	if !ok {
		return HTTPSigInfo{}, errors.New("the Signature header has no signature parameter")
	}
	signature, err := base64.StdEncoding.DecodeString(encodedSignature)
	if err != nil {
		return HTTPSigInfo{}, fmt.Errorf("decode the signature of the request: %w", err)
	}
	hasValidSignature := verifyH(signedString, signature, k.Pubkey)

	// If the signature is not valid, we may have to update the cached actor
	if !hasValidSignature {
		slog.InfoContext(ctx, "Invalid signature, trying to refresh actor")
		newKey, err := getPublicKey(ctx, dbSession, keyID, true)
		switch {
		case err == nil:
			k = newKey
			hasValidSignature = verifyH(signedString, signature, k.Pubkey)
		case ctx.Err() != nil:
			return HTTPSigInfo{}, fmt.Errorf("refresh the key of the signature: %w", err)
		default:
			slog.ErrorContext(ctx, "Failed to refresh actor", "error", err)
		}
	}

	owner := k.Owner
	httpsigInfo := HTTPSigInfo{
		HasValidSignature: hasValidSignature,
		SignedByAPActorID: &owner,
		Server:            server,
	}
	// BUG(port): the message says "Valid" also for a signature that is not valid.
	slog.InfoContext(ctx, "Valid HTTP signature for "+owner)
	return httpsigInfo, nil
}

// EnforceHTTPSig refuses the request r when httpsigInfo, the result of HTTPSigChecker for
// r, is from a blocked server or has no valid signature. It returns httpsigInfo when it
// accepts the request.
//
// It returns an *httperror.ServerError: status 403 for a blocked server, 202 for an actor
// that is gone, and else 401. When the signature is not valid, it reads the body of r to
// log it, and replaces r.Body. It returns an error when that read fails.
func EnforceHTTPSig(
	ctx context.Context, r *http.Request, httpsigInfo HTTPSigInfo,
) (HTTPSigInfo, error) {
	// The log messages show the content of the pointers, and nil for None.
	var signedByAPActorID, server any
	if httpsigInfo.SignedByAPActorID != nil {
		signedByAPActorID = *httpsigInfo.SignedByAPActorID
	}
	if httpsigInfo.Server != nil {
		server = *httpsigInfo.Server
	}

	if httpsigInfo.IsFromBlockedServer {
		slog.WarnContext(ctx, fmt.Sprintf("%v is blocked", server))
		return HTTPSigInfo{}, &httperror.ServerError{
			Status: http.StatusForbidden, Detail: "Blocked",
		}
	}

	if !httpsigInfo.HasValidSignature {
		slog.WarnContext(ctx, fmt.Sprintf("Invalid HTTP sig httpsig_info={"+
			"has_valid_signature=%t signed_by_ap_actor_id=%#v is_ap_actor_gone=%t "+
			"is_unsupported_algorithm=%t is_expired=%t is_from_blocked_server=%t server=%#v}",
			httpsigInfo.HasValidSignature, signedByAPActorID, httpsigInfo.IsAPActorGone,
			httpsigInfo.IsUnsupportedAlgorithm, httpsigInfo.IsExpired,
			httpsigInfo.IsFromBlockedServer, server))
		body, err := io.ReadAll(r.Body)
		if err != nil {
			return HTTPSigInfo{}, fmt.Errorf("read the body of the refused request: %w", err)
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		slog.InfoContext(ctx, fmt.Sprintf("body=%q", body))

		// Special case for Mastoodon instance that keep resending Delete
		// activities for actor we don't know about if we raise a 401
		if httpsigInfo.IsAPActorGone {
			slog.InfoContext(ctx, "Let's make Mastodon happy, returning a 202")
			return HTTPSigInfo{}, &httperror.ServerError{
				Status: http.StatusAccepted, Detail: "Accepted",
			}
		}

		detail := "Invalid HTTP sig"
		if httpsigInfo.IsUnsupportedAlgorithm {
			detail = "Unsupported signature algorithm, must be rsa-sha256 or hs2019"
		} else if httpsigInfo.IsExpired {
			detail = "Signature expired"
		}

		return HTTPSigInfo{}, &httperror.ServerError{
			Status: http.StatusUnauthorized, Detail: detail,
		}
	}

	return httpsigInfo, nil
}

// sessionKey is the key of the database session of a request in its context.
type sessionKey struct{}

// ContextWithSession returns a copy of ctx that holds dbSession, the one database session
// of an HTTP request.
//
// TODO(port): the rulebook puts the session of a request in its context, but names no
// package for the functions that do this. Is this file their home?
func ContextWithSession(ctx context.Context, dbSession *database.Session) context.Context {
	return context.WithValue(ctx, sessionKey{}, dbSession)
}

// SessionFromContext returns the database session that ContextWithSession put in ctx, and
// false when ctx has none.
func SessionFromContext(ctx context.Context) (*database.Session, bool) {
	dbSession, ok := ctx.Value(sessionKey{}).(*database.Session)
	return dbSession, ok
}

// httpSigInfoKey is the key of the HTTPSigInfo of a request in its context.
type httpSigInfoKey struct{}

// HTTPSigInfoFromContext returns the HTTPSigInfo that the middleware of
// HTTPSigMiddleware put in ctx, and false when ctx has none.
func HTTPSigInfoFromContext(ctx context.Context) (HTTPSigInfo, bool) {
	httpsigInfo, ok := ctx.Value(httpSigInfoKey{}).(HTTPSigInfo)
	return httpsigInfo, ok
}

// HTTPSigMiddleware returns the middleware of EnforceHTTPSig: it passes a request with a
// valid HTTP signature to the next handler, which reads the HTTPSigInfo with
// HTTPSigInfoFromContext. writeError writes the response for an error of HTTPSigChecker or
// EnforceHTTPSig: an *httperror.ServerError, or an error that must give a 500.
//
// The middleware uses the database session of the request context. When there is none, it
// opens one, puts it in the context, and closes it after the next handler.
func HTTPSigMiddleware(
	writeError func(w http.ResponseWriter, r *http.Request, err error),
) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			dbSession, ok := SessionFromContext(r.Context())
			if !ok {
				dbSession = database.NewSession()
				defer dbSession.Close()
				r = r.WithContext(ContextWithSession(r.Context(), dbSession))
			}
			ctx := r.Context()

			httpsigInfo, err := HTTPSigChecker(ctx, r, dbSession)
			if err != nil {
				writeError(w, r, fmt.Errorf("check the signature of the request: %w", err))
				return
			}
			httpsigInfo, err = EnforceHTTPSig(ctx, r, httpsigInfo)
			if err != nil {
				writeError(w, r, fmt.Errorf("enforce the signature of the request: %w", err))
				return
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(ctx, httpSigInfoKey{}, httpsigInfo)))
		})
	}
}

// HTTPXSigAuth signs the requests of the server with the key of the local actor, with an
// HTTP signature (draft-cavage-http-signatures).
type HTTPXSigAuth struct {
	key *key.Key
}

// NewHTTPXSigAuth returns the HTTPXSigAuth that signs with k. k must have a private key.
func NewHTTPXSigAuth(k *key.Key) *HTTPXSigAuth {
	return &HTTPXSigAuth{key: k}
}

// AuthFlow signs the request r: it sets the headers Date, Digest (when body is not
// empty) and Signature. body is the body of r, which AuthFlow cannot read from r. r must
// have the header User-Agent, and Content-Type when body is not empty, or else Accept. It
// returns an error when one of them is missing, when the host name has no punycode form,
// and when the signature fails. It panics when the key has no private key.
func (a *HTTPXSigAuth) AuthFlow(r *http.Request, body []byte) error {
	ctx := r.Context()
	slog.InfoContext(ctx, "keyid="+a.key.KeyID())

	bodydigest := ""
	if len(body) > 0 {
		bh := sha256.Sum256(body)
		bodydigest = "SHA-256=" + base64.StdEncoding.EncodeToString(bh[:])
	}

	date := time.Now().UTC().Format(http.TimeFormat)
	r.Header.Set("Date", date)
	var sigheaders string
	if bodydigest != "" {
		r.Header.Set("Digest", bodydigest)
		sigheaders = "(request-target) user-agent host date digest content-type"
	} else {
		sigheaders = "(request-target) user-agent host date accept"
	}

	// httpx gives "/" as the path of a URL without a path.
	path := r.URL.Path
	if path == "" {
		path = "/"
	}
	// The signature must cover the Host header that the transport sends, which is in
	// punycode for a host name that is not ASCII.
	header := requestHeader(r)
	host, hasHost := header("host")
	host, err := httpguts.PunycodeHostPort(host)
	if err != nil {
		return fmt.Errorf("encode the host of %s as punycode: %w", r.URL, err)
	}
	sentHeader := func(name string) (string, bool) {
		if name == "host" {
			return host, hasHost
		}
		return header(name)
	}
	toBeSigned, _, err := buildSignedString(
		sigheaders, r.Method, path, sentHeader, bodydigest, map[string]string{},
	)
	if err != nil {
		return fmt.Errorf("build the signed string of %s: %w", r.URL, err)
	}
	if a.key.Privkey == nil {
		panic("Should never happen")
	}
	digest := sha256.Sum256([]byte(toBeSigned))
	rawSig, err := rsa.SignPKCS1v15(rand.Reader, a.key.Privkey, crypto.SHA256, digest[:])
	if err != nil {
		return fmt.Errorf("sign the request to %s: %w", r.URL, err)
	}
	sig := base64.StdEncoding.EncodeToString(rawSig)

	keyID := a.key.KeyID()
	sigValue := `keyId="` + keyID + `",algorithm="rsa-sha256",headers="` + sigheaders +
		`",signature="` + sig + `"`
	slog.DebugContext(ctx, fmt.Sprintf("signed request sig_value=%q", sigValue))
	r.Header.Set("Signature", sigValue)
	return nil
}

// Auth signs the requests of the server. InitHTTPSig sets it.
//
// TODO(port): global state from the original (auth), for a change after parity.
var Auth *HTTPXSigAuth

// InitHTTPSig loads the key of the local actor from config.KeyPath, and sets Auth. It
// returns an error when the key file cannot be read or parsed.
func InitHTTPSig() error {
	k := key.NewKey(config.ID, config.ID+"#main-key")
	privkeyPEM, err := os.ReadFile(config.KeyPath)
	if err != nil {
		return fmt.Errorf("read the key file %s: %w", config.KeyPath, err)
	}
	if err := k.Load(string(privkeyPEM)); err != nil {
		return fmt.Errorf("load the private key of %s: %w", config.KeyPath, err)
	}
	Auth = NewHTTPXSigAuth(k)
	return nil
}

// PORT STATUS: confidence=medium todos=3
