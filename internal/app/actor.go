// Translated from app/actor.py.

package app

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"slices"
	"strings"
	"time"

	"golang.org/x/crypto/blake2b"

	"github.com/nevkontakte/microblog.go/internal/config"
	"github.com/nevkontakte/microblog.go/internal/database"
	"github.com/nevkontakte/microblog.go/internal/datetime"
	"github.com/nevkontakte/microblog.go/internal/httpclient"
	"github.com/nevkontakte/microblog.go/internal/media"
	"github.com/nevkontakte/microblog.go/internal/text"
)

// handleOf returns the handle of the actor of the ActivityPub object rawActor, in the
// form "@user@host". The handle is the subject of the WebFinger document of the actor
// when the server gives one, and else it comes from the ID and the user name.
//
// It returns an error when rawActor has no usable ID or user name, and the context error
// when ctx is done. A failed WebFinger lookup is not an error.
func handleOf(ctx context.Context, rawActor RawObject) (string, error) {
	apID, err := GetID(rawActor["id"])
	if err != nil {
		return "", fmt.Errorf("get the ID of the actor for its handle: %w", err)
	}
	domain, err := url.Parse(apID)
	if err != nil {
		return "", fmt.Errorf("Invalid actor ID %s: %w", apID, err)
	}
	host := text.PyLower(domain.Hostname())
	if host == "" {
		return "", fmt.Errorf("Invalid actor ID %s", apID)
	}

	// The original formats any value of preferredUsername (None gives "@None@host"), and
	// fails only when the key is missing. The port also refuses a value that is not a
	// string.
	username, ok := rawActor["preferredUsername"].(string)
	if !ok {
		return "", fmt.Errorf("actor %s: preferredUsername is not a string: %v",
			apID, rawActor["preferredUsername"])
	}
	handle := "@" + username + "@" + host

	// TODO: cleanup this
	// Next, check for custom webfinger domains
	var resp *httpclient.Response
	client := httpclient.NewClient(5*time.Second, 0, true, true)
	defer client.CloseIdleConnections()
	// The original iterates over a set, whose order changes from one process to the
	// next. The port always tries HTTPS first.
	// BUG(port): the URLs come from the ID of a remote actor, and nothing checks them as
	// urlcheck.CheckURL does, so the server can be made to send requests to private hosts.
	// TODO(port): after parity, look up the handle with webfinger.Webfinger, which checks
	// each URL and ignores a response with an error status.
	for _, webfingerURL := range []string{
		"https://" + host + "/.well-known/webfinger",
		"http://" + host + "/.well-known/webfinger",
	} {
		slog.InfoContext(ctx, "Webfinger "+handle+" at "+webfingerURL)
		params := url.Values{"resource": {"acct:" + handle[1:]}}
		r, err := client.Get(ctx, webfingerURL, params)
		if err != nil {
			// A done ctx ends the lookup. The original calls a synchronous httpx.get,
			// which a cancellation cannot stop, so the port differs only in when it stops.
			if ctx.Err() != nil {
				return "", fmt.Errorf("webfinger %s at %s: %w", handle, webfingerURL, err)
			}
			slog.ErrorContext(ctx, "Failed to webfinger "+handle, "error", err)
			continue
		}
		// As in the original, a response with an error status stays in resp.
		resp = r
		if err := r.RaiseForStatus(); err != nil {
			slog.ErrorContext(ctx, "Failed to webfinger "+handle, "error", err)
			continue
		}
		break
	}

	if resp == nil {
		return handle, nil
	}
	subject, err := webfingerSubject(resp)
	if err != nil {
		slog.ErrorContext(ctx, "Failed to parse webfinger response for "+handle, "error", err)
		return handle, nil
	}
	// BUG(port): the subject is not verified. The server of the actor can give the actor
	// the handle of an account on another server, also in a response with an error status.
	if strings.HasPrefix(subject, "acct:") {
		return "@" + strings.TrimPrefix(subject, "acct:"), nil
	}
	return handle, nil
}

// webfingerSubject returns the subject of the WebFinger document in resp, or "" when the
// document has none. It returns an error when the body is not a JSON object, or when the
// subject is not a string.
//
// TODO(port): after parity, move the lookup of the handle into the package webfinger.
func webfingerSubject(resp *httpclient.Response) (string, error) {
	var document any
	if err := resp.JSON(&document); err != nil {
		return "", fmt.Errorf("decode the webfinger response: %w", err)
	}
	object, ok := document.(map[string]any)
	if !ok {
		return "", fmt.Errorf("the webfinger response is not a JSON object: %v", document)
	}
	value, found := object["subject"]
	if !found {
		return "", nil
	}
	subject, ok := value.(string)
	if !ok {
		return "", fmt.Errorf("the webfinger subject is not a string: %v", value)
	}
	return subject, nil
}

