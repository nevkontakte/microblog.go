// Translated from app/activitypub.py.

// Package app is the port of the app package of the original: the ActivityPub objects,
// the actors, the models, the boxes and the code that the web handlers share.
package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"mime"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/nevkontakte/microblog.go/internal/config"
	"github.com/nevkontakte/microblog.go/internal/httpclient"
	"github.com/nevkontakte/microblog.go/internal/key"
	"github.com/nevkontakte/microblog.go/internal/urlcheck"
)

// RawObject is an ActivityPub object as JSON decodes it: a JSON object whose values are
// string, float64, bool, nil, []any or map[string]any.
//
// TODO(port): after parity, replace the dynamic access to RawObject with types: a type for
// each kind of object (an actor, an activity and so on, as BaseActor does for the actors),
// a type for a collection, and a type that holds an object or a reference to a remote
// object. ParseCollection, GetID and GetObject then need no type assertions. See
// migration/post-parity/activitypub-types.md.
type RawObject map[string]any

// Truthy returns the truth value that Python gives to o[key]. A missing key, nil, false,
// zero, an empty string, an empty list and an empty object are false. All other values
// are true.
func (o RawObject) Truthy(key string) bool {
	switch v := o[key].(type) {
	case nil:
		return false
	case bool:
		return v
	case string:
		return v != ""
	case float64:
		return v != 0
	case int:
		return v != 0
	case []any:
		return len(v) > 0
	case map[string]any:
		return len(v) > 0
	case RawObject:
		return len(v) > 0
	default:
		return true
	}
}

// ASCtx is the JSON-LD context of ActivityStreams.
const ASCtx = "https://www.w3.org/ns/activitystreams"

// ASPublic is the ID of the public audience of ActivityStreams.
const ASPublic = "https://www.w3.org/ns/activitystreams#Public"

// ActorTypes are the types of an ActivityPub actor.
var ActorTypes = []string{"Application", "Group", "Organization", "Person", "Service"}

// ASExtendedCtx is the JSON-LD context of the activities and of the local actor. Its
// values are on the wire, and the LD signatures canonize them, so they stay exact.
var ASExtendedCtx = []any{
	"https://www.w3.org/ns/activitystreams",
	"https://w3id.org/security/v1",
	RawObject{
		// AS ext
		"Hashtag":                   "as:Hashtag",
		"sensitive":                 "as:sensitive",
		"manuallyApprovesFollowers": "as:manuallyApprovesFollowers",
		"alsoKnownAs":               RawObject{"@id": "as:alsoKnownAs", "@type": "@id"},
		"movedTo":                   RawObject{"@id": "as:movedTo", "@type": "@id"},
		// toot
		"toot":        "http://joinmastodon.org/ns#",
		"featured":    RawObject{"@id": "toot:featured", "@type": "@id"},
		"Emoji":       "toot:Emoji",
		"blurhash":    "toot:blurhash",
		"votersCount": "toot:votersCount",
		// schema
		"schema":        "http://schema.org#",
		"PropertyValue": "schema:PropertyValue",
		"value":         "schema:value",
		// ostatus
		"ostatus":      "http://ostatus.org#",
		"conversation": "ostatus:conversation",
	},
}

// FetchError is the error of a fetch that got no usable response.
type FetchError struct {
	URL string
	// Resp is the response that the server gave, or nil when there is none.
	Resp *httpclient.Response
}

// Error gives the URL, and the status and the text of the response when there is one.
func (e *FetchError) Error() string {
	respPart := ""
	if e.Resp != nil {
		respPart = fmt.Sprintf(", got HTTP %d: %s", e.Resp.StatusCode, e.Resp.Text())
	}
	return fmt.Sprintf("Failed to fetch %s%s", e.URL, respPart)
}

// ObjectIsGoneError is the FetchError of a response with status 410.
type ObjectIsGoneError struct {
	*FetchError
}

// Unwrap returns the FetchError, so errors.As matches the parent type.
func (e *ObjectIsGoneError) Unwrap() error {
	return e.FetchError
}

// ObjectNotFoundError is the FetchError of a response with status 404.
type ObjectNotFoundError struct {
	*FetchError
}

// Unwrap returns the FetchError, so errors.As matches the parent type.
func (e *ObjectNotFoundError) Unwrap() error {
	return e.FetchError
}

