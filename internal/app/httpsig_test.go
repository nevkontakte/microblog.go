// Tests of app/httpsig.py, translated in httpsig.go. The tests whose comment names a test
// are the tests of tests/test_httpsig.py.

package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/nevkontakte/microblog.go/internal/config"
	"github.com/nevkontakte/microblog.go/internal/database"
	"github.com/nevkontakte/microblog.go/internal/database/testdb"
	"github.com/nevkontakte/microblog.go/internal/httperror"
	"github.com/nevkontakte/microblog.go/internal/key"
	"github.com/nevkontakte/microblog.go/internal/lfu"
	"github.com/nevkontakte/microblog.go/internal/testserver"
)

// The key of the remote actor, and the URLs of the server under test.
const (
	remoteKeyID      = remoteActorHTTPID + "#main-key"
	signedUserAgent  = "remote-server/1.0"
	inboxURL         = "http://test/inbox"
	enforceURL       = "http://test/enforce_httpsig"
	checkerURL       = "http://test/httpsig_checker"
	enforcedPostBody = `{"enforce_httpsig": true}`
)

// setKeyCache gives the test an empty key cache, and restores the old one when the test
// ends.
func setKeyCache(t testing.TB) {
	t.Helper()
	old := keyCache
	t.Cleanup(func() { keyCache = old })
	keyCache = lfu.New[string, *key.Key](256)
}

// newRemoteKey returns a new key pair of the remote actor, with the ID remoteKeyID.
func newRemoteKey(t testing.TB) *key.Key {
	t.Helper()
	k := key.NewKey(remoteActorHTTPID, remoteKeyID)
	if err := k.New(); err != nil {
		t.Fatalf("want: Key.New() returns no error; got: %v", err)
	}
	k.Pubkey = &k.Privkey.PublicKey
	return k
}

// publicKeyPEM returns the public key of k in PEM format.
func publicKeyPEM(t testing.TB, k *key.Key) string {
	t.Helper()
	dict, err := k.ToDict()
	if err != nil {
		t.Fatalf("want: Key.ToDict() returns no error; got: %v", err)
	}
	pem, ok := dict["publicKeyPem"].(string)
	if !ok {
		t.Fatalf("want: Key.ToDict() gives a string publicKeyPem; got: %v", dict["publicKeyPem"])
	}
	return pem
}

// signingActorObject returns the object of the remote actor with the public key of k.
func signingActorObject(t testing.TB, k *key.Key) RawObject {
	t.Helper()
	return fetchableActorObject(RawObject{
		"publicKey": map[string]any{"id": k.KeyID(), "publicKeyPem": publicKeyPEM(t, k)},
	})
}

// signedRequest returns a request to target that AuthFlow signed with k. An empty body
// gives a request without a body.
func signedRequest(t testing.TB, k *key.Key, method, target, body string) *http.Request {
	t.Helper()
	r := httptest.NewRequest(method, target, strings.NewReader(body))
	r.Header.Set("User-Agent", signedUserAgent)
	if body == "" {
		r.Header.Set("Accept", config.APContentType)
	} else {
		r.Header.Set("Content-Type", config.APContentType)
	}
	if err := NewHTTPXSigAuth(k).AuthFlow(r, []byte(body)); err != nil {
		t.Fatalf("want: AuthFlow(%s %s) returns no error; got: %v", method, target, err)
	}
	return r
}

// sigResult is what the handlers of the original's test application answer with.
type sigResult struct {
	HasValidSignature bool    `json:"has_valid_signature"`
	SignedByAPActorID *string `json:"signed_by_ap_actor_id"`
}

func writeSigResult(w http.ResponseWriter, info HTTPSigInfo) {
	// The test decodes what it got, so it sees a failed write.
	_ = json.NewEncoder(w).Encode(sigResult{info.HasValidSignature, info.SignedByAPActorID})
}

