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
	"time"

	"github.com/nevkontakte/microblog.go/internal/config"
	"github.com/nevkontakte/microblog.go/internal/httpclient"
	"github.com/nevkontakte/microblog.go/internal/key"
	"github.com/nevkontakte/microblog.go/internal/urlcheck"
)

// RawObject is an ActivityPub object as JSON decodes it: a JSON object whose values are
// string, float64, bool, nil, []any or map[string]any.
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

const (
	FetchErrorTypeTimeout       FetchErrorTypeEnum = "TIMEOUT"
	FetchErrorTypeNotFound      FetchErrorTypeEnum = "NOT_FOUND"
	FetchErrorTypeUnauthorized  FetchErrorTypeEnum = "UNAUTHORIZED"
	FetchErrorTypeInternalError FetchErrorTypeEnum = "INTERNAL_ERROR"
)

// VisibilityEnum is the audience of an object. Its constants hold the names of the members
// of the original, which the database stores. Value gives the value of the member.
type VisibilityEnum string

const (
	VisibilityPublic        VisibilityEnum = "PUBLIC"
	VisibilityUnlisted      VisibilityEnum = "UNLISTED"
	VisibilityFollowersOnly VisibilityEnum = "FOLLOWERS_ONLY"
	VisibilityDirect        VisibilityEnum = "DIRECT"
)