// ObjectUnavailableError is the FetchError of a response with status 401 or 403.
type ObjectUnavailableError struct {
	*FetchError
}

// Unwrap returns the FetchError, so errors.As matches the parent type.
func (e *ObjectUnavailableError) Unwrap() error {
	return e.FetchError
}

// FetchErrorTypeEnum is the kind of a failed fetch.
type FetchErrorTypeEnum string

// The kinds of a failed fetch.
const (
	FetchErrorTypeTimeout       FetchErrorTypeEnum = "TIMEOUT"
	FetchErrorTypeNotFound      FetchErrorTypeEnum = "NOT_FOUND"
	FetchErrorTypeUnauthorized  FetchErrorTypeEnum = "UNAUTHORIZED"
	FetchErrorTypeInternalError FetchErrorTypeEnum = "INTERNAL_ERROR"
)

// VisibilityEnum is the audience of an object. Its constants hold the names of the members
// of the original, which the database stores and the admin form sends.
type VisibilityEnum string

// The audiences of an object.
const (
	VisibilityPublic        VisibilityEnum = "PUBLIC"
	VisibilityUnlisted      VisibilityEnum = "UNLISTED"
	VisibilityFollowersOnly VisibilityEnum = "FOLLOWERS_ONLY"
	VisibilityDirect        VisibilityEnum = "DIRECT"
)

// Value returns the value of v in the enum of the original, as "public" or
// "followers-only". A VisibilityEnum holds the name of the member, and the value is the
// name in lower case, with "-" for "_".
func (v VisibilityEnum) Value() string {
	return strings.ReplaceAll(strings.ToLower(string(v)), "_", "-")
}

// GetDisplayName returns the text that the forms show for v. It panics for another
// VisibilityEnum.
func (v VisibilityEnum) GetDisplayName() string {
	switch v {
	case VisibilityPublic:
		return "Public - sent to followers and visible on the homepage"
	case VisibilityUnlisted:
		return "Unlisted - like public, but hidden from the homepage"
	case VisibilityFollowersOnly:
		return "Followers only"
	case VisibilityDirect:
		return "Direct - only visible for mentioned actors"
	default:
		panic(fmt.Sprintf("unknown VisibilityEnum %q", string(v)))
	}
}

// Me is the ActivityPub object of the local actor. InitActivityPub sets it.
//
// TODO(port): global state from the original (ME), for a change after parity.
var Me RawObject

// InitActivityPub sets Me from the configuration and the key file. Call it after
// config.Init. It returns an error when the key file cannot be read or parsed.
func InitActivityPub() error {
	localActorSummary, localActorTags := Hashtagify(config.Cfg.Summary)
	localActorMetadata := []any{}
	for _, kv := range config.Cfg.Metadata {
		kvValue, kvTags := Hashtagify(kv.Value)
		localActorMetadata = append(localActorMetadata, RawObject{
			"name":  kv.Key,
			"type":  "PropertyValue",
			"value": kvValue,
		})
		localActorTags = append(localActorTags, kvTags...)
	}

	pubkeyPEM, err := key.GetPubkeyAsPEM(config.KeyPath)
	if err != nil {
		return fmt.Errorf("read the public key of %s: %w", config.KeyPath, err)
	}

	tags := []any{}
	for _, tag := range DedupTags(localActorTags) {
		tags = append(tags, tag)
	}

	Me = RawObject{
		"@context":          ASExtendedCtx,
		"type":              "Person",
		"id":                config.ID,
		"following":         config.BaseURL + "/following",
		"followers":         config.BaseURL + "/followers",
		"featured":          config.BaseURL + "/featured",
		"inbox":             config.BaseURL + "/inbox",
		"outbox":            config.BaseURL + "/outbox",
		"preferredUsername": config.Username,
		"name":              config.Cfg.Name,
		"summary":           localActorSummary,
		"endpoints": RawObject{
			// For compat with servers expecting a sharedInbox...
			// ActivityPub makes sharedInbox optional, and the original names no such server.
			// The field is on the wire, and it is the same URL as inbox.
			"sharedInbox": config.BaseURL + "/inbox",
		},
		// The trailing slash makes url equal to the href of a mention link as a browser
		// serializes it. Mastodon's web client compares the two strings to link a mention to
		// the profile (mastodon/mastodon#42335).
		"url":                       config.ID + "/", // XXX: the path is important for Mastodon compat
		"manuallyApprovesFollowers": config.Cfg.ManuallyApprovesFollowers,
		"attachment":                localActorMetadata,
		"publicKey": RawObject{
			"id":           config.ID + "#main-key",
			"owner":        config.ID,
			"publicKeyPem": pubkeyPEM,
		},
		"tag": tags,
	}

	if config.Cfg.IconURL != nil && *config.Cfg.IconURL != "" {
		Me["icon"] = RawObject{
			"mediaType": guessMediaType(*config.Cfg.IconURL),
			"type":      "Image",
			"url":       *config.Cfg.IconURL,
		}
	}

	if config.AlsoKnownAs != nil && *config.AlsoKnownAs != "" {
		Me["alsoKnownAs"] = []any{*config.AlsoKnownAs}
	}

	if config.MovedTo != nil && *config.MovedTo != "" {
		Me["movedTo"] = *config.MovedTo
	}

	if config.Cfg.ImageURL != nil && *config.Cfg.ImageURL != "" {
		Me["image"] = RawObject{
			"mediaType": guessMediaType(*config.Cfg.ImageURL),
			"type":      "Image",
			"url":       *config.Cfg.ImageURL,
		}
	}
	return nil
}