func writeTestError(w http.ResponseWriter, _ *http.Request, err error) {
	var serverError *httperror.ServerError
	if !errors.As(err, &serverError) {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	http.Error(w, serverError.Detail, serverError.Status)
}

// enforceHandler is the route /enforce_httpsig of the original's test application.
func enforceHandler() http.Handler {
	return database.SessionMiddleware(HTTPSigMiddleware(writeTestError)(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			// The handler reads the body after the check of the signature read it.
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				writeTestError(w, r, fmt.Errorf("decode the body: %w", err))
				return
			}
			info, ok := HTTPSigInfoFromContext(r.Context())
			if !ok {
				writeTestError(w, r, errors.New("no HTTPSigInfo in the context"))
				return
			}
			writeSigResult(w, info)
		})))
}

// checkerHandler is the route /httpsig_checker of the original's test application.
func checkerHandler(t testing.TB) http.Handler {
	s := newTestSession(t)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		info, err := HTTPSigChecker(r.Context(), r, s)
		if err != nil {
			writeTestError(w, r, err)
			return
		}
		writeSigResult(w, info)
	})
}

// checkSigResult serves r with handler, and compares the response with want.
func checkSigResult(t testing.TB, handler http.Handler, r *http.Request, want sigResult) {
	t.Helper()
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("want: %s %s returns status 200; got: %d %s", r.Method, r.URL, w.Code, w.Body)
	}
	var got sigResult
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("want: the response of %s %s is JSON; got: %v", r.Method, r.URL, err)
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("%s %s returned diff (-want,+got):\n%s", r.Method, r.URL, diff)
	}
}

// test_enforce_httpsig__no_signature of the original.
func TestEnforceHTTPSigNoSignature(t *testing.T) {
	testdb.Open(t)
	r := httptest.NewRequest(http.MethodPost, enforceURL, strings.NewReader(enforcedPostBody))
	r.Header.Set("Content-Type", config.APContentType)
	w := httptest.NewRecorder()

	enforceHandler().ServeHTTP(w, r)

	if w.Code != http.StatusUnauthorized {
		t.Errorf("want: an unsigned POST returns status 401; got: %d", w.Code)
	}
	if want := "Invalid HTTP sig\n"; w.Body.String() != want {
		t.Errorf("want: an unsigned POST returns %q; got: %q", want, w.Body.String())
	}
}

// test_enforce_httpsig__with_valid_signature of the original.
func TestEnforceHTTPSigWithValidSignature(t *testing.T) {
	setKeyCache(t)
	testdb.Open(t)
	// Given a remote actor
	k := newRemoteKey(t)
	testserver.NewProxy(t, remoteActorRoutes(t, signingActorObject(t, k)))
	r := signedRequest(t, k, http.MethodPost, enforceURL, enforcedPostBody)

	owner := remoteActorHTTPID
	checkSigResult(t, enforceHandler(), r, sigResult{true, &owner})
}

// test_httpsig_checker__no_signature of the original.
func TestHTTPSigCheckerNoSignature(t *testing.T) {
	testdb.Open(t)
	r := httptest.NewRequest(http.MethodGet, checkerURL, nil)
	r.Header.Set("Accept", config.APContentType)

	checkSigResult(t, checkerHandler(t), r, sigResult{false, nil})
}

// test_httpsig_checker__with_valid_signature of the original.
func TestHTTPSigCheckerWithValidSignature(t *testing.T) {
	setKeyCache(t)
	testdb.Open(t)
	// Given a remote actor
	k := newRemoteKey(t)
	testserver.NewProxy(t, remoteActorRoutes(t, signingActorObject(t, k)))
	r := signedRequest(t, k, http.MethodGet, checkerURL, "")

	owner := remoteActorHTTPID
	checkSigResult(t, checkerHandler(t), r, sigResult{true, &owner})
}

// test_httpsig_checker__with_invvalid_signature of the original.
func TestHTTPSigCheckerWithInvalidSignature(t *testing.T) {
	setKeyCache(t)
	testdb.Open(t)
	// The server of the actor has another key than the one that signs.
	k, served := newRemoteKey(t), newRemoteKey(t)
	testserver.NewProxy(t, remoteActorRoutes(t, signingActorObject(t, served)))
	r := signedRequest(t, k, http.MethodGet, checkerURL, "")

	owner := remoteActorHTTPID
	checkSigResult(t, checkerHandler(t), r, sigResult{false, &owner})
}

