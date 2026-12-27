// Translated from app/ldsig.py.

package app

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"time"

	"github.com/piprate/json-gold/ld"

	"github.com/nevkontakte/microblog.go/internal/database"
	"github.com/nevkontakte/microblog.go/internal/httpclient"
	"github.com/nevkontakte/microblog.go/internal/key"
)

// documentLoader gets the contexts that the JSON-LD processor names. By default, it
// fetches them from the web (ADR 0071). A test can set a loader that does not use the
// network.
//
// TODO(port): global state from the original (set_document_loader), for a change after parity.
var documentLoader ld.DocumentLoader = networkLoader{}

// networkLoader is the port of _loader and of PyLD's requests_document_loader.
//
// It is not ld.DefaultDocumentLoader, which needs an *http.Client, not the client of the
// port. That loader also reads a local file for a URL that is not http or https, sends a
// different Accept header and refuses each status other than 200.
//
// TODO(port): after parity, fall back to a durable cache or to embedded copies of the
// contexts when the source of a context is down.
type networkLoader struct{}

// LoadDocument fetches the JSON-LD context at the http or https URL u, without a cache. It
// follows redirects, and DocumentURL of the result is the last URL. Document holds the
// types that encoding/json makes. For "https://w3id.org/identity/v1" it fetches a copy on
// raw.githubusercontent.com.
//
// It returns an error when the request fails and when the body is not JSON. It does not
// check the status of the response.
func (networkLoader) LoadDocument(u string) (*ld.RemoteDocument, error) {
	// See https://github.com/digitalbazaar/pyld/issues/133

	// XXX: temp fix/hack is it seems to be down for now
	if u == "https://w3id.org/identity/v1" {
		u = "https://raw.githubusercontent.com/web-payments/web-payments.org" +
			"/master/contexts/identity-v1.jsonld"
	}

	// requests has no timeout, but httpclient.Client needs one: this is the default of
	// httpx.
	client := httpclient.NewClient(5*time.Second, 0, true, true)
	defer client.CloseIdleConnections()
	// ld.DocumentLoader gets no context.Context.
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, u, nil)
	if err != nil {
		return nil, fmt.Errorf("make the GET request for the JSON-LD context %s: %w", u, err)
	}
	req.Header.Set("Accept", "application/ld+json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch the JSON-LD context %s: %w", u, err)
	}
	// BUG(port): the body of an error response is read as the context, because PyLD does not
	// check the status.
	var document any
	if err := resp.JSON(&document); err != nil {
		return nil, fmt.Errorf("decode the JSON-LD context %s: %w", u, err)
	}
	return &ld.RemoteDocument{DocumentURL: resp.URL, Document: document}, nil
}

// optionsHash returns the SHA-256, in hex, of the normalized options of the LD signature
// of doc: the object doc["signature"] without "type", "id" and "signatureValue". It
// returns an error when doc["signature"] is not an object, and when the normalization
// fails. It does not change doc.
func optionsHash(doc RawObject) (string, error) {
	signature, ok := asObject(doc["signature"])
	if !ok {
		return "", fmt.Errorf("hash the options of the signature: the signature is not an object: %v",
			doc["signature"])
	}
	// json-gold reads only the types that encoding/json makes, not a RawObject.
	encoded, err := json.Marshal(signature)
	if err != nil {
		return "", fmt.Errorf("json.Marshal the signature options: %w", err)
	}
	var options map[string]any
	if err := json.Unmarshal(encoded, &options); err != nil {
		return "", fmt.Errorf("json.Unmarshal the signature options: %w", err)
	}
	for _, k := range []string{"type", "id", "signatureValue"} {
		delete(options, k)
	}
	options["@context"] = "https://w3id.org/security/v1"
	opts := ld.NewJsonLdOptions("")
	opts.Algorithm = ld.AlgorithmURDNA2015
	opts.Format = "application/nquads"
	opts.DocumentLoader = documentLoader
	result, err := ld.NewJsonLdProcessor().Normalize(options, opts)
	if err != nil {
		return "", fmt.Errorf("normalize the signature options: %w", err)
	}
	normalized, ok := result.(string)
	if !ok {
		return "", fmt.Errorf("normalize the signature options gave %T, not N-Quads", result)
	}
	h := sha256.Sum256([]byte(normalized))
	return hex.EncodeToString(h[:]), nil
}

