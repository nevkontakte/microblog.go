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
	host := ""
	// The rulebook takes the path of a URL without a host when the ID does not parse.
	if domain, err := url.Parse(apID); err == nil {
		host = text.PyLower(domain.Hostname())
	}
	if host == "" {
		return "", fmt.Errorf("Invalid actor ID %s", apID)
	}

	username, ok := rawActor["preferredUsername"].(string)
	if !ok {
		return "", fmt.Errorf("actor %s: preferredUsername is not a string: %v", apID, rawActor["preferredUsername"])
	}
	handle := "@" + username + "@" + host

	// TODO: cleanup this
	// Next, check for custom webfinger domains
	var resp *httpclient.Response
	client := httpclient.NewClient(5*time.Second, 0, true, true)
	defer client.CloseIdleConnections()
	// BUG(port): the URLs come from the ID of a remote actor, and nothing checks them as
	// urlcheck.CheckURL does, so the server can be made to send requests to private hosts.
	for _, webfingerURL := range []string{
		"https://" + host + "/.well-known/webfinger",
		"http://" + host + "/.well-known/webfinger",
	} {
		slog.InfoContext(ctx, "Webfinger "+handle+" at "+webfingerURL)
		r, err := client.Get(ctx, webfingerURL, url.Values{"resource": {"acct:" + handle[1:]}})
		if err == nil {
			// As in the original, a response with an error status stays in resp.
			resp = r
			err = r.RaiseForStatus()
		}
		if err != nil {
			if ctx.Err() != nil {
				return "", err
			}
			slog.ErrorContext(ctx, "Failed to webfinger "+handle, "error", err)
			continue
		}
		break
	}

	if resp != nil {
		var jsonResp any
		err := resp.JSON(&jsonResp)
		if err == nil {
			obj, isObject := jsonResp.(map[string]any)
			value, hasSubject := obj["subject"]
			subject, isString := value.(string)
			switch {
			case !isObject:
				err = fmt.Errorf("the response is not a JSON object: %v", jsonResp)
			case hasSubject && !isString:
				err = fmt.Errorf("the subject is not a string: %v", value)
			case strings.HasPrefix(subject, "acct:"):
				return "@" + strings.TrimPrefix(subject, "acct:"), nil
			}
		}
		if err != nil {
			if ctx.Err() != nil {
				return "", err
			}
			slog.ErrorContext(ctx, "Failed to parse webfinger response for "+handle, "error", err)
		}
	}
	return handle, nil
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
	// URL returns the profile URL of the actor, or its ID when it has no URL.
	URL() string
	// PreferredUsername returns the user name of the actor, without the host.
	PreferredUsername() string
	// DisplayName returns the name of the actor, or its user name when it has no name.
	DisplayName() string
	// InboxURL returns the URL of the inbox of the actor.
	InboxURL() string
	// OutboxURL returns the URL of the outbox of the actor.
	OutboxURL() string
	// SharedInboxURL returns the URL of the shared inbox of the server of the actor, or
	// the inbox of the actor when the server has no shared inbox.
	SharedInboxURL() string
	// IconURL returns the URL of the avatar of the actor, or "" when it has none. It
	// returns an error when the icon of the object is not a JSON object.
	IconURL() (string, error)
	// IconMediaType returns the media type of the avatar of the actor, or "" when it has
	// none. It returns an error when the icon of the object is not a JSON object.
	IconMediaType() (string, error)
	// ImageURL returns the URL of the header image of the actor, or "" when it has none.
	// It returns an error when the image of the object is not a JSON object.
	ImageURL() (string, error)
	// PublicKeyAsPEM returns the public key of the actor, in PEM format.
	PublicKeyAsPEM() string
	// PublicKeyID returns the ID of the public key of the actor.
	PublicKeyID() string
	// ProxiedIconURL returns the URL of the avatar through the media proxy, or the URL of
	// the default avatar. It returns the error of IconURL.
	ProxiedIconURL() (string, error)
	// ResizedIconURL returns the URL of the avatar through the media proxy, resized to
	// 50 pixels, or the URL of the default avatar. It returns the error of IconURL.
	ResizedIconURL() (string, error)
	// Tags returns the tags of the actor: hashtags, mentions and emoji.
	Tags() []RawObject
	// FollowersCollectionID returns the ID of the followers collection of the actor, or
	// "" when it has none.
	FollowersCollectionID() string
	// Attachments returns the attachments of the actor: the metadata of its profile.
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
func (o ActorObject) URL() string {
	// TODO(port): a remote actor can send "url" as a list or an object, which the original
	// returns unchanged. Which string must URL give then? It gives the ID.
	if u, ok := o["url"].(string); ok && u != "" {
		return u
	}
	id, ok := o["id"].(string)
	if !ok {
		// BUG(port): an actor without "url" and "id" gives a 500.
		panic(fmt.Sprintf("actor has no id: %v", o))
	}
	return id
}