// A change to a signed request after the signature makes the signature invalid.
func TestHTTPSigCheckerWithChangedRequest(t *testing.T) {
	k := newRemoteKey(t)
	tests := []struct {
		name   string
		change func(r *http.Request)
	}{
		{"body", func(r *http.Request) {
			r.Body = io.NopCloser(strings.NewReader(`{"type": "Like"}`))
		}},
		{"header", func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setKeyCache(t)
			testdb.Open(t)
			testserver.NewProxy(t, remoteActorRoutes(t, signingActorObject(t, k)))
			r := signedRequest(t, k, http.MethodPost, enforceURL, enforcedPostBody)
			tt.change(r)

			got, err := HTTPSigChecker(context.Background(), r, newTestSession(t))
			if err != nil {
				t.Fatalf("want: HTTPSigChecker() returns no error; got: %v", err)
			}

			if got.HasValidSignature {
				t.Errorf("want: HTTPSigChecker() after a change of the %s reports an "+
					"invalid signature; got: valid", tt.name)
			}
		})
	}
}

// The signature covers the host and the path as the transport sends them.
func TestAuthFlowSignsWhatTheTransportSends(t *testing.T) {
	k := newRemoteKey(t)
	const target = "http://bücher.test"
	r, err := http.NewRequest(http.MethodGet, target, nil)
	if err != nil {
		t.Fatalf("want: http.NewRequest(%q) returns no error; got: %v", target, err)
	}
	r.Header.Set("User-Agent", signedUserAgent)
	r.Header.Set("Accept", config.APContentType)

	if err := NewHTTPXSigAuth(k).AuthFlow(r, nil); err != nil {
		t.Fatalf("want: AuthFlow(%q) returns no error; got: %v", target, err)
	}

	params, err := parseSigHeader(r.Header.Get("Signature"))
	if err != nil {
		t.Fatalf("want: parseSigHeader() of the signature returns no error; got: %v", err)
	}
	signature, err := base64.StdEncoding.DecodeString(params["signature"])
	if err != nil {
		t.Fatalf("want: the signature of AuthFlow(%q) is base64; got: %v", target, err)
	}
	signed := "(request-target): get /\n" +
		"user-agent: " + signedUserAgent + "\n" +
		"host: xn--bcher-kva.test\n" +
		"date: " + r.Header.Get("Date") + "\n" +
		"accept: " + config.APContentType
	if !verifyH(signed, signature, k.Pubkey) {
		t.Errorf("want: AuthFlow(%q) signs %q; got a signature of another text", target, signed)
	}
}

func TestParseSigHeader(t *testing.T) {
	tests := []struct {
		name string
		val  string
		want map[string]string
	}{
		// The original removes the first and last characters also without quotes.
		{"value without quotes", "created=1234", map[string]string{"created": "23"}},
		{"value of one character", "created=1", map[string]string{"created": ""}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseSigHeader(tt.val)
			if err != nil {
				t.Fatalf("want: parseSigHeader(%q) returns no error; got: %v", tt.val, err)
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("parseSigHeader(%q) returned diff (-want,+got):\n%s", tt.val, diff)
			}
		})
	}
}