// BaseActor is an actor: the local actor, a remote actor (RemoteActor) or a saved actor
// (the model Actor). It is the base class Actor of the original. A nil BaseActor is the
// None of an `Actor | None`.
//
// TODO(port): after parity, revisit the split between the model Actor and the logic of
// an actor. The original puts both in one class, so three fields of the model need the
// suffix Column (ADR 0057).
type BaseActor interface {
	// APActor returns the ActivityPub object of the actor.
	APActor() RawObject
	// APID returns the ID of the actor.
	APID() string
	// APType returns the type of the actor, one of ActorTypes.
	APType() string
	// Handle returns the handle of the actor, in the form "@user@host".
	Handle() string
	// IsFromDB reports whether the actor is a saved actor.
	IsFromDB() bool
	// Server returns the host name of the ID of the actor, in lower case.
	Server() string

	// Name returns the name of the actor, or "" when it has none.
	Name() string
	// Summary returns the summary of the actor, an HTML text, or "" when it has none.
	Summary() string
	// URL returns the profile URL of the actor, or its ID when it has no URL. It returns
	// an error when the actor has no URL and its ID is not a string.
	URL() (string, error)
	// PreferredUsername returns the user name of the actor, without the host. It returns
	// an error when the actor has no user name.
	PreferredUsername() (string, error)
	// DisplayName returns the name of the actor, or its user name when it has no name. It
	// returns the error of PreferredUsername.
	DisplayName() (string, error)
	// InboxURL returns the URL of the inbox of the actor. It returns an error when the
	// actor has no inbox.
	InboxURL() (string, error)
	// OutboxURL returns the URL of the outbox of the actor. It returns an error when the
	// actor has no outbox.
	OutboxURL() (string, error)
	// SharedInboxURL returns the URL of the shared inbox of the server of the actor, or
	// the inbox of the actor when the server has no shared inbox. It returns an error
	// when "endpoints" is not an object, and the error of InboxURL.
	SharedInboxURL() (string, error)
	// IconURL returns the URL of the avatar of the actor, or "" when it has none. It
	// returns an error when the icon of the object is not a JSON object.
	IconURL() (string, error)
	// IconMediaType returns the media type of the avatar of the actor, or "" when it has
	// none. It returns an error when the icon of the object is not a JSON object.
	IconMediaType() (string, error)
	// ImageURL returns the URL of the header image of the actor, or "" when it has none.
	// It returns an error when the image of the object is not a JSON object.
	ImageURL() (string, error)
	// PublicKeyAsPEM returns the public key of the actor, in PEM format. It returns an
	// error when the actor has no public key.
	PublicKeyAsPEM() (string, error)
	// PublicKeyID returns the ID of the public key of the actor. It returns an error when
	// the actor has no public key.
	PublicKeyID() (string, error)
	// ProxiedIconURL returns the URL of the avatar through the media proxy, or the URL of
	// the default avatar. It returns the error of IconURL.
	ProxiedIconURL() (string, error)
	// ResizedIconURL returns the URL of the avatar through the media proxy, resized to
	// 50 pixels, or the URL of the default avatar. It returns the error of IconURL.
	ResizedIconURL() (string, error)
	// Tags returns the tags of the actor: hashtags, mentions and emoji. It skips a tag
	// that is not an object, and logs a warning.
	Tags() []RawObject
	// FollowersCollectionID returns the ID of the followers collection of the actor, or
	// "" when it has none.
	FollowersCollectionID() string
	// Attachments returns the attachments of the actor: the metadata of its profile. It
	// skips an attachment that is not an object, and logs a warning.
	Attachments() []RawObject
	// MovedTo returns the ID of the actor that this actor moved to, or "" when it did
	// not move.
	MovedTo() string
}

// ActorObject is the ActivityPub object of an actor. Its methods are the properties of
// the base class Actor of the original that only read the object. RemoteActor and the
// model Actor embed it, as their Python classes inherit from Actor.
//
// The properties that RemoteActor and the model Actor define in another way are not
// here: APActor, APID, APType, Handle, IsFromDB and Server. The model Actor reads them
// from its columns.
type ActorObject RawObject

// Name implements BaseActor.Name.
func (o ActorObject) Name() string {
	name, _ := o["name"].(string)
	return name
}

// Summary implements BaseActor.Summary.
func (o ActorObject) Summary() string {
	summary, _ := o["summary"].(string)
	return summary
}

// URL implements BaseActor.URL.
func (o ActorObject) URL() (string, error) {
	// The spec also allows a list or an object as "url". The original returns it, its
	// templates write it into a link, and ActorHash fails on it. The port gives the ID.
	// TODO(port): after parity, read a "url" that is a Link object or a list, as the spec
	// allows.
	if u, ok := o["url"].(string); ok && u != "" {
		return u, nil
	}
	id, ok := o["id"].(string)
	if !ok {
		// BUG(port): as in the original, an actor without "url" and "id" gives a 500.
		return "", fmt.Errorf("get the URL of the actor: no url, and id %v is not a string",
			o["id"])
	}
	return id, nil
}

// PreferredUsername implements BaseActor.PreferredUsername.
func (o ActorObject) PreferredUsername() (string, error) {
	username, ok := o["preferredUsername"].(string)
	if !ok {
		// BUG(port): as in the original, an actor without "preferredUsername" gives a 500.
		return "", fmt.Errorf("get the user name of the actor: %v is not a string",
			o["preferredUsername"])
	}
	return username, nil
}