// guessMediaType is `mimetypes.guess_type(rawURL)[0]`: the media type that the extension
// of the path of rawURL gives. It returns nil, the JSON null of the original, when rawURL
// does not parse or the extension is unknown.
//
// TODO(port): after parity, move this to a helper package, for example internal/media.
func guessMediaType(rawURL string) any {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil
	}
	mediaType := mime.TypeByExtension(path.Ext(u.Path))
	if mediaType == "" {
		return nil
	}
	return mediaType
}

// NotAnObjectError is the error of a fetch whose response is not an ActivityPub object.
// It is not a FetchError.
type NotAnObjectError struct {
	URL string
	// Resp is the response, or nil when the error has none.
	Resp *httpclient.Response
}

// Error gives the URL.
func (e *NotAnObjectError) Error() string {
	return e.URL + " is not an AP activity"
}

// Fetch gets the ActivityPub object at rawURL, signed with the key of the local actor
// unless disableHTTPSig is true. params is the query to add to the URL: nil sends none.
//
// It returns an *ObjectIsGoneError for status 410, an *ObjectUnavailableError for 401 and
// 403, an *ObjectNotFoundError for 404 and a *FetchError for any other status that is not
// 2xx. All four match a *FetchError with errors.As. It returns a *NotAnObjectError when
// the body is not a JSON object. These errors are not wrapped.
//
// It wraps the other errors, so errors.As finds their type: the *urlcheck.InvalidURLError
// of urlcheck.CheckURL when it refuses rawURL, and a transport error (*url.Error) when the
// request fails. A transport error matches httpclient.IsHTTPError.
func Fetch(ctx context.Context, rawURL string, params map[string]any, disableHTTPSig bool) (RawObject, error) {
	slog.InfoContext(ctx, fmt.Sprintf("Fetching %s (params=%v)", rawURL, params))
	if err := urlcheck.CheckURL(ctx, rawURL); err != nil {
		return nil, fmt.Errorf("check the URL to fetch: %w", err)
	}

	client := httpclient.NewClient(5*time.Second, 0, true, true)
	defer client.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, fmt.Errorf("make the GET request for %s: %w", rawURL, err)
	}
	// The signature covers the User-Agent, and Client.Do sets it only after AuthFlow.
	req.Header.Set("User-Agent", config.UserAgent)
	req.Header.Set("Accept", config.APContentType)
	if len(params) > 0 {
		query := req.URL.Query()
		for name, value := range params {
			query.Set(name, fmt.Sprint(value))
		}
		req.URL.RawQuery = query.Encode()
	}
	if !disableHTTPSig {
		if err := Auth.AuthFlow(req, nil); err != nil {
			return nil, fmt.Errorf("sign the GET request for %s: %w", rawURL, err)
		}
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("send the GET request: %w", err)
	}

	// Special handling for deleted object
	switch resp.StatusCode {
	case http.StatusGone:
		return nil, &ObjectIsGoneError{&FetchError{URL: rawURL, Resp: resp}}
	case http.StatusUnauthorized, http.StatusForbidden:
		return nil, &ObjectUnavailableError{&FetchError{URL: rawURL, Resp: resp}}
	case http.StatusNotFound:
		return nil, &ObjectNotFoundError{&FetchError{URL: rawURL, Resp: resp}}
	}

	if !resp.IsSuccess() {
		return nil, &FetchError{URL: rawURL, Resp: resp}
	}

	var obj RawObject
	if err := resp.JSON(&obj); err != nil {
		if errors.As(err, new(*json.SyntaxError)) || errors.As(err, new(*json.UnmarshalTypeError)) {
			return nil, &NotAnObjectError{URL: rawURL, Resp: resp}
		}
		// The body has bytes that its encoding does not allow. Python raises
		// UnicodeDecodeError here, which is not a JSONDecodeError.
		return nil, fmt.Errorf("decode the body of %s: %w", rawURL, err)
	}
	// The original returns valid JSON that is not an object, and its callers fail later.
	// RawObject cannot hold such a value, so Fetch fails here. JSON null gives a nil map.
	if obj == nil {
		return nil, &NotAnObjectError{URL: rawURL, Resp: resp}
	}
	return obj, nil
}