// Value returns the value of the member in the original: "public", "unlisted",
// "followers-only" or "direct". It panics for another VisibilityEnum.
func (v VisibilityEnum) Value() string {
	switch v {
	case VisibilityPublic:
		return "public"
	case VisibilityUnlisted:
		return "unlisted"
	case VisibilityFollowersOnly:
		return "followers-only"
	case VisibilityDirect:
		return "direct"
	default:
		panic(fmt.Sprintf("unknown VisibilityEnum %q", string(v)))
	}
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
			"sharedInbox": config.BaseURL + "/inbox",
		},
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
		// A URL that does not parse, or with an unknown extension, has no media type: nil.
		var mediaType any
		if u, err := url.Parse(*config.Cfg.IconURL); err == nil {
			if t := mime.TypeByExtension(path.Ext(u.Path)); t != "" {
				mediaType = t
			}
		}
		Me["icon"] = RawObject{
			"mediaType": mediaType,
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
		var mediaType any
		if u, err := url.Parse(*config.Cfg.ImageURL); err == nil {
			if t := mime.TypeByExtension(path.Ext(u.Path)); t != "" {
				mediaType = t
			}
		}
		Me["image"] = RawObject{
			"mediaType": mediaType,
			"type":      "Image",
			"url":       *config.Cfg.ImageURL,
		}
	}
	return nil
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
// the body is not a JSON object. It returns the error of urlcheck.CheckURL and the
// transport errors as they are.
func Fetch(ctx context.Context, rawURL string, params map[string]any, disableHTTPSig bool) (RawObject, error) {
	paramsText := "None"
	if params != nil {
		paramsText = fmt.Sprint(params)
	}
	slog.InfoContext(ctx, fmt.Sprintf("Fetching %s (params=%s)", rawURL, paramsText))
	if err := urlcheck.CheckURL(ctx, rawURL); err != nil {
		return nil, err
	}

	client := httpclient.NewClient(5*time.Second, 0, true, true)
	defer client.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, fmt.Errorf("make the GET request for %s: %w", rawURL, err)
	}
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
		return nil, err
	}

	// Special handling for deleted object
	switch resp.StatusCode {
	case 410:
		return nil, &ObjectIsGoneError{&FetchError{URL: rawURL, Resp: resp}}
	case 401, 403:
		return nil, &ObjectUnavailableError{&FetchError{URL: rawURL, Resp: resp}}
	case 404:
		return nil, &ObjectNotFoundError{&FetchError{URL: rawURL, Resp: resp}}
	}

	if !resp.IsSuccess() {
		return nil, &FetchError{URL: rawURL, Resp: resp}
	}

	var obj RawObject
	if err := resp.JSON(&obj); err != nil {
		var syntaxErr *json.SyntaxError
		var typeErr *json.UnmarshalTypeError
		if errors.As(err, &syntaxErr) || errors.As(err, &typeErr) {
			return nil, &NotAnObjectError{URL: rawURL, Resp: resp}
		}
		// The body has bytes that its encoding does not allow. Python raises
		// UnicodeDecodeError here, which is not a JSONDecodeError.
		return nil, fmt.Errorf("decode the body of %s: %w", rawURL, err)
	}
	// TODO(port): valid JSON that is not an object (a list, a string, a number, null) is
	// returned unchanged by the original, and fails later at the callers. RawObject cannot
	// hold it, so it fails here, with NotAnObjectError. Is this earlier failure acceptable?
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
// It returns an error when the recursion is too deep, when there is no payload or when it
// is empty, when the type of the payload is missing or unexpected, and when a value that
// the original reads as a list or as a string has another type.
//
// TODO(port): an item can be an ID (a string) or an object, as GetID accepts both. So the
// result is []any, not []RawObject. Is this the type that the callers need?
func ParseCollection(ctx context.Context, rawURL string, payload RawObject, level, limit int) ([]any, error) {
	if level > 3 {
		return nil, errors.New("recursion limit exceeded")
	}

	// Go through all the pages
	var out []any
	if rawURL != "" {
		var err error
		payload, err = Fetch(ctx, rawURL, nil, false)
		if err != nil {
			return nil, err
		}
	}
	if len(payload) == 0 {
		return nil, errors.New("must at least prove a payload or an URL")
	}

	if !payload.Truthy("type") {
		return nil, fmt.Errorf("Missing type: payload=%v", payload)
	}
	apType, _ := payload["type"].(string)

	if level == 0 && apType != "Collection" && apType != "OrderedCollection" {
		return nil, fmt.Errorf("Unexpected type %v", payload["type"])
	}

	if apType == "Collection" || apType == "OrderedCollection" {
		if value, ok := payload["orderedItems"]; ok {
			// TODO(port): the original returns a value that is not a list as it is, and
			// []any cannot hold it, so this returns an error.
			items, ok := value.([]any)
			if !ok {
				return nil, fmt.Errorf("orderedItems of the collection is not a list: %v", value)
			}
			return items, nil
		}
		if value, ok := payload["items"]; ok {
			// TODO(port): the original returns a value that is not a list as it is, and
			// []any cannot hold it, so this returns an error.
			items, ok := value.([]any)
			if !ok {
				return nil, fmt.Errorf("items of the collection is not a list: %v", value)
			}
			return items, nil
		}
		if first, ok := payload["first"]; ok {
			if firstURL, ok := first.(string); ok {
				items, err := ParseCollection(ctx, firstURL, nil, level+1, limit)
				if err != nil {
					return nil, err
				}
				out = append(out, items...)
			} else {
				// BUG(port): the original raises a TypeError or an AttributeError when
				// first is not an object, and a TypeError when its items are not
				// iterable. It adds the characters of a string and the keys of an
				// object as items.
				var firstPage map[string]any
				switch f := first.(type) {
				case map[string]any:
					firstPage = f
				case RawObject:
					firstPage = f
				default:
					return nil, fmt.Errorf("first is not a URL or an object: %v", first)
				}
				if value, ok := firstPage["orderedItems"]; ok {
					items, ok := value.([]any)
					if !ok {
						return nil, fmt.Errorf("orderedItems of first is not a list: %v", value)
					}
					out = append(out, items...)
				}
				if value, ok := firstPage["items"]; ok {
					items, ok := value.([]any)
					if !ok {
						return nil, fmt.Errorf("items of first is not a list: %v", value)
					}
					out = append(out, items...)
				}
				if RawObject(firstPage).Truthy("next") {
					// BUG(port): the original passes a next that is not a string to fetch,
					// which fails later.
					next, ok := firstPage["next"].(string)
					if !ok {
						return nil, fmt.Errorf("next of first is not a URL: %v", firstPage["next"])
					}
					items, err := ParseCollection(ctx, next, nil, level+1, limit)
					if err != nil {
						return nil, err
					}
					out = append(out, items...)
				}
			}
		}
		return out, nil
	}

	for len(payload) > 0 {
		if apType != "CollectionPage" && apType != "OrderedCollectionPage" {
			return nil, fmt.Errorf("unexpected activity type %v", payload["type"])
		}
		if value, ok := payload["orderedItems"]; ok {
			// BUG(port): the original raises a TypeError when the value is not
			// iterable. It adds the characters of a string and the keys of an object
			// as items.
			items, ok := value.([]any)
			if !ok {
				return nil, fmt.Errorf("orderedItems of the page is not a list: %v", value)
			}
			out = append(out, items...)
		}
		if value, ok := payload["items"]; ok {
			items, ok := value.([]any)
			if !ok {
				return nil, fmt.Errorf("items of the page is not a list: %v", value)
			}
			out = append(out, items...)
		}
		next := payload["next"]
		if next == nil || (limit > 0 && len(out) >= limit) {
			break
		}
		// BUG(port): the original passes a next that is not a string to fetch, which fails
		// later.
		nextURL, ok := next.(string)
		if !ok {
			return nil, fmt.Errorf("next is not a URL: %v", next)
		}
		var err error
		payload, err = Fetch(ctx, nextURL, nil, false)
		if err != nil {
			return nil, err
		}
	}

	return out, nil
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
	var obj map[string]any
	switch o := val.(type) {
	case map[string]any:
		obj = o
	case RawObject:
		obj = o
	}
	if obj != nil {
		// BUG(port): the original raises a KeyError when the object has no id.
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
// an empty list, when there is no "actor", and when GetID fails.
func GetActorID(activity RawObject) (string, error) {
	if value, ok := activity["attributedTo"]; ok {
		attributedTo := AsList(value)
		// BUG(port): the original raises an IndexError for an empty list.
		if len(attributedTo) == 0 {
			return "", fmt.Errorf("No actor in the empty attributedTo of %v", activity)
		}
		return GetID(attributedTo[0])
	}
	// BUG(port): the original raises a KeyError when the activity has no actor.
	actor, ok := activity["actor"]
	if !ok {
		return "", fmt.Errorf("No actor in %v", activity)
	}
	return GetID(actor)
}

// GetObject returns the "object" of activity: the object itself, or the object that its
// ID gives, fetched. It returns an error when there is no "object" and when it is not an
// object or a string. It returns the errors of Fetch as they are.
func GetObject(ctx context.Context, activity RawObject) (RawObject, error) {
	rawActivityObject, ok := activity["object"]
	if !ok {
		return nil, fmt.Errorf("No object in %v", activity)
	}

	switch o := rawActivityObject.(type) {
	case map[string]any:
		return o, nil
	case RawObject:
		return o, nil
	case string:
		return Fetch(ctx, o, nil, false)
	default:
		return nil, fmt.Errorf("Unexpected object %v", o)
	}
}

// GetObjectID returns the ID of the "object" of activity. It returns an error when there
// is no "object", and when GetID fails.
func GetObjectID(activity RawObject) (string, error) {
	object, ok := activity["object"]
	if !ok {
		return "", fmt.Errorf("No object in %v", activity)
	}

	return GetID(object)
}

// WrapObject returns the Create activity of the local actor for the object activity: an
// Update when the object has "updated". It returns an error when the object has no "id"
// or no "published" (or no "updated", for an Update), and when "id" or "updated" is not a
// string.
func WrapObject(activity RawObject) (RawObject, error) {
	// BUG(port): the original raises a KeyError or a TypeError for these values.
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

	// TODO(tsileo): improve Create VS Update with a `update=True` flag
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
// when WrapObject fails.
func WrapObjectIfNeeded(rawObject RawObject) (RawObject, error) {
	// BUG(port): the original raises a KeyError when the object has no type.
	apType, ok := rawObject["type"]
	if !ok {
		return nil, fmt.Errorf("No type in %v", rawObject)
	}
	if apType == "Note" || apType == "Article" || apType == "Question" {
		return WrapObject(rawObject)
	}

	return rawObject, nil
}

// UnwrapActivity returns the "object" of a Create or an Update, and activity for any other
// type. It returns an error when the activity has no "type", when the object is not a JSON
// object, when the actor of the object is not the actor of the activity, and when
// GetActorID fails.
func UnwrapActivity(activity RawObject) (RawObject, error) {
	// FIXME(ts): deprecate this
	// BUG(port): the original raises a KeyError when the activity has no type.
	apType, ok := activity["type"]
	if !ok {
		return nil, fmt.Errorf("No type in %v", activity)
	}
	if apType == "Create" || apType == "Update" {
		// BUG(port): the original raises a TypeError or a KeyError when the object is not
		// a JSON object.
		var unwrappedObject RawObject
		switch o := activity["object"].(type) {
		case map[string]any:
			unwrappedObject = o
		case RawObject:
			unwrappedObject = o
		default:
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

	return activity, nil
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
// the response. It returns the error of urlcheck.CheckURL and the transport errors as they
// are, and an *httpclient.ClientError for a status that is not 2xx.
func Post(ctx context.Context, rawURL string, payload RawObject) (*httpclient.Response, error) {
	slog.InfoContext(ctx, fmt.Sprintf("Posting %s (payload=%v)", rawURL, payload))
	if err := urlcheck.CheckURL(ctx, rawURL); err != nil {
		return nil, err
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
	req.Header.Set("User-Agent", config.UserAgent)
	req.Header.Set("Content-Type", config.APContentType)
	if err := Auth.AuthFlow(req, body); err != nil {
		return nil, fmt.Errorf("sign the POST request for %s: %w", rawURL, err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if err := resp.RaiseForStatus(); err != nil {
		return nil, err
	}
	return resp, nil
}

// PORT STATUS: confidence=medium todos=5