// DisplayName implements BaseActor.DisplayName.
func (o ActorObject) DisplayName() (string, error) {
	if o.Name() != "" {
		return o.Name(), nil
	}
	username, err := o.PreferredUsername()
	if err != nil {
		return "", fmt.Errorf("get the display name of the actor: %w", err)
	}
	return username, nil
}

// InboxURL implements BaseActor.InboxURL.
func (o ActorObject) InboxURL() (string, error) {
	inbox, ok := o["inbox"].(string)
	if !ok {
		// BUG(port): as in the original, an actor without "inbox" gives a 500.
		return "", fmt.Errorf("get the inbox of the actor: %v is not a string", o["inbox"])
	}
	return inbox, nil
}

// OutboxURL implements BaseActor.OutboxURL.
func (o ActorObject) OutboxURL() (string, error) {
	outbox, ok := o["outbox"].(string)
	if !ok {
		// BUG(port): as in the original, an actor without "outbox" gives a 500.
		return "", fmt.Errorf("get the outbox of the actor: %v is not a string", o["outbox"])
	}
	return outbox, nil
}

// SharedInboxURL implements BaseActor.SharedInboxURL.
func (o ActorObject) SharedInboxURL() (string, error) {
	if value, found := o["endpoints"]; found {
		endpoints, ok := asObject(value)
		if !ok {
			// BUG(port): as in the original, "endpoints" that is not an object gives a
			// 500.
			return "", fmt.Errorf("get the shared inbox of the actor: endpoints %v is not "+
				"an object", value)
		}
		if sharedInbox, ok := endpoints["sharedInbox"].(string); ok && sharedInbox != "" {
			return sharedInbox, nil
		}
	}
	inbox, err := o.InboxURL()
	if err != nil {
		return "", fmt.Errorf("get the shared inbox of the actor: %w", err)
	}
	return inbox, nil
}

// IconURL implements BaseActor.IconURL.
func (o ActorObject) IconURL() (string, error) {
	if !RawObject(o).Truthy("icon") {
		return "", nil
	}
	icon, ok := asObject(o["icon"])
	if !ok {
		// BUG(port): as in the original, a truthy "icon" that is not an object gives a 500.
		return "", fmt.Errorf("read the url of the icon: icon is not an object: %v",
			o["icon"])
	}
	value, _ := icon["url"].(string)
	return value, nil
}

// IconMediaType implements BaseActor.IconMediaType.
func (o ActorObject) IconMediaType() (string, error) {
	if !RawObject(o).Truthy("icon") {
		return "", nil
	}
	icon, ok := asObject(o["icon"])
	if !ok {
		// BUG(port): as in the original, a truthy "icon" that is not an object gives a 500.
		return "", fmt.Errorf("read the mediaType of the icon: icon is not an object: %v",
			o["icon"])
	}
	value, _ := icon["mediaType"].(string)
	return value, nil
}

// ImageURL implements BaseActor.ImageURL.
func (o ActorObject) ImageURL() (string, error) {
	if !RawObject(o).Truthy("image") {
		return "", nil
	}
	image, ok := asObject(o["image"])
	if !ok {
		// BUG(port): as in the original, a truthy "image" that is not an object gives a 500.
		return "", fmt.Errorf("read the url of the image: image is not an object: %v",
			o["image"])
	}
	value, _ := image["url"].(string)
	return value, nil
}

// PublicKeyAsPEM implements BaseActor.PublicKeyAsPEM.
func (o ActorObject) PublicKeyAsPEM() (string, error) {
	publicKey, _ := asObject(o["publicKey"])
	value, ok := publicKey["publicKeyPem"].(string)
	if !ok {
		// BUG(port): as in the original, an actor without "publicKey.publicKeyPem" gives
		// a 500.
		return "", fmt.Errorf("get the public key of the actor: no string publicKeyPem: %v",
			o["publicKey"])
	}
	return value, nil
}

// PublicKeyID implements BaseActor.PublicKeyID.
func (o ActorObject) PublicKeyID() (string, error) {
	publicKey, _ := asObject(o["publicKey"])
	value, ok := publicKey["id"].(string)
	if !ok {
		// BUG(port): as in the original, an actor without "publicKey.id" gives a 500.
		return "", fmt.Errorf("get the ID of the public key of the actor: no string id: %v",
			o["publicKey"])
	}
	return value, nil
}

// ProxiedIconURL implements BaseActor.ProxiedIconURL.
func (o ActorObject) ProxiedIconURL() (string, error) {
	iconURL, err := o.IconURL()
	if err != nil {
		return "", fmt.Errorf("get the icon URL for the proxied icon: %w", err)
	}
	if iconURL != "" {
		return media.ProxiedMediaURL(iconURL), nil
	}
	return config.BaseURL + "/static/nopic.png", nil
}

// ResizedIconURL implements BaseActor.ResizedIconURL.
func (o ActorObject) ResizedIconURL() (string, error) {
	iconURL, err := o.IconURL()
	if err != nil {
		return "", fmt.Errorf("get the icon URL for the resized icon: %w", err)
	}
	if iconURL != "" {
		return media.ResizedMediaURL(iconURL, media.SizeIcon), nil
	}
	return config.BaseURL + "/static/nopic.png", nil
}