func TestBuildSignedString(t *testing.T) {
	headers := http.Header{
		"Date":   {"Thu, 24 Dec 2026 10:00:00 GMT"},
		"Digest": {"SHA-256=given"},
	}
	date := time.Date(2026, time.December, 24, 10, 0, 0, 0, time.UTC)
	// The original labels the local time of the server as UTC.
	const createdUnix = 1798106400
	local := time.Unix(createdUnix, 0)
	created := time.Date(local.Year(), local.Month(), local.Day(), local.Hour(),
		local.Minute(), local.Second(), 0, time.UTC)
	tests := []struct {
		name          string
		signedHeaders string
		date          string // The Date header, when not the one of headers.
		bodyDigest    string
		sigData       map[string]string
		want          string
		wantDate      *time.Time
		wantErr       bool
	}{
		{
			name: "request target", signedHeaders: "(request-target)",
			want: "(request-target): post /inbox",
		},
		{
			name: "date", signedHeaders: "date",
			want: "date: Thu, 24 Dec 2026 10:00:00 GMT", wantDate: &date,
		},
		{
			name: "date with a numeric zone", signedHeaders: "date",
			date: "Thu, 24 Dec 2026 11:00:00 +0100",
			want: "date: Thu, 24 Dec 2026 11:00:00 +0100", wantDate: &date,
		},
		{
			name: "created and expires", signedHeaders: "(created) (expires)",
			sigData: map[string]string{"created": "1798106400", "expires": "1798110000"},
			want:    "(created): 1798106400\n(expires): 1798110000", wantDate: &created,
		},
		{
			name: "digest of the body", signedHeaders: "digest",
			bodyDigest: "SHA-256=body", want: "digest: SHA-256=body",
		},
		{
			name: "digest header without a body", signedHeaders: "digest",
			want: "digest: SHA-256=given",
		},
		{name: "date that does not parse", signedHeaders: "date", date: "today", wantErr: true},
		{
			name: "created out of range", signedHeaders: "(created)",
			sigData: map[string]string{"created": "999999999999"}, wantErr: true,
		},
		{name: "missing header", signedHeaders: "host", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			header := headers.Clone()
			if tt.date != "" {
				header.Set("Date", tt.date)
			}

			got, gotDate, err := buildSignedString(
				tt.signedHeaders, http.MethodPost, "/inbox", header, tt.bodyDigest, tt.sigData)

			if (err != nil) != tt.wantErr {
				t.Fatalf("want: buildSignedString(%q) returns an error: %v; got: %v",
					tt.signedHeaders, tt.wantErr, err)
			}
			if got != tt.want {
				t.Errorf("want: buildSignedString(%q) returns %q; got: %q",
					tt.signedHeaders, tt.want, got)
			}
			if diff := cmp.Diff(tt.wantDate, gotDate); diff != "" {
				t.Errorf("buildSignedString(%q) returned a date with diff (-want,+got):\n%s",
					tt.signedHeaders, diff)
			}
		})
	}
}

// The results that HTTPSigChecker gives without the key of the signature.
func TestHTTPSigCheckerWithoutKey(t *testing.T) {
	server := "remote.test"
	sigHeader := func(algorithm, headers string) string {
		return `keyId="` + remoteKeyID + `",algorithm="` + algorithm + `",headers="` + headers +
			`",signature="c2ln"`
	}
	oldDate := time.Now().UTC().Add(-13 * time.Hour).Format(http.TimeFormat)
	expired := HTTPSigInfo{IsExpired: true, Server: &server}
	tests := []struct {
		name      string
		signature string
		blocked   bool
		body      string
		want      HTTPSigInfo
	}{
		{name: "no keyId", signature: `algorithm="hs2019"`, want: HTTPSigInfo{}},
		{
			name: "blocked server", signature: sigHeader("hs2019", "date"), blocked: true,
			want: HTTPSigInfo{IsFromBlockedServer: true, Server: &server},
		},
		{
			name: "unsupported algorithm", signature: sigHeader("rsa-sha1", "date"),
			want: HTTPSigInfo{IsUnsupportedAlgorithm: true, Server: &server},
		},
		{name: "expired date", signature: sigHeader("hs2019", "date"), want: expired},
		{name: "no signed date", signature: sigHeader("rsa-sha256", "host"), want: expired},
		{
			// The failed check for Delete spam does not stop the check of the signature.
			name: "inbox body that is not JSON", signature: sigHeader("hs2019", "date"),
			body: "not JSON", want: expired,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			testdb.Open(t)
			if tt.blocked {
				old := config.BlockedServers
				t.Cleanup(func() { config.BlockedServers = old })
				config.BlockedServers = map[string]struct{}{server: {}}
			}
			r := httptest.NewRequest(http.MethodPost, inboxURL, strings.NewReader(tt.body))
			r.Header.Set("Signature", tt.signature)
			r.Header.Set("Date", oldDate)

			got, err := HTTPSigChecker(context.Background(), r, newTestSession(t))
			if err != nil {
				t.Fatalf("want: HTTPSigChecker() returns no error; got: %v", err)
			}

			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("HTTPSigChecker() with %s returned diff (-want,+got):\n%s", tt.name, diff)
			}
		})
	}
}