// PreferredUsername implements BaseActor.PreferredUsername.
func (o ActorObject) PreferredUsername() string {
	username, ok := o["preferredUsername"].(string)
	if !ok {
		// BUG(port): an actor without "preferredUsername" gives a 500.
		panic(fmt.Sprintf("actor has no preferredUsername: %v", o))
	}
	return username
}

// DisplayName implements BaseActor.DisplayName.
func (o ActorObject) DisplayName() string {
	if o.Name() != "" {
		return o.Name()
	}
	return o.PreferredUsername()
}

// InboxURL implements BaseActor.InboxURL.
func (o ActorObject) InboxURL() string {
	inbox, ok := o["inbox"].(string)
	if !ok {
		// BUG(port): an actor without "inbox" gives a 500.
		panic(fmt.Sprintf("actor has no inbox: %v", o))
	}
	return inbox
}

// OutboxURL implements BaseActor.OutboxURL.
func (o ActorObject) OutboxURL() string {
	outbox, ok := o["outbox"].(string)
	if !ok {
		// BUG(port): an actor without "outbox" gives a 500.
		panic(fmt.Sprintf("actor has no outbox: %v", o))
	}
	return outbox
}

// SharedInboxURL implements BaseActor.SharedInboxURL.
func (o ActorObject) SharedInboxURL() string {
	value, found := o["endpoints"]
	if !found {
		return o.InboxURL()
	}
	endpoints, ok := asObject(value)
	if !ok {
		// BUG(port): "endpoints" that is not an object gives a 500.
		panic(fmt.Sprintf("endpoints of the actor is not an object: %v", value))
	}
	if sharedInbox, ok := endpoints["sharedInbox"].(string); ok && sharedInbox != "" {
		return sharedInbox
	}
	return o.InboxURL()
}

// IconURL implements BaseActor.IconURL.
func (o ActorObject) IconURL() (string, error) {
	if !RawObject(o).Truthy("icon") {
		return "", nil
	}
	icon, ok := asObject(o["icon"])
	if !ok {
		// BUG(port): a truthy "icon" that is not an object gives a 500.
		return "", fmt.Errorf("read the url of the icon: icon is not an object: %v", o["icon"])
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
		// BUG(port): a truthy "icon" that is not an object gives a 500.
		return "", fmt.Errorf("read the mediaType of the icon: icon is not an object: %v", o["icon"])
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
		// BUG(port): a truthy "image" that is not an object gives a 500.
		return "", fmt.Errorf("read the url of the image: image is not an object: %v", o["image"])
	}
	value, _ := image["url"].(string)
	return value, nil
}

// PublicKeyAsPEM implements BaseActor.PublicKeyAsPEM.
func (o ActorObject) PublicKeyAsPEM() string {
	publicKey, _ := asObject(o["publicKey"])
	value, ok := publicKey["publicKeyPem"].(string)
	if !ok {
		// BUG(port): an actor without "publicKey.publicKeyPem" gives a 500.
		panic(fmt.Sprintf("actor has no publicKey.publicKeyPem: %v", o))
	}
	return value
}

// PublicKeyID implements BaseActor.PublicKeyID.
func (o ActorObject) PublicKeyID() string {
	publicKey, _ := asObject(o["publicKey"])
	value, ok := publicKey["id"].(string)
	if !ok {
		// BUG(port): an actor without "publicKey.id" gives a 500.
		panic(fmt.Sprintf("actor has no publicKey.id: %v", o))
	}
	return value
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
	value, found := o["tag"]
	if !found {
		return nil
	}
	var tags []RawObject
	for _, item := range AsList(value) {
		// TODO(port): the original keeps an item that is not an object, and its readers fail
		// later. []RawObject cannot hold it. Must Tags skip it, as it does now?
		if tag, ok := asObject(item); ok {
			tags = append(tags, tag)
		}
	}
	return tags
}