// Tags implements BaseActor.Tags.
func (o ActorObject) Tags() []RawObject {
	return objectItems(o, "tag", "a tag of the actor")
}

// FollowersCollectionID implements BaseActor.FollowersCollectionID.
func (o ActorObject) FollowersCollectionID() string {
	followers, _ := o["followers"].(string)
	return followers
}

// Attachments implements BaseActor.Attachments.
func (o ActorObject) Attachments() []RawObject {
	return objectItems(o, "attachment", "an attachment of the actor")
}

// MovedTo implements BaseActor.MovedTo.
func (o ActorObject) MovedTo() string {
	movedTo, _ := o["movedTo"].(string)
	return movedTo
}

// RemoteActor is an actor that the server knows only from its ActivityPub object: a
// remote actor that is not saved, or the local actor.
type RemoteActor struct {
	ActorObject
	apID   string
	apType string
	handle string
}

var _ BaseActor = (*RemoteActor)(nil)

// NewRemoteActor returns the actor of the ActivityPub object apActor. It returns an
// error when the type of the object is not one of ActorTypes, or when the object has no
// usable ID.
//
// handle is the handle of the actor, in the form "@user@host". When handle is nil,
// NewRemoteActor looks up the handle with WebFinger on the server of the actor. The
// lookup never fails: on an error, the handle comes from the ID and the user name.
func NewRemoteActor(
	ctx context.Context, apActor RawObject, handle *string,
) (*RemoteActor, error) {
	// BUG(port): an actor whose "type" is a list, which ActivityStreams allows, is refused.
	apType, ok := apActor["type"].(string)
	if !ok || !slices.Contains(ActorTypes, apType) {
		return nil, fmt.Errorf("Unexpected actor type: %v", apActor["type"])
	}
	// The original reads the ID when it uses it. It always reads it first in handleOf,
	// except for the local actor, whose ID comes from the configuration.
	apID, err := GetID(apActor["id"])
	if err != nil {
		return nil, fmt.Errorf("get the ID of the remote actor: %w", err)
	}

	if handle == nil {
		h, err := handleOf(ctx, apActor)
		if err != nil {
			return nil, fmt.Errorf("get the handle of the remote actor: %w", err)
		}
		handle = &h
	}

	actor := &RemoteActor{
		ActorObject: ActorObject(apActor), apID: apID, apType: apType, handle: *handle,
	}
	return actor, nil
}

// APActor implements BaseActor.APActor.
func (a *RemoteActor) APActor() RawObject {
	return RawObject(a.ActorObject)
}

// APID implements BaseActor.APID.
func (a *RemoteActor) APID() string {
	return a.apID
}

// APType implements BaseActor.APType.
func (a *RemoteActor) APType() string {
	return a.apType
}

// Handle implements BaseActor.Handle.
func (a *RemoteActor) Handle() string {
	return a.handle
}

// IsFromDB implements BaseActor.IsFromDB.
func (a *RemoteActor) IsFromDB() bool {
	return false
}

// Server implements BaseActor.Server.
func (a *RemoteActor) Server() string {
	u, err := url.Parse(a.APID())
	if err != nil {
		// urlparse never fails, and gives no host for such an ID.
		return ""
	}
	return text.PyLower(u.Hostname())
}

// LocalActor is the actor of this server. InitLocalActor sets it.
//
// TODO(port): global state from the original (LOCAL_ACTOR), for a change after parity.
var LocalActor *RemoteActor

// InitLocalActor sets LocalActor from the ActivityPub object of the local actor and the
// configuration. It returns the error of NewRemoteActor. Call it after the ActivityPub
// object of the local actor is set.
func InitLocalActor(ctx context.Context) error {
	handle := "@" + config.Username + "@" + config.WebfingerDomain
	actor, err := NewRemoteActor(ctx, Me, &handle)
	if err != nil {
		return fmt.Errorf("make the local actor: %w", err)
	}
	LocalActor = actor
	return nil
}