// ParseCollection returns the items of a Collection or an OrderedCollection, with the
// items of all its pages. The collection is the object at rawURL, or payload when rawURL
// is empty. limit stops the reading of pages when the items reach it: 0 means no limit.
// level is the depth of the recursion, 0 for a call from outside.
//
// It returns the errors of Fetch, wrapped, so errors.As finds their type. It returns an
// error when the recursion is too deep, when there is no payload or when it is empty,
// when the type of the payload is missing or unexpected, and when a value that the
// original reads as a list or as a string has another type.
//
// An item is an ID (a string) or an object, so the result is []any.
//
// TODO(port): after parity, return a collection type whose items hold an object or a
// reference to a remote object (see RawObject). The control flow then gets simpler.
func ParseCollection(ctx context.Context, rawURL string, payload RawObject, level, limit int) ([]any, error) {
	if level > 3 {
		return nil, errors.New("recursion limit exceeded")
	}

	if rawURL != "" {
		var err error
		payload, err = Fetch(ctx, rawURL, nil, false)
		if err != nil {
			return nil, fmt.Errorf("fetch the collection %s: %w", rawURL, err)
		}
	}
	if len(payload) == 0 {
		return nil, errors.New("must at least prove a payload or an URL")
	}

	if !payload.Truthy("type") {
		return nil, fmt.Errorf("Missing type: payload=%v", payload)
	}
	// A truthy type of another JSON type, such as a list, is not one of the types below.
	// The original raises an error for it, at level 0 or in the loop.
	apType, ok := payload["type"].(string)
	if !ok {
		return nil, fmt.Errorf("Unexpected type %v, not a string", payload["type"])
	}

	if level == 0 && apType != "Collection" && apType != "OrderedCollection" {
		return nil, fmt.Errorf("Unexpected type %v", payload["type"])
	}

	// Go through all the pages
	var out []any
	if apType == "Collection" || apType == "OrderedCollection" {
		// A collection gives its own items, from orderedItems or else from items. A page
		// gives both (pageItems).
		for _, key := range []string{"orderedItems", "items"} {
			items, found, err := itemList(payload, key)
			if err != nil {
				return nil, fmt.Errorf("read the collection: %w", err)
			}
			if found {
				return items, nil
			}
		}
		if first, ok := payload["first"]; ok {
			if firstURL, ok := first.(string); ok {
				items, err := ParseCollection(ctx, firstURL, nil, level+1, limit)
				if err != nil {
					return nil, fmt.Errorf("parse the first page %s: %w", firstURL, err)
				}
				out = append(out, items...)
			} else {
				firstPage, ok := AsObject(first)
				if !ok {
					return nil, fmt.Errorf("first is not a URL or an object: %v", first)
				}
				items, err := pageItems(firstPage)
				if err != nil {
					return nil, fmt.Errorf("read the first page: %w", err)
				}
				out = append(out, items...)
				if firstPage.Truthy("next") {
					next, ok := firstPage["next"].(string)
					if !ok {
						return nil, fmt.Errorf("next of first is not a URL: %v", firstPage["next"])
					}
					items, err := ParseCollection(ctx, next, nil, level+1, limit)
					if err != nil {
						return nil, fmt.Errorf("parse the next page %s of first: %w", next, err)
					}
					out = append(out, items...)
				}
			}
		}
		return out, nil
	}

	for len(payload) > 0 {
		// BUG(port): the loop tests apType, the type of the first page, and not the type of
		// the page that it fetched last. So it reads a next page of another type as a page.
		if apType != "CollectionPage" && apType != "OrderedCollectionPage" {
			return nil, fmt.Errorf("unexpected activity type %v", payload["type"])
		}
		items, err := pageItems(payload)
		if err != nil {
			return nil, fmt.Errorf("read the page: %w", err)
		}
		out = append(out, items...)
		next := payload["next"]
		if next == nil || (limit > 0 && len(out) >= limit) {
			break
		}
		nextURL, ok := next.(string)
		if !ok {
			return nil, fmt.Errorf("next is not a URL: %v", next)
		}
		payload, err = Fetch(ctx, nextURL, nil, false)
		if err != nil {
			return nil, fmt.Errorf("fetch the next page %s: %w", nextURL, err)
		}
	}

	return out, nil
}

