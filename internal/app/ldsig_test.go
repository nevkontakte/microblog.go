// Tests of app/ldsig.py, translated in ldsig.go. TestLDSignatureRoundTrip is
// test_linked_data_sig of tests/test_ldsig.py. testdata/ldsig_original.json holds a
// document that generate_signature of the original signed (PyLD, with the contexts of
// internal/judge/testdata/jsonld, and a new 2048-bit key), and the public key.

package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/piprate/json-gold/ld"

	"github.com/nevkontakte/microblog.go/internal/key"
	"github.com/nevkontakte/microblog.go/internal/testserver"
)

// capturedLoader reads JSON-LD contexts from the captured copies of the judge (ADR 0071).
type capturedLoader struct{}

// LoadDocument implements ld.DocumentLoader. It knows only the contexts of ASExtendedCtx.
func (capturedLoader) LoadDocument(u string) (*ld.RemoteDocument, error) {
	files := map[string]string{
		"https://www.w3.org/ns/activitystreams": "activitystreams.jsonld",
		"https://w3id.org/security/v1":          "security-v1.jsonld",
	}
	name, ok := files[u]
	if !ok {
		return nil, fmt.Errorf("no captured copy of the context %s", u)
	}
	data, err := os.ReadFile(filepath.Join("..", "judge", "testdata", "jsonld", name))
	if err != nil {
		return nil, fmt.Errorf("read the captured context %s: %w", u, err)
	}
	var document any
	if err := json.Unmarshal(data, &document); err != nil {
		return nil, fmt.Errorf("decode the captured context %s: %w", u, err)
	}
	return &ld.RemoteDocument{DocumentURL: u, Document: document}, nil
}

// setCapturedContexts makes the LD signatures of the test use the captured contexts.
func setCapturedContexts(t testing.TB) {
	t.Helper()
	old := documentLoader
	t.Cleanup(func() { documentLoader = old })
	documentLoader = capturedLoader{}
}

// documentToSign returns a new Create activity of the remote actor.
func documentToSign() RawObject {
	return RawObject{
		"@context": ASExtendedCtx,
		"type":     "Create",
		"actor":    remoteActorID,
		"id":       remoteActorID + "/activity/1",
		"object": map[string]any{
			"type": "Note", "id": remoteActorID + "/note/1", "content": "<p>Hello world!</p>",
		},
	}
}