// SaveActor saves the actor of the ActivityPub object apActor, and returns the saved
// row. It does not commit.
//
// It returns an error when the type of the object is not one of ActorTypes, and the
// errors of handleOf and of the database.
func SaveActor(
	ctx context.Context, dbSession *database.Session, apActor RawObject,
) (*Actor, error) {
	// BUG(port): an actor whose "type" is a list, which ActivityStreams allows, is refused.
	apType, ok := apActor["type"].(string)
	if !ok || !slices.Contains(ActorTypes, apType) {
		// BUG(port): the message gives the result of the test, always True, and not the type.
		return nil, fmt.Errorf("Invalid type %v for actor %v", true, apActor)
	}

	apID, err := GetID(apActor["id"])
	if err != nil {
		return nil, fmt.Errorf("get the ID of the actor to save: %w", err)
	}
	handle, err := handleOf(ctx, apActor)
	if err != nil {
		return nil, fmt.Errorf("get the handle of the actor to save: %w", err)
	}
	actor := &Actor{
		APIDColumn:   apID,
		ActorObject:  ActorObject(apActor),
		APTypeColumn: apType,
		HandleColumn: &handle,
	}
	// BUG(port): as in the original, the insert fails when an actor with the same ID is
	// saved. A caller that does not look for the ID first, such as the recipients of an
	// outbox object (boxes.py:929-931), fails for an object whose ID differs from its URL.
	if err := dbSession.Insert(ctx, actor); err != nil {
		return nil, fmt.Errorf("insert the actor %s: %w", apID, err)
	}
	err = dbSession.QueryRow(ctx,
		[]any{
			&actor.ID, database.Time(&actor.CreatedAt), database.Time(&actor.UpdatedAt),
			&actor.APIDColumn, database.JSON(&actor.ActorObject), &actor.APTypeColumn,
			&actor.HandleColumn, &actor.IsBlocked, &actor.IsDeleted,
			&actor.AreAnnouncesHiddenFromStream,
		},
		"SELECT actor.id, actor.created_at, actor.updated_at, actor.ap_id, actor.ap_actor, "+
			"actor.ap_type, actor.handle, actor.is_blocked, actor.is_deleted, "+
			"actor.are_announces_hidden_from_stream FROM actor WHERE actor.id = ?",
		actor.ID)
	if err != nil {
		return nil, fmt.Errorf("refresh the actor %s: %w", apID, err)
	}
	return actor, nil
}

// FetchActor returns the saved actor with the ID actorID. It refreshes an actor that was
// updated more than 24 hours ago; when the refresh fails, it returns the saved actor.
// When the actor is not saved and saveIfNotFound is true, it fetches and saves the actor.
// It does not commit.
//
// It returns an *ObjectNotFoundError when the saved actor is deleted, or when the actor
// is not saved and saveIfNotFound is false. It returns an error for the ID of the local
// actor, and the errors of Fetch, NewRemoteActor, SaveActor and the database, wrapped.
func FetchActor(
	ctx context.Context, dbSession *database.Session, actorID string, saveIfNotFound bool,
) (*Actor, error) {
	if actorID == LocalActor.APID() {
		return nil, errors.New("local actor should not be fetched")
	}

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
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("query the actor %s: %w", actorID, err)
	}
	if err == nil {
		if existingActor.IsDeleted {
			return nil, &ObjectNotFoundError{&FetchError{URL: actorID + " was deleted"}}
		}

		if datetime.Now().Sub(datetime.AsUTC(existingActor.UpdatedAt)) <= 24*time.Hour {
			return existingActor, nil
		}
		slog.InfoContext(ctx, fmt.Sprintf("Refreshing actor_id=%q last updated %v",
			actorID, existingActor.UpdatedAt))
		if err := refreshActor(ctx, dbSession, existingActor, actorID); err != nil {
			// The original stops on a cancellation, which is not an Exception.
			if ctx.Err() != nil {
				return nil, fmt.Errorf("refresh the actor %s: %w", actorID, err)
			}
			// If we fail to refresh the actor, return the cached one
			slog.ErrorContext(ctx, "Failed to refresh "+actorID, "error", err)
		}
		return existingActor, nil
	}

	if !saveIfNotFound {
		return nil, &ObjectNotFoundError{&FetchError{URL: actorID}}
	}

	apActor, err := Fetch(ctx, actorID, nil, false)
	if err != nil {
		return nil, fmt.Errorf("fetch the actor %s: %w", actorID, err)
	}
	// Some softwares uses URL when we expect ID or uses a different casing
	// (like Birdsite LIVE) , which mean we may already have it in DB
	apID, err := GetID(apActor)
	if err != nil {
		return nil, fmt.Errorf("get the ID of the fetched actor %s: %w", actorID, err)
	}
	// TODO(port): after parity, refuse an ID on another host than actorID. Now a server
	// can send the document of an actor of another server, and replace its saved key and
	// inbox (as Mastodon's CVE-2024-23832).
	existingActorByURL := &Actor{}
	err = dbSession.QueryRow(ctx,
		[]any{
			&existingActorByURL.ID, database.Time(&existingActorByURL.CreatedAt),
			database.Time(&existingActorByURL.UpdatedAt), &existingActorByURL.APIDColumn,
			database.JSON(&existingActorByURL.ActorObject), &existingActorByURL.APTypeColumn,
			&existingActorByURL.HandleColumn, &existingActorByURL.IsBlocked,
			&existingActorByURL.IsDeleted, &existingActorByURL.AreAnnouncesHiddenFromStream,
		},
		"SELECT actor.id, actor.created_at, actor.updated_at, actor.ap_id, actor.ap_actor, "+
			"actor.ap_type, actor.handle, actor.is_blocked, actor.is_deleted, "+
			"actor.are_announces_hidden_from_stream FROM actor WHERE actor.ap_id = ?",
		apID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("query the fetched actor %s: %w", apID, err)
	}
	if err == nil {
		// Update the actor as we had to fetch it anyway
		ra, err := NewRemoteActor(ctx, apActor, nil)
		if err != nil {
			return nil, fmt.Errorf("make the fetched actor %s: %w", apID, err)
		}
		if err := UpdateActorIfNeeded(ctx, dbSession, existingActorByURL, ra); err != nil {
			return nil, fmt.Errorf("update the fetched actor %s: %w", apID, err)
		}
		return existingActorByURL, nil
	}

	actor, err := SaveActor(ctx, dbSession, apActor)
	if err != nil {
		return nil, fmt.Errorf("save the fetched actor %s: %w", apID, err)
	}
	return actor, nil
}