func TestHTTPSigCheckerRefuses(t *testing.T) {
	k := newRemoteKey(t)
	const params = `keyId="` + remoteKeyID + `",algorithm="hs2019"`
	tests := []struct {
		name      string
		signature string
		blocked   bool // The server blocks some server.
	}{
		{name: "header without =", signature: "keyId"},
		{
			name: "keyId without a host", signature: `keyId="alice",algorithm="hs2019"`,
			blocked: true,
		},
		{name: "no headers parameter", signature: params},
		{name: "no signature parameter", signature: params + `,headers="date"`},
		{
			name:      "signature that is not base64",
			signature: params + `,headers="date",signature="!"`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setKeyCache(t)
			keyCache.Put(remoteKeyID, k)
			testdb.Open(t)
			if tt.blocked {
				old := config.BlockedServers
				t.Cleanup(func() { config.BlockedServers = old })
				config.BlockedServers = map[string]struct{}{"blocked.test": {}}
			}
			r := httptest.NewRequest(http.MethodGet, checkerURL, nil)
			r.Header.Set("Signature", tt.signature)
			r.Header.Set("Date", time.Now().UTC().Format(http.TimeFormat))

			if _, err := HTTPSigChecker(context.Background(), r, newTestSession(t)); err == nil {
				t.Errorf("want: HTTPSigChecker() with a %s returns an error; got: nil", tt.name)
			}
		})
	}
}

func TestHTTPSigCheckerDropsDeleteOfUnknownActor(t *testing.T) {
	testdb.Open(t)
	body := `{"type": "Delete", "actor": "` + remoteActorID + `", "object": "` + remoteActorID + `"}`
	r := httptest.NewRequest(http.MethodPost, inboxURL, strings.NewReader(body))
	r.Header.Set("Signature", `keyId="`+remoteKeyID+`",algorithm="hs2019"`)

	_, err := HTTPSigChecker(context.Background(), r, newTestSession(t))

	var got *httperror.ServerError
	if !errors.As(err, &got) {
		t.Fatalf("want: HTTPSigChecker() returns *httperror.ServerError; got: %v", err)
	}
	want := &httperror.ServerError{Status: http.StatusAccepted, Detail: "Accepted"}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("HTTPSigChecker() returned an error with diff (-want,+got):\n%s", diff)
	}
}

func TestIsUnknownActorDelete(t *testing.T) {
	activity := func(apType, object string) string {
		return `{"type": "` + apType + `", "actor": "` + remoteActorID +
			`", "object": {"id": "` + object + `"}}`
	}
	deleteActor := activity("Delete", remoteActorID)
	tests := []struct {
		name    string
		method  string
		url     string
		body    string
		saved   bool // The actor is saved.
		want    bool
		wantErr bool
	}{
		{name: "unknown actor", method: http.MethodPost, url: inboxURL, body: deleteActor, want: true},
		{name: "saved actor", method: http.MethodPost, url: inboxURL, body: deleteActor, saved: true},
		{name: "not a POST", method: http.MethodGet, url: inboxURL, body: deleteActor},
		{name: "not an inbox", method: http.MethodPost, url: enforceURL, body: deleteActor},
		{
			name: "not a Delete", method: http.MethodPost, url: inboxURL,
			body: activity("Update", remoteActorID),
		},
		{
			name: "Delete of another object", method: http.MethodPost, url: inboxURL,
			body: activity("Delete", "https://remote.test/notes/1"),
		},
		{
			name: "activity without an actor", method: http.MethodPost, url: inboxURL,
			body: `{"type": "Delete"}`, wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			testdb.Open(t)
			s := newTestSession(t)
			if tt.saved {
				insertAndCommit(t, s, savedActor(t, remoteActorObject(nil), 0))
			}
			r := httptest.NewRequest(tt.method, tt.url, nil)

			got, err := isUnknownActorDelete(context.Background(), r, s, []byte(tt.body))

			if (err != nil) != tt.wantErr {
				t.Fatalf("want: isUnknownActorDelete(%s) returns an error: %v; got: %v",
					tt.body, tt.wantErr, err)
			}
			if got != tt.want {
				t.Errorf("want: isUnknownActorDelete(%s %s, %s) returns %v; got: %v",
					tt.method, tt.url, tt.body, tt.want, got)
			}
		})
	}
}