// FollowersCollectionID implements BaseActor.FollowersCollectionID.
func (o ActorObject) FollowersCollectionID() string {
	followers, _ := o["followers"].(string)
	return followers
}

// Attachments implements BaseActor.Attachments.
func (o ActorObject) Attachments() []RawObject {
	value, found := o["attachment"]
	if !found {
		return nil
	}
	var attachments []RawObject
	for _, item := range AsList(value) {
		// TODO(port): the same question as in Tags: must Attachments skip an item that is
		// not an object?
		if attachment, ok := asObject(item); ok {
			attachments = append(attachments, attachment)
		}
	}
	return attachments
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
	apType string
	handle string
}

var _ BaseActor = (*RemoteActor)(nil)

// NewRemoteActor returns the actor of the ActivityPub object apActor. It returns an
// error when the type of the object is not one of ActorTypes.
//
// handle is the handle of the actor, in the form "@user@host". When handle is nil,
// NewRemoteActor looks up the handle with WebFinger on the server of the actor. The
// lookup never fails: on an error, the handle comes from the ID and the user name.
func NewRemoteActor(ctx context.Context, apActor RawObject, handle *string) (*RemoteActor, error) {
	// BUG(port): an actor whose "type" is a list, which ActivityStreams allows, is refused.
	apType, ok := apActor["type"].(string)
	if !ok || !slices.Contains(ActorTypes, apType) {
		return nil, fmt.Errorf("Unexpected actor type: %v", apActor["type"])
	}

	actor := &RemoteActor{ActorObject: ActorObject(apActor), apType: apType}

	if handle == nil {
		h, err := handleOf(ctx, apActor)
		if err != nil {
			return nil, fmt.Errorf("get the handle of the remote actor: %w", err)
		}
		handle = &h
	}

	actor.handle = *handle
	return actor, nil
}

// APActor implements BaseActor.APActor.
func (a *RemoteActor) APActor() RawObject {
	return RawObject(a.ActorObject)
}

// APID implements BaseActor.APID.
func (a *RemoteActor) APID() string {
	id, err := GetID(a.ActorObject["id"])
	if err != nil {
		// BUG(port): an actor without a usable "id" gives a 500.
		panic(fmt.Sprintf("get the ID of the remote actor: %v", err))
	}
	return id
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
		// The rulebook takes the path of a URL without a host (urlparse(u).hostname).
		return ""
	}
	return text.PyLower(u.Hostname())
}

// LocalActor is the actor of this server. InitActor sets it.
//
// TODO(port): global state from the original (LOCAL_ACTOR), for a change after parity.
var LocalActor *RemoteActor