// refreshActor fetches the actor actorID again, and updates actorInDB with it. It is the
// body of the try block in fetch_actor of the original.
func refreshActor(
	ctx context.Context, dbSession *database.Session, actorInDB *Actor, actorID string,
) error {
	apActor, err := Fetch(ctx, actorID, nil, false)
	if err != nil {
		return fmt.Errorf("fetch the actor %s again: %w", actorID, err)
	}
	ra, err := NewRemoteActor(ctx, apActor, nil)
	if err != nil {
		return fmt.Errorf("make the refreshed actor %s: %w", actorID, err)
	}
	if err := UpdateActorIfNeeded(ctx, dbSession, actorInDB, ra); err != nil {
		return fmt.Errorf("update the refreshed actor %s: %w", actorID, err)
	}
	return nil
}

// UpdateActorIfNeeded copies the object, the handle and the type of ra to actorInDB when
// ActorHash differs, and always sets the update time of actorInDB to now. It writes the
// changed columns, and does not commit. It returns the errors of ActorHash and of the
// database.
func UpdateActorIfNeeded(
	ctx context.Context, dbSession *database.Session, actorInDB *Actor, ra *RemoteActor,
) error {
	// Check if we actually need to udpte the actor in DB
	raHash, err := ActorHash(ra)
	if err != nil {
		return fmt.Errorf("hash the remote actor: %w", err)
	}
	dbHash, err := ActorHash(actorInDB)
	if err != nil {
		return fmt.Errorf("hash the saved actor: %w", err)
	}
	columns := []string{"updated_at"}
	if !bytes.Equal(raHash, dbHash) {
		actorInDB.ActorObject = ra.ActorObject
		handle := ra.Handle()
		actorInDB.HandleColumn = &handle
		actorInDB.APTypeColumn = ra.APType()
		columns = append(columns, "ap_actor", "handle", "ap_type")
	}

	actorInDB.UpdatedAt = datetime.Now()
	if err := dbSession.Update(ctx, actorInDB, columns...); err != nil {
		return fmt.Errorf("update the actor %s: %w", actorInDB.APID(), err)
	}
	return nil
}

// ActorMetadata is the relation between an actor and the local actor.
type ActorMetadata struct {
	// APActorID is the ID of the actor.
	APActorID string
	// IsFollowing reports whether the local actor follows the actor.
	IsFollowing bool
	// IsFollower reports whether the actor follows the local actor.
	IsFollower bool
	// IsFollowRequestSent reports whether the local actor sent a Follow that it did not
	// undo.
	IsFollowRequestSent bool
	// IsFollowRequestRejected reports whether the actor rejected that Follow.
	IsFollowRequestRejected bool
	// OutboxFollowAPID is the ID of that Follow, or nil when there is none.
	OutboxFollowAPID *string
	// InboxFollowAPID is the ID of the Follow of the actor, or nil when the actor does not
	// follow the local actor.
	InboxFollowAPID *string
	// MovedTo is the saved actor that the actor moved to, or nil.
	MovedTo *Actor
	// HasBlockedLocalActor reports whether the actor blocks the local actor.
	HasBlockedLocalActor bool
}

// ActorsMetadata holds the ActorMetadata of each actor, by the ID of the actor.
type ActorsMetadata map[string]ActorMetadata