func TestHTTPSigCheckerKeyFetchFails(t *testing.T) {
	k := newRemoteKey(t)
	tests := []struct {
		name   string
		status int
		want   HTTPSigInfo
	}{
		{"gone actor", http.StatusGone, HTTPSigInfo{IsAPActorGone: true}},
		{"server error", http.StatusInternalServerError, HTTPSigInfo{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setKeyCache(t)
			testdb.Open(t)
			testserver.NewProxy(t, map[string]testserver.Response{
				remoteActorRoute: {Status: tt.status},
			})
			r := signedRequest(t, k, http.MethodGet, checkerURL, "")

			got, err := HTTPSigChecker(context.Background(), r, newTestSession(t))
			if err != nil {
				t.Fatalf("want: HTTPSigChecker() returns no error; got: %v", err)
			}

			// The original gives no server for these results.
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("HTTPSigChecker() for a %s returned diff (-want,+got):\n%s", tt.name, diff)
			}
		})
	}
}

// A signature that the known key did not make leads to a new fetch of the key.
func TestHTTPSigCheckerRefreshesChangedKey(t *testing.T) {
	oldKey, newKey := newRemoteKey(t), newRemoteKey(t)
	tests := []struct {
		name  string
		saved bool // The old key is on a saved actor, and else in the cache only.
	}{
		{"cached key", false},
		{"key of a saved actor", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setKeyCache(t)
			setLocalActor(t)
			testdb.Open(t)
			testserver.NewProxy(t, remoteActorRoutes(t, signingActorObject(t, newKey)))
			s := newTestSession(t)
			if tt.saved {
				insertAndCommit(t, s, savedActor(t, signingActorObject(t, oldKey), time.Hour))
			} else {
				keyCache.Put(remoteKeyID, oldKey)
			}
			r := signedRequest(t, newKey, http.MethodGet, checkerURL, "")

			got, err := HTTPSigChecker(context.Background(), r, s)
			if err != nil {
				t.Fatalf("want: HTTPSigChecker() returns no error; got: %v", err)
			}

			if !got.HasValidSignature {
				t.Errorf("want: HTTPSigChecker() with a changed %s reports a valid signature; got: false",
					tt.name)
			}
			cached, ok := keyCache.Get(remoteKeyID)
			if !ok || !cached.Pubkey.Equal(newKey.Pubkey) {
				t.Errorf("want: HTTPSigChecker() with a changed %s caches the new key; got: %v", tt.name, cached)
			}
			if !tt.saved {
				return
			}
			// Another session sees only what HTTPSigChecker committed.
			var object ActorObject
			err = newTestSession(t).QueryRow(context.Background(),
				[]any{database.JSON(&object)}, "SELECT ap_actor FROM actor")
			if err != nil {
				t.Fatalf("want: Session.QueryRow() of the actor returns no error; got: %v", err)
			}
			gotPEM, err := object.PublicKeyAsPEM()
			if err != nil {
				t.Fatalf("want: PublicKeyAsPEM() of the saved actor returns no error; got: %v", err)
			}
			if diff := cmp.Diff(publicKeyPEM(t, newKey), gotPEM); diff != "" {
				t.Errorf("HTTPSigChecker() saved a public key with diff (-want,+got):\n%s", diff)
			}
		})
	}
}