// pageItems returns the "orderedItems" and then the "items" of page, which can have both.
// It returns an error when one of them is not a list.
func pageItems(page RawObject) ([]any, error) {
	var out []any
	for _, key := range []string{"orderedItems", "items"} {
		items, _, err := itemList(page, key)
		if err != nil {
			return nil, fmt.Errorf("read the items of a page: %w", err)
		}
		out = append(out, items...)
	}
	return out, nil
}

// itemList returns the list of items under key of obj ("orderedItems" or "items"), and
// whether obj has key. It returns an error when the value is not a list.
func itemList(obj RawObject, key string) (items []any, found bool, err error) {
	value, found := obj[key]
	if !found {
		return nil, false, nil
	}
	// BUG(port): the spec allows one object or link in place of a list. The original
	// returns such a value as it is from a collection, and adds its keys or characters as
	// items from a page. The port returns an error. Read it as a list of one item.
	items, ok := value.([]any)
	if !ok {
		return nil, true, fmt.Errorf("%s is not a list: %v", key, value)
	}
	return items, true, nil
}

// AsObject returns v as a RawObject when v is a JSON object: a map[string]any, as JSON
// decodes it, or a RawObject, as Go code builds it. It is Python's isinstance(v, dict).
func AsObject(v any) (RawObject, bool) {
	switch o := v.(type) {
	case map[string]any:
		return o, true
	case RawObject:
		return o, true
	default:
		return nil, false
	}
}

// objectItems returns the items of the list object[key] that are objects, as AsList reads
// the list. It skips each other item, such as a link that is an IRI string, and logs a
// warning that names the item as what, as "a tag of the actor". It returns nil when the
// key is missing.
//
// The original keeps such an item, and then fails or shows an empty entry (ADR 0060).
func objectItems(object map[string]any, key, what string) []RawObject {
	value, found := object[key]
	if !found {
		return nil
	}
	var items []RawObject
	for _, item := range AsList(value) {
		obj, ok := AsObject(item)
		if !ok {
			slog.Warn(fmt.Sprintf("Skipped %s that is not an object: %v", what, item))
			continue
		}
		items = append(items, obj)
	}
	return items
}

// AsList returns val when it is a list, and a list of one item, val, otherwise.
func AsList(val any) []any {
	if list, ok := val.([]any); ok {
		return list
	}

	return []any{val}
}

// GetID returns val when it is a string, and its "id" when it is an object. It returns an
// error when the result is not a string, and when the object has no "id".
func GetID(val any) (string, error) {
	if obj, ok := AsObject(val); ok {
		id, ok := obj["id"]
		if !ok {
			return "", fmt.Errorf("No id in %v", obj)
		}
		val = id
	}

	id, ok := val.(string)
	if !ok {
		return "", fmt.Errorf("Invalid ID type: %v", val)
	}

	return id, nil
}

// ObjectVisibility returns the audience of apActivity, from its "to" and "cc" and the
// followers collection of actor.
func ObjectVisibility(apActivity RawObject, actor BaseActor) VisibilityEnum {
	to := []any{}
	if value, ok := apActivity["to"]; ok {
		to = AsList(value)
	}
	cc := []any{}
	if value, ok := apActivity["cc"]; ok {
		cc = AsList(value)
	}
	followers := actor.FollowersCollectionID()
	// BUG(port): the spec also allows "as:Public" and "Public" for the public audience
	// (ActivityPub, section 5.6). The original tests only the full IRI.
	switch {
	case slices.Contains(to, any(ASPublic)):
		return VisibilityPublic
	case slices.Contains(cc, any(ASPublic)):
		return VisibilityUnlisted
	case followers != "" && (slices.Contains(to, any(followers)) || slices.Contains(cc, any(followers))):
		return VisibilityFollowersOnly
	default:
		return VisibilityDirect
	}
}