// originalSignature returns the document that the original signed, and puts its public
// key in the key cache.
func originalSignature(t testing.TB) RawObject {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "ldsig_original.json"))
	if err != nil {
		t.Fatalf("want: os.ReadFile() reads testdata/ldsig_original.json; got: %v", err)
	}
	var fixture struct {
		PublicKeyPEM string    `json:"publicKeyPem"`
		Document     RawObject `json:"document"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatalf("want: json.Unmarshal() of ldsig_original.json returns no error; got: %v", err)
	}
	k := key.NewKey(remoteActorID, remoteActorID+"#main-key")
	if err := k.LoadPub(fixture.PublicKeyPEM); err != nil {
		t.Fatalf("want: Key.LoadPub() of the fixture returns no error; got: %v", err)
	}
	keyCache.Put(k.KeyID(), k)
	return fixture.Document
}

func TestLDSignatureRoundTrip(t *testing.T) {
	setCapturedContexts(t)
	setKeyCache(t)
	k := newRemoteKey(t)
	k.ID = remoteActorID + "#main-key"
	keyCache.Put(k.KeyID(), k)
	doc := documentToSign()

	if err := GenerateSignature(doc, k); err != nil {
		t.Fatalf("want: GenerateSignature() returns no error; got: %v", err)
	}
	signature, ok := AsObject(doc["signature"])
	if !ok {
		t.Fatalf("want: GenerateSignature() adds a signature object; got: %v", doc["signature"])
	}
	for field, want := range map[string]string{"type": "RsaSignature2017", "creator": k.KeyID()} {
		if signature[field] != want {
			t.Errorf("want: GenerateSignature() sets %s to %q; got: %v", field, want, signature[field])
		}
	}
	got, err := VerifySignature(context.Background(), nil, doc)
	if err != nil {
		t.Fatalf("want: VerifySignature() of the signed document returns no error; got: %v", err)
	}
	if !got {
		t.Errorf("want: VerifySignature() of the signed document returns true; got: false")
	}
}

func TestVerifySignatureOfTheOriginal(t *testing.T) {
	setCapturedContexts(t)
	tests := []struct {
		name   string
		change func(doc RawObject)
		want   bool
	}{
		{"unchanged", func(RawObject) {}, true},
		{"changed document", func(doc RawObject) {
			doc["published"] = "2019-05-21T15:51:59Z"
		}, false},
		{"changed options of the signature", func(doc RawObject) {
			doc["signature"].(map[string]any)["created"] = "2019-05-21T15:51:59Z"
		}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setKeyCache(t)
			doc := originalSignature(t)
			tt.change(doc)

			got, err := VerifySignature(context.Background(), nil, doc)
			if err != nil {
				t.Fatalf("want: VerifySignature() returns no error; got: %v", err)
			}
			if got != tt.want {
				t.Errorf("want: VerifySignature() returns %v; got: %v", tt.want, got)
			}
		})
	}
}

func TestVerifySignatureWithoutSignature(t *testing.T) {
	got, err := VerifySignature(context.Background(), nil, documentToSign())
	if err != nil {
		t.Fatalf("want: VerifySignature() without a signature returns no error; got: %v", err)
	}
	if got {
		t.Errorf("want: VerifySignature() without a signature returns false; got: true")
	}
}

func TestVerifySignatureRefuses(t *testing.T) {
	setCapturedContexts(t)
	tests := []struct {
		name   string
		change func(doc RawObject)
	}{
		{"signature is not an object", func(doc RawObject) { doc["signature"] = "x" }},
		{"no creator", func(doc RawObject) {
			delete(doc["signature"].(map[string]any), "creator")
		}},
		{"no signatureValue", func(doc RawObject) {
			delete(doc["signature"].(map[string]any), "signatureValue")
		}},
		{"signatureValue is not base64", func(doc RawObject) {
			doc["signature"].(map[string]any)["signatureValue"] = "!"
		}},
		{"unknown context", func(doc RawObject) { doc["@context"] = "https://remote.test/context" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setKeyCache(t)
			doc := originalSignature(t)
			tt.change(doc)

			if got, err := VerifySignature(context.Background(), nil, doc); err == nil {
				t.Errorf("want: VerifySignature() returns an error; got: %v", got)
			}
		})
	}
}

func TestGenerateSignatureRefuses(t *testing.T) {
	setCapturedContexts(t)
	tests := []struct {
		name    string
		actor   any
		wantErr string
	}{
		{"key without a private key", remoteActorID, "missing privkey"},
		{"actor is not a string", nil, "is not a string"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc := documentToSign()
			doc["actor"] = tt.actor

			err := GenerateSignature(doc, key.NewKey(remoteActorID, remoteActorID+"#main-key"))
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("want: GenerateSignature() returns an error with %q; got: %v", tt.wantErr, err)
			}
		})
	}
}

func TestNetworkLoader(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/redirect":
			http.Redirect(w, r, "/context", http.StatusFound)
		case "/context":
			// The test reads what the client got. An error here is a client that went away.
			_, _ = fmt.Fprintf(w, `{"accept": %q}`, r.Header.Get("Accept"))
		case "/missing":
			// BUG(port): the status is not checked.
			w.WriteHeader(http.StatusNotFound)
			_, _ = fmt.Fprint(w, `{"error": "gone"}`)
		default:
			_, _ = fmt.Fprint(w, "not JSON")
		}
	}))
	t.Cleanup(srv.Close)

	tests := []struct {
		name, path string
		want       *ld.RemoteDocument
		wantErr    bool
	}{
		{
			"redirect", "/redirect",
			&ld.RemoteDocument{
				DocumentURL: srv.URL + "/context",
				Document:    map[string]any{"accept": "application/ld+json"},
			},
			false,
		},
		{
			"error status", "/missing",
			&ld.RemoteDocument{
				DocumentURL: srv.URL + "/missing",
				Document:    map[string]any{"error": "gone"},
			},
			false,
		},
		{"body is not JSON", "/text", nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := networkLoader{}.LoadDocument(srv.URL + tt.path)
			if (err != nil) != tt.wantErr {
				t.Fatalf("want: LoadDocument(%s) returns an error: %v; got: %v", tt.path, tt.wantErr, err)
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("LoadDocument(%s) returned diff (-want,+got):\n%s", tt.path, diff)
			}
		})
	}
}

// The proxy refuses the https request, so the error tells which URL the loader asked for.
func TestNetworkLoaderRewritesTheIdentityContext(t *testing.T) {
	testserver.NewProxy(t, nil)
	const want = "https://raw.githubusercontent.com/web-payments/web-payments.org" +
		"/master/contexts/identity-v1.jsonld"

	_, err := networkLoader{}.LoadDocument("https://w3id.org/identity/v1")
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("want: LoadDocument() of identity/v1 returns an error that names %s; got: %v", want, err)
	}
}