// GetActorsMetadata returns the metadata of each of actors. It returns an error when a
// database query fails, and the context error when ctx is done. It panics when an actor
// has an empty ID.
func GetActorsMetadata(
	ctx context.Context, dbSession *database.Session, actors []BaseActor,
) (ActorsMetadata, error) {
	apActorIDs := []string{}
	for _, actor := range actors {
		apActorIDs = append(apActorIDs, actor.APID())
	}

	followers := map[string]string{}
	followerRows, err := dbSession.Query(ctx,
		"SELECT follower.ap_actor_id, inbox.ap_id FROM follower "+
			"LEFT OUTER JOIN inbox ON inbox.id = follower.inbox_object_id "+
			"WHERE follower.ap_actor_id IN (SELECT value FROM json_each(?))",
		apActorIDs)
	if err != nil {
		return nil, fmt.Errorf("query the followers: %w", err)
	}
	defer followerRows.Close()
	for followerRows.Next() {
		var apActorID, inboxAPID string
		if err := followerRows.Scan(&apActorID, &inboxAPID); err != nil {
			return nil, fmt.Errorf("scan a follower: %w", err)
		}
		followers[apActorID] = inboxAPID
	}
	if err := followerRows.Err(); err != nil {
		return nil, fmt.Errorf("read the followers: %w", err)
	}

	following := map[string]struct{}{}
	followingRows, err := dbSession.Query(ctx,
		"SELECT following.ap_actor_id FROM following "+
			"WHERE following.ap_actor_id IN (SELECT value FROM json_each(?))",
		apActorIDs)
	if err != nil {
		return nil, fmt.Errorf("query the followed actors: %w", err)
	}
	defer followingRows.Close()
	for followingRows.Next() {
		var apActorID string
		if err := followingRows.Scan(&apActorID); err != nil {
			return nil, fmt.Errorf("scan a followed actor: %w", err)
		}
		following[apActorID] = struct{}{}
	}
	if err := followingRows.Err(); err != nil {
		return nil, fmt.Errorf("read the followed actors: %w", err)
	}

	sentFollowRequests := map[string]string{}
	sentRows, err := dbSession.Query(ctx,
		"SELECT outbox.ap_object, outbox.ap_id FROM outbox WHERE outbox.ap_type = ? "+
			"AND outbox.undone_by_outbox_object_id IS NULL "+
			"AND outbox.activity_object_ap_id IN (SELECT value FROM json_each(?))",
		"Follow", apActorIDs)
	if err != nil {
		return nil, fmt.Errorf("query the sent follow requests: %w", err)
	}
	defer sentRows.Close()
	for sentRows.Next() {
		var apObject RawObject
		var apID string
		if err := sentRows.Scan(database.JSON(&apObject), &apID); err != nil {
			return nil, fmt.Errorf("scan a sent follow request: %w", err)
		}
		object, ok := apObject["object"].(string)
		if !ok {
			return nil, fmt.Errorf("read the sent follow request %s: object is not a string: %v",
				apID, apObject["object"])
		}
		sentFollowRequests[object] = apID
	}
	if err := sentRows.Err(); err != nil {
		return nil, fmt.Errorf("read the sent follow requests: %w", err)
	}

	rejectedFollowRequests := map[string]struct{}{}
	rejectRows, err := dbSession.Query(ctx,
		"SELECT inbox.activity_object_ap_id FROM inbox WHERE inbox.ap_type = ? "+
			"AND inbox.ap_actor_id IN (SELECT value FROM json_each(?))",
		"Reject", apActorIDs)
	if err != nil {
		return nil, fmt.Errorf("query the rejected follow requests: %w", err)
	}
	defer rejectRows.Close()
	for rejectRows.Next() {
		var activityObjectAPID *string
		if err := rejectRows.Scan(&activityObjectAPID); err != nil {
			return nil, fmt.Errorf("scan a rejected follow request: %w", err)
		}
		if activityObjectAPID != nil {
			rejectedFollowRequests[*activityObjectAPID] = struct{}{}
		}
	}
	if err := rejectRows.Err(); err != nil {
		return nil, fmt.Errorf("read the rejected follow requests: %w", err)
	}

	blocks := map[string]struct{}{}
	blockRows, err := dbSession.Query(ctx,
		"SELECT inbox.ap_actor_id FROM inbox WHERE inbox.ap_type = ? "+
			"AND inbox.undone_by_inbox_object_id IS NULL "+
			"AND inbox.ap_actor_id IN (SELECT value FROM json_each(?))",
		"Block", apActorIDs)
	if err != nil {
		return nil, fmt.Errorf("query the blocks: %w", err)
	}
	defer blockRows.Close()
	for blockRows.Next() {
		var apActorID string
		if err := blockRows.Scan(&apActorID); err != nil {
			return nil, fmt.Errorf("scan a block: %w", err)
		}
		blocks[apActorID] = struct{}{}
	}
	if err := blockRows.Err(); err != nil {
		return nil, fmt.Errorf("read the blocks: %w", err)
	}

	idx := ActorsMetadata{}
	for _, actor := range actors {
		apID := actor.APID()
		if apID == "" {
			panic("assertion failed: actor has no ap_id")
		}
		var movedTo *Actor
		if actor.MovedTo() != "" {
			movedTo, err = FetchActor(ctx, dbSession, actor.MovedTo(), false)
			var notFound *ObjectNotFoundError
			switch {
			case err == nil, errors.As(err, &notFound):
				// When the actor is deleted or not saved, movedTo stays nil and nothing
				// is logged, as in the original.
			case ctx.Err() != nil:
				// The original stops on a cancellation, which is not an Exception.
				return nil, fmt.Errorf("fetch the actor %s that %s moved to: %w",
					actor.MovedTo(), apID, err)
			default:
				slog.ErrorContext(ctx, fmt.Sprintf("Failed to fetch actor.moved_to=%q",
					actor.MovedTo()), "error", err)
			}
		}

		_, isFollowing := following[apID]
		inboxFollowAPID, isFollower := followers[apID]
		outboxFollowAPID, isFollowRequestSent := sentFollowRequests[apID]
		_, hasBlockedLocalActor := blocks[apID]
		metadata := ActorMetadata{
			APActorID:            apID,
			IsFollowing:          isFollowing,
			IsFollower:           isFollower,
			IsFollowRequestSent:  isFollowRequestSent,
			MovedTo:              movedTo,
			HasBlockedLocalActor: hasBlockedLocalActor,
		}
		if isFollowRequestSent {
			_, metadata.IsFollowRequestRejected = rejectedFollowRequests[outboxFollowAPID]
			metadata.OutboxFollowAPID = &outboxFollowAPID
		}
		if isFollower {
			metadata.InboxFollowAPID = &inboxFollowAPID
		}
		idx[apID] = metadata
	}
	return idx, nil
}