// GetActorID returns the ID of the first item of the "attributedTo" of activity, or of
// its "actor" when it has no "attributedTo". It returns an error when "attributedTo" is
// an empty list, when there is no "actor", and when GetID fails. The error of GetID is
// wrapped.
func GetActorID(activity RawObject) (string, error) {
	if value, ok := activity["attributedTo"]; ok {
		attributedTo := AsList(value)
		if len(attributedTo) == 0 {
			return "", fmt.Errorf("No actor in the empty attributedTo of %v", activity)
		}
		id, err := GetID(attributedTo[0])
		if err != nil {
			return "", fmt.Errorf("get the ID of the attributedTo: %w", err)
		}
		return id, nil
	}
	actor, ok := activity["actor"]
	if !ok {
		return "", fmt.Errorf("No actor in %v", activity)
	}
	id, err := GetID(actor)
	if err != nil {
		return "", fmt.Errorf("get the ID of the actor: %w", err)
	}
	return id, nil
}

// GetObject returns the "object" of activity: the object itself, or the object that its
// ID gives, fetched. It returns an error when there is no "object" and when it is not an
// object or a string. It returns the errors of Fetch, wrapped, so errors.As finds their
// type.
func GetObject(ctx context.Context, activity RawObject) (RawObject, error) {
	rawActivityObject, ok := activity["object"]
	if !ok {
		return nil, fmt.Errorf("No object in %v", activity)
	}

	if object, ok := AsObject(rawActivityObject); ok {
		return object, nil
	}
	objectID, ok := rawActivityObject.(string)
	if !ok {
		return nil, fmt.Errorf("Unexpected object %v", rawActivityObject)
	}
	object, err := Fetch(ctx, objectID, nil, false)
	if err != nil {
		return nil, fmt.Errorf("fetch the object of the activity: %w", err)
	}
	return object, nil
}

// GetObjectID returns the ID of the "object" of activity. It returns an error when there
// is no "object", and when GetID fails. The error of GetID is wrapped.
func GetObjectID(activity RawObject) (string, error) {
	object, ok := activity["object"]
	if !ok {
		return "", fmt.Errorf("No object to get the ID of in %v", activity)
	}

	id, err := GetID(object)
	if err != nil {
		return "", fmt.Errorf("get the ID of the object: %w", err)
	}
	return id, nil
}

// WrapObject returns the Create activity of the local actor for the object activity: an
// Update when the object has "updated". It returns an error when the object has no "id"
// or no "published" (or no "updated", for an Update), and when "id" or "updated" is not a
// string.
func WrapObject(activity RawObject) (RawObject, error) {
	id, ok := activity["id"].(string)
	if !ok {
		return nil, fmt.Errorf("No string id in %v", activity)
	}
	published, ok := activity["published"]
	if !ok {
		return nil, fmt.Errorf("No published in %v", activity)
	}
	to, ok := activity["to"]
	if !ok {
		to = []any{}
	}
	cc, ok := activity["cc"]
	if !ok {
		cc = []any{}
	}

	// TODO(nevkontakte): improve Create VS Update with a `update=True` flag
	if updatedValue, ok := activity["updated"]; ok {
		updated, ok := updatedValue.(string)
		if !ok {
			return nil, fmt.Errorf("Updated is not a string in %v", activity)
		}
		return RawObject{
			"@context":  ASExtendedCtx,
			"actor":     config.ID,
			"to":        to,
			"cc":        cc,
			"id":        id + "/update_activity/" + updated,
			"object":    RemoveContext(activity),
			"published": published,
			"updated":   updated,
			"type":      "Update",
		}, nil
	}
	return RawObject{
		"@context":  ASExtendedCtx,
		"actor":     config.ID,
		"to":        to,
		"cc":        cc,
		"id":        id + "/activity",
		"object":    RemoveContext(activity),
		"published": published,
		"type":      "Create",
	}, nil
}