// docHash returns the SHA-256, in hex, of the normalized document doc without its
// "signature". It returns an error when the normalization fails. It does not change doc.
func docHash(doc RawObject) (string, error) {
	doc = maps.Clone(doc)
	delete(doc, "signature")
	// json-gold reads only the types that encoding/json makes, not a RawObject.
	encoded, err := json.Marshal(doc)
	if err != nil {
		return "", fmt.Errorf("json.Marshal the document: %w", err)
	}
	var document map[string]any
	if err := json.Unmarshal(encoded, &document); err != nil {
		return "", fmt.Errorf("json.Unmarshal the document: %w", err)
	}
	opts := ld.NewJsonLdOptions("")
	opts.Algorithm = ld.AlgorithmURDNA2015
	opts.Format = "application/nquads"
	opts.DocumentLoader = documentLoader
	result, err := ld.NewJsonLdProcessor().Normalize(document, opts)
	if err != nil {
		return "", fmt.Errorf("normalize the document: %w", err)
	}
	normalized, ok := result.(string)
	if !ok {
		return "", fmt.Errorf("normalize the document gave %T, not N-Quads", result)
	}
	h := sha256.Sum256([]byte(normalized))
	return hex.EncodeToString(h[:]), nil
}

// VerifySignature reports whether the LD signature of doc, doc["signature"], is valid for
// the key that its "creator" names.
//
// It returns false and no error when doc has no "signature", and when the signature does
// not match. It returns an error when doc["signature"] is not an object or has no string
// "creator" or "signatureValue", when it cannot get the key, when the normalization fails,
// and when "signatureValue" is not base64. dbSession looks up the key of a known actor.
func VerifySignature(
	ctx context.Context,
	dbSession *database.Session,
	doc RawObject,
) (bool, error) {
	if _, ok := doc["signature"]; !ok {
		slog.WarnContext(ctx, "The object does contain a signature")
		return false, nil
	}

	options, ok := asObject(doc["signature"])
	if !ok {
		return false, fmt.Errorf("the signature is not an object: %v", doc["signature"])
	}
	keyID, ok := options["creator"].(string)
	if !ok {
		return false, fmt.Errorf("no creator in the signature: %v", options)
	}
	k, err := getPublicKey(ctx, dbSession, keyID, false)
	if err != nil {
		return false, fmt.Errorf("get the public key %s: %w", keyID, err)
	}
	signedOptions, err := optionsHash(doc)
	if err != nil {
		return false, fmt.Errorf("hash the signature options: %w", err)
	}
	signedDoc, err := docHash(doc)
	if err != nil {
		return false, fmt.Errorf("hash the signed document: %w", err)
	}
	toBeSigned := signedOptions + signedDoc
	signature, ok := options["signatureValue"].(string)
	if !ok {
		return false, fmt.Errorf("no signatureValue in the signature of %s", keyID)
	}
	pubkey := k.Pubkey
	if pubkey == nil {
		if k.Privkey == nil {
			return false, fmt.Errorf("no RSA key in the key %s", keyID)
		}
		pubkey = &k.Privkey.PublicKey
	}
	digest := sha256.Sum256([]byte(toBeSigned))
	decoded, err := base64.StdEncoding.DecodeString(signature)
	if err != nil {
		return false, fmt.Errorf("base64 decode the signature of %s: %w", keyID, err)
	}
	return rsa.VerifyPKCS1v15(pubkey, crypto.SHA256, digest[:], decoded) == nil, nil
}

// GenerateSignature signs doc with the private key of k, and puts the LD signature in
// doc["signature"]. It replaces a signature that doc already has. The "creator" of the
// signature is the key "#main-key" of doc["actor"].
//
// It returns an error when doc["actor"] is not a string, when k has no private key, and
// when the normalization or the signing fails.
func GenerateSignature(doc RawObject, k *key.Key) error {
	actor, ok := doc["actor"].(string)
	if !ok {
		return fmt.Errorf("the actor of the document to sign is not a string: %v", doc["actor"])
	}
	options := map[string]any{
		"type":    "RsaSignature2017",
		"creator": actor + "#main-key",
		"created": time.Now().UTC().Truncate(time.Second).Format("2006-01-02T15:04:05Z"),
	}
	doc["signature"] = options
	signedOptions, err := optionsHash(doc)
	if err != nil {
		return fmt.Errorf("hash the new signature options: %w", err)
	}
	signedDoc, err := docHash(doc)
	if err != nil {
		return fmt.Errorf("hash the document to sign: %w", err)
	}
	toBeSigned := signedOptions + signedDoc
	if k.Privkey == nil {
		return fmt.Errorf("sign %s: missing privkey on key", doc["actor"])
	}

	digest := sha256.Sum256([]byte(toBeSigned))
	sig, err := rsa.SignPKCS1v15(rand.Reader, k.Privkey, crypto.SHA256, digest[:])
	if err != nil {
		return fmt.Errorf("sign the document of %s: %w", actor, err)
	}
	options["signatureValue"] = base64.StdEncoding.EncodeToString(sig)
	return nil
}

// PORT STATUS: confidence=medium todos=2