// ActorHash is used to detect when an actor is updated. It returns the BLAKE2b-256 hash
// of the parts of actor that the server shows or uses.
//
// It returns an error when actor is a saved actor without a handle; when the icon or the
// image is not an object; when the name, the summary, the URL, movedTo, or the URL of the
// icon or the image is set and is not a string; when a PropertyValue attachment has no
// string name and value; and the errors of URL, DisplayName, PublicKeyID and
// PublicKeyAsPEM. Like Attachments, it skips an attachment that is not an object.
func ActorHash(actor BaseActor) ([]byte, error) {
	h, err := blake2b.New256(nil)
	if err != nil {
		// New256 fails only for a key that is too long, and it gets none.
		panic(fmt.Sprintf("make the BLAKE2b hash: %v", err))
	}
	// The Write of a hash.Hash never returns an error.
	h.Write([]byte(actor.APID()))
	// Handle panics for a saved actor without a handle, and the original raises an error,
	// which FetchActor catches.
	if saved, ok := actor.(*Actor); ok && saved.HandleColumn == nil {
		return nil, fmt.Errorf("actor %s has no handle", saved.APIDColumn)
	}
	h.Write([]byte(actor.Handle()))

	if actor.Name() != "" {
		h.Write([]byte(actor.Name()))
	}

	if actor.Summary() != "" {
		h.Write([]byte(actor.Summary()))
	}

	// The methods give "" or the ID for a value of the wrong type. The original raises an
	// error there, which FetchActor catches, so test each value first.
	apActor := actor.APActor()
	// BUG(port): the spec allows a "url" that is a list or an object. An actor with such a
	// value is never refreshed.
	for _, key := range []string{"name", "summary", "url", "movedTo"} {
		if _, ok := apActor[key].(string); !ok && apActor.Truthy(key) {
			return nil, fmt.Errorf("actor %s: %q is not a string: %v",
				actor.APID(), key, apActor[key])
		}
	}

	profileURL, err := actor.URL()
	if err != nil {
		return nil, fmt.Errorf("hash the URL of the actor %s: %w", actor.APID(), err)
	}
	if profileURL != "" {
		h.Write([]byte(profileURL))
	}

	displayName, err := actor.DisplayName()
	if err != nil {
		return nil, fmt.Errorf("hash the display name of the actor %s: %w", actor.APID(), err)
	}
	h.Write([]byte(displayName))

	iconURL, err := actor.IconURL()
	if err != nil {
		return nil, fmt.Errorf("get the icon URL of the actor %s: %w", actor.APID(), err)
	}
	icon, _ := asObject(apActor["icon"])
	if _, ok := icon["url"].(string); !ok && icon.Truthy("url") {
		return nil, fmt.Errorf("actor %s: the url of the icon is not a string: %v",
			actor.APID(), icon["url"])
	}
	if iconURL != "" {
		h.Write([]byte(iconURL))
	}

	imageURL, err := actor.ImageURL()
	if err != nil {
		return nil, fmt.Errorf("get the image URL of the actor %s: %w", actor.APID(), err)
	}
	image, _ := asObject(apActor["image"])
	if _, ok := image["url"].(string); !ok && image.Truthy("url") {
		return nil, fmt.Errorf("actor %s: the url of the image is not a string: %v",
			actor.APID(), image["url"])
	}
	if imageURL != "" {
		h.Write([]byte(imageURL))
	}

	for _, attachment := range actor.Attachments() {
		if attachment["type"] != "PropertyValue" {
			continue
		}

		name, ok := attachment["name"].(string)
		if !ok {
			return nil, fmt.Errorf("actor %s: the name of an attachment is not a string: %v",
				actor.APID(), attachment["name"])
		}
		value, ok := attachment["value"].(string)
		if !ok {
			return nil, fmt.Errorf("actor %s: the value of an attachment is not a string: %v",
				actor.APID(), attachment["value"])
		}
		h.Write([]byte(name))
		h.Write([]byte(value))
	}

	publicKeyID, err := actor.PublicKeyID()
	if err != nil {
		return nil, fmt.Errorf("hash the key ID of the actor %s: %w", actor.APID(), err)
	}
	h.Write([]byte(publicKeyID))
	publicKeyPEM, err := actor.PublicKeyAsPEM()
	if err != nil {
		return nil, fmt.Errorf("hash the public key of the actor %s: %w", actor.APID(), err)
	}
	h.Write([]byte(publicKeyPEM))

	if actor.MovedTo() != "" {
		h.Write([]byte(actor.MovedTo()))
	}

	return h.Sum(nil), nil
}

// PORT STATUS: confidence=medium todos=6