// InitActor sets LocalActor from the ActivityPub object of the local actor and the
// configuration. It returns the error of NewRemoteActor. Call it after the ActivityPub
// object of the local actor is set.
func InitActor(ctx context.Context) error {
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
func SaveActor(ctx context.Context, dbSession *database.Session, apActor RawObject) (*Actor, error) {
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
func FetchActor(ctx context.Context, dbSession *database.Session, actorID string, saveIfNotFound bool) (*Actor, error) {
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
		slog.InfoContext(ctx, fmt.Sprintf("Refreshing actor_id=%q last updated %v", actorID, existingActor.UpdatedAt))
		apActor, err := Fetch(ctx, actorID, nil, false)
		var ra *RemoteActor
		if err == nil {
			ra, err = NewRemoteActor(ctx, apActor, nil)
		}
		if err == nil {
			err = UpdateActorIfNeeded(ctx, dbSession, existingActor, ra)
		}
		if err != nil {
			if ctx.Err() != nil {
				return nil, err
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

// UpdateActorIfNeeded copies the object, the handle and the type of ra to actorInDB when
// ActorHash differs, and always sets the update time of actorInDB to now. It writes the
// changed columns, and does not commit. It returns the errors of ActorHash and of the
// database.
func UpdateActorIfNeeded(ctx context.Context, dbSession *database.Session, actorInDB *Actor, ra *RemoteActor) error {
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
func GetActorsMetadata(ctx context.Context, dbSession *database.Session, actors []BaseActor) (ActorsMetadata, error) {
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
			return nil, fmt.Errorf("read the sent follow request %s: object is not a string: %v", apID, apObject["object"])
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
			if err != nil && !errors.As(err, &notFound) {
				if ctx.Err() != nil {
					return nil, err
				}
				slog.ErrorContext(ctx, fmt.Sprintf("Failed to fetch actor.moved_to=%q", actor.MovedTo()), "error", err)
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
// It returns an error when the icon, the image or an attachment is not an object; when the
// name, the summary, the URL, movedTo, or the URL of the icon or the image is set and is
// not a string; and when the object has no public key, no name and no user name, no URL
// and no string ID, or a PropertyValue attachment without a string name and value.
func ActorHash(actor BaseActor) ([]byte, error) {
	h, err := blake2b.New256(nil)
	if err != nil {
		// New256 fails only for a key that is too long, and it gets none.
		panic(fmt.Sprintf("make the BLAKE2b hash: %v", err))
	}
	h.Write([]byte(actor.APID()))
	h.Write([]byte(actor.Handle()))

	if actor.Name() != "" {
		h.Write([]byte(actor.Name()))
	}

	if actor.Summary() != "" {
		h.Write([]byte(actor.Summary()))
	}

	// The methods panic for a missing value, and give "" or the ID for a value of the wrong
	// type. The original raises an error in both cases, which FetchActor catches, so test
	// each value first.
	apActor := actor.APActor()
	// BUG(port): the spec allows a "url" that is a list or an object. An actor with such a
	// value is never refreshed.
	for _, key := range []string{"name", "summary", "url", "movedTo"} {
		if _, ok := apActor[key].(string); !ok && apActor.Truthy(key) {
			return nil, fmt.Errorf("actor %s: %q is not a string: %v", actor.APID(), key, apActor[key])
		}
	}
	if _, ok := apActor["id"].(string); !ok && !apActor.Truthy("url") {
		return nil, fmt.Errorf("actor %s has no url and no string id", actor.APID())
	}

	if actor.URL() != "" {
		h.Write([]byte(actor.URL()))
	}

	if _, ok := apActor["preferredUsername"].(string); !ok && actor.Name() == "" {
		return nil, fmt.Errorf("actor %s has no name and no preferredUsername", actor.APID())
	}
	h.Write([]byte(actor.DisplayName()))

	iconURL, err := actor.IconURL()
	if err != nil {
		return nil, fmt.Errorf("get the icon URL of the actor %s: %w", actor.APID(), err)
	}
	icon, _ := asObject(apActor["icon"])
	if _, ok := icon["url"].(string); !ok && icon.Truthy("url") {
		return nil, fmt.Errorf("actor %s: the url of the icon is not a string: %v", actor.APID(), icon["url"])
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
		return nil, fmt.Errorf("actor %s: the url of the image is not a string: %v", actor.APID(), image["url"])
	}
	if imageURL != "" {
		h.Write([]byte(imageURL))
	}

	// actor.Attachments() drops the items that are not objects, and the original fails on
	// them.
	if attachments, found := apActor["attachment"]; found {
		for _, item := range AsList(attachments) {
			a, ok := asObject(item)
			if !ok {
				return nil, fmt.Errorf("actor %s: an attachment is not an object: %v", actor.APID(), item)
			}
			if a["type"] != "PropertyValue" {
				continue
			}

			name, ok := a["name"].(string)
			if !ok {
				return nil, fmt.Errorf("actor %s: the name of an attachment is not a string: %v", actor.APID(), a["name"])
			}
			value, ok := a["value"].(string)
			if !ok {
				return nil, fmt.Errorf("actor %s: the value of an attachment is not a string: %v", actor.APID(), a["value"])
			}
			h.Write([]byte(name))
			h.Write([]byte(value))
		}
	}

	publicKey, _ := asObject(apActor["publicKey"])
	_, hasID := publicKey["id"].(string)
	_, hasPEM := publicKey["publicKeyPem"].(string)
	if !hasID || !hasPEM {
		return nil, fmt.Errorf("actor %s has no public key: %v", actor.APID(), apActor["publicKey"])
	}
	h.Write([]byte(actor.PublicKeyID()))
	h.Write([]byte(actor.PublicKeyAsPEM()))

	if actor.MovedTo() != "" {
		h.Write([]byte(actor.MovedTo()))
	}

	return h.Sum(nil), nil
}

// PORT STATUS: confidence=medium todos=5