// The paths of getPublicKey that HTTPSigChecker does not take in the tests above.
func TestGetPublicKey(t *testing.T) {
	const keyDocumentID = "http://remote.test/keys/alice"
	k := newRemoteKey(t)
	keyDocument, err := json.Marshal(RawObject{
		"type": "Key", "id": keyDocumentID, "owner": remoteActorHTTPID,
		"publicKeyPem": publicKeyPEM(t, k),
	})
	if err != nil {
		t.Fatalf("want: json.Marshal() of the Key document returns no error; got: %v", err)
	}
	otherKey := remoteActorRoutes(t, fetchableActorObject(RawObject{
		"publicKey": map[string]any{
			"id": remoteActorHTTPID + "#other-key", "publicKeyPem": publicKeyPEM(t, k),
		},
	}))
	tests := []struct {
		name         string
		keyID        string
		cached       bool
		saved        bool
		routes       map[string]testserver.Response
		wantRequests []string
		wantErr      bool
	}{
		{name: "cached key", keyID: remoteKeyID, cached: true},
		{name: "key of a saved actor", keyID: remoteKeyID, saved: true},
		{
			name: "Key document", keyID: keyDocumentID,
			routes:       map[string]testserver.Response{"remote.test/keys/alice": {Body: string(keyDocument)}},
			wantRequests: []string{keyDocumentID},
		},
		{
			name: "document with another key", keyID: remoteKeyID, routes: otherKey,
			wantRequests: []string{remoteActorHTTPID}, wantErr: true,
		},
		{
			name: "document without a type", keyID: remoteKeyID,
			routes:       map[string]testserver.Response{remoteActorRoute: {Body: `{}`}},
			wantRequests: []string{remoteActorHTTPID}, wantErr: true,
		},
		{
			// It fetches again with a signature.
			name: "unavailable key", keyID: remoteKeyID,
			routes: map[string]testserver.Response{
				remoteActorRoute: {Status: http.StatusUnauthorized},
			},
			wantRequests: []string{remoteActorHTTPID, remoteActorHTTPID}, wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setKeyCache(t)
			setHTTPSig(t)
			testdb.Open(t)
			proxy := testserver.NewProxy(t, tt.routes)
			s := newTestSession(t)
			if tt.cached {
				keyCache.Put(tt.keyID, k)
			}
			if tt.saved {
				insertAndCommit(t, s, savedActor(t, signingActorObject(t, k), time.Hour))
			}

			got, err := getPublicKey(context.Background(), s, tt.keyID, false)

			if (err != nil) != tt.wantErr {
				t.Fatalf("want: getPublicKey(%q) returns an error: %v; got: %v",
					tt.keyID, tt.wantErr, err)
			}
			if diff := cmp.Diff(tt.wantRequests, proxy.Requests()); diff != "" {
				t.Errorf("getPublicKey(%q) sent requests with diff (-want,+got):\n%s", tt.keyID, diff)
			}
			if tt.wantErr {
				return
			}
			if got.Owner != remoteActorHTTPID || !got.Pubkey.Equal(k.Pubkey) {
				t.Errorf("want: getPublicKey(%q) returns the key of %q; got: a key of %q",
					tt.keyID, remoteActorHTTPID, got.Owner)
			}
		})
	}
}

// The refusals that the ported tests do not give.
func TestEnforceHTTPSig(t *testing.T) {
	refusal := func(status int, detail string) *httperror.ServerError {
		return &httperror.ServerError{Status: status, Detail: detail}
	}
	tests := []struct {
		name string
		info HTTPSigInfo
		want *httperror.ServerError
	}{
		{
			"blocked server", HTTPSigInfo{IsFromBlockedServer: true},
			refusal(http.StatusForbidden, "Blocked"),
		},
		{
			"gone actor", HTTPSigInfo{IsAPActorGone: true},
			refusal(http.StatusAccepted, "Accepted"),
		},
		{
			"unsupported algorithm", HTTPSigInfo{IsUnsupportedAlgorithm: true},
			refusal(http.StatusUnauthorized,
				"Unsupported signature algorithm, must be rsa-sha256 or hs2019"),
		},
		{
			"expired signature", HTTPSigInfo{IsExpired: true},
			refusal(http.StatusUnauthorized, "Signature expired"),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, inboxURL, strings.NewReader("{}"))

			_, err := EnforceHTTPSig(context.Background(), r, tt.info)

			var serverError *httperror.ServerError
			if !errors.As(err, &serverError) {
				t.Fatalf("want: EnforceHTTPSig() returns *httperror.ServerError; got: %v", err)
			}
			if diff := cmp.Diff(tt.want, serverError); diff != "" {
				t.Errorf("EnforceHTTPSig() with a %s returned an error with diff (-want,+got):\n%s",
					tt.name, diff)
			}
		})
	}
}