// WrapObjectIfNeeded returns WrapObject(rawObject) for a Note, an Article and a Question,
// and rawObject for any other type. It returns an error when the object has no "type", and
// when WrapObject fails. The error of WrapObject is wrapped.
func WrapObjectIfNeeded(rawObject RawObject) (RawObject, error) {
	apType, ok := rawObject["type"]
	if !ok {
		return nil, fmt.Errorf("No type in the object to wrap %v", rawObject)
	}
	if apType == "Note" || apType == "Article" || apType == "Question" {
		activity, err := WrapObject(rawObject)
		if err != nil {
			return nil, fmt.Errorf("wrap the %v object: %w", apType, err)
		}
		return activity, nil
	}

	return rawObject, nil
}

// UnwrapActivity returns the "object" of a Create or an Update, and activity for any other
// type. It returns an error when the activity has no "type", when the object is not a JSON
// object, when the actor of the object is not the actor of the activity, and when
// GetActorID fails. The error of GetActorID is wrapped.
func UnwrapActivity(activity RawObject) (RawObject, error) {
	// FIXME(nevkontakte): deprecate this
	apType, ok := activity["type"]
	if !ok {
		return nil, fmt.Errorf("No type in the activity to unwrap %v", activity)
	}
	if apType != "Create" && apType != "Update" {
		return activity, nil
	}

	unwrappedObject, ok := AsObject(activity["object"])
	if !ok {
		return nil, fmt.Errorf("Unwrapped object is not an object in %v", activity)
	}

	// Sanity check, ensure the wrapped object actor matches the activity
	objectActorID, err := GetActorID(unwrappedObject)
	if err != nil {
		return nil, fmt.Errorf("get the actor of the unwrapped object of %v: %w", activity, err)
	}
	activityActorID, err := GetActorID(activity)
	if err != nil {
		return nil, fmt.Errorf("get the actor of the activity %v: %w", activity, err)
	}
	if objectActorID != activityActorID {
		return nil, fmt.Errorf("Unwrapped object actor does not match activity: %v", activity)
	}
	return unwrappedObject, nil
}

// RemoveContext returns rawObject without its "@context". It returns rawObject itself when
// it has no "@context", and a copy otherwise.
func RemoveContext(rawObject RawObject) RawObject {
	if _, ok := rawObject["@context"]; !ok {
		return rawObject
	}
	a := maps.Clone(rawObject)
	delete(a, "@context")
	return a
}

// Post sends payload as JSON to rawURL, signed with the key of the local actor. It returns
// the response, which has a 2xx status.
//
// It wraps its errors, so errors.As finds their type: the *urlcheck.InvalidURLError of
// urlcheck.CheckURL when it refuses rawURL, a transport error (*url.Error) when the request
// fails, and an *httpclient.ClientError for a status that is not 2xx. The last two match
// httpclient.IsHTTPError.
func Post(ctx context.Context, rawURL string, payload RawObject) (*httpclient.Response, error) {
	slog.InfoContext(ctx, fmt.Sprintf("Posting %s (payload=%v)", rawURL, payload))
	if err := urlcheck.CheckURL(ctx, rawURL); err != nil {
		return nil, fmt.Errorf("check the URL to post to: %w", err)
	}

	// encoding/json writes the same values as Python's json.dumps in other bytes (ADR 0035).
	var encoded bytes.Buffer
	encoder := json.NewEncoder(&encoded)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(payload); err != nil {
		return nil, fmt.Errorf("encode the payload for %s: %w", rawURL, err)
	}
	// Encode ends the text with a newline, which httpx does not send.
	body := bytes.TrimSuffix(encoded.Bytes(), []byte("\n"))

	client := httpclient.NewClient(5*time.Second, 0, false, true)
	defer client.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rawURL, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("make the POST request for %s: %w", rawURL, err)
	}
	// The signature covers the User-Agent, and Client.Do sets it only after AuthFlow.
	req.Header.Set("User-Agent", config.UserAgent)
	req.Header.Set("Content-Type", config.APContentType)
	if err := Auth.AuthFlow(req, body); err != nil {
		return nil, fmt.Errorf("sign the POST request for %s: %w", rawURL, err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("send the POST request: %w", err)
	}
	if err := resp.RaiseForStatus(); err != nil {
		return nil, fmt.Errorf("check the status of the response from %s: %w", rawURL, err)
	}
	return resp, nil
}

// PORT STATUS: confidence=medium todos=4
