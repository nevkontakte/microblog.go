// Translated from app/actor.py.

package app

import "context"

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
	panic("TODO(port): declaration")
}

// Summary implements BaseActor.Summary.
func (o ActorObject) Summary() string {
	panic("TODO(port): declaration")
}

// URL implements BaseActor.URL.
func (o ActorObject) URL() string {
	panic("TODO(port): declaration")
}

// PreferredUsername implements BaseActor.PreferredUsername.
func (o ActorObject) PreferredUsername() string {
	panic("TODO(port): declaration")
}

// DisplayName implements BaseActor.DisplayName.
func (o ActorObject) DisplayName() string {
	panic("TODO(port): declaration")
}

// InboxURL implements BaseActor.InboxURL.
func (o ActorObject) InboxURL() string {
	panic("TODO(port): declaration")
}

// OutboxURL implements BaseActor.OutboxURL.
func (o ActorObject) OutboxURL() string {
	panic("TODO(port): declaration")
}

// SharedInboxURL implements BaseActor.SharedInboxURL.
func (o ActorObject) SharedInboxURL() string {
	panic("TODO(port): declaration")
}

// IconURL implements BaseActor.IconURL.
func (o ActorObject) IconURL() (string, error) {
	panic("TODO(port): declaration")
}

// IconMediaType implements BaseActor.IconMediaType.
func (o ActorObject) IconMediaType() (string, error) {
	panic("TODO(port): declaration")
}

// ImageURL implements BaseActor.ImageURL.
func (o ActorObject) ImageURL() (string, error) {
	panic("TODO(port): declaration")
}

// PublicKeyAsPEM implements BaseActor.PublicKeyAsPEM.
func (o ActorObject) PublicKeyAsPEM() string {
	panic("TODO(port): declaration")
}

// PublicKeyID implements BaseActor.PublicKeyID.
func (o ActorObject) PublicKeyID() string {
	panic("TODO(port): declaration")
}

// ProxiedIconURL implements BaseActor.ProxiedIconURL.
func (o ActorObject) ProxiedIconURL() (string, error) {
	panic("TODO(port): declaration")
}

// ResizedIconURL implements BaseActor.ResizedIconURL.
func (o ActorObject) ResizedIconURL() (string, error) {
	panic("TODO(port): declaration")
}

// Tags implements BaseActor.Tags.
func (o ActorObject) Tags() []RawObject {
	panic("TODO(port): declaration")
}

// FollowersCollectionID implements BaseActor.FollowersCollectionID.
func (o ActorObject) FollowersCollectionID() string {
	panic("TODO(port): declaration")
}

// Attachments implements BaseActor.Attachments.
func (o ActorObject) Attachments() []RawObject {
	panic("TODO(port): declaration")
}

// MovedTo implements BaseActor.MovedTo.
func (o ActorObject) MovedTo() string {
	panic("TODO(port): declaration")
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
	panic("TODO(port): declaration")
}

// APActor implements BaseActor.APActor.
func (a *RemoteActor) APActor() RawObject {
	panic("TODO(port): declaration")
}

// APID implements BaseActor.APID.
func (a *RemoteActor) APID() string {
	panic("TODO(port): declaration")
}

// APType implements BaseActor.APType.
func (a *RemoteActor) APType() string {
	panic("TODO(port): declaration")
}

// Handle implements BaseActor.Handle.
func (a *RemoteActor) Handle() string {
	panic("TODO(port): declaration")
}

// IsFromDB implements BaseActor.IsFromDB.
func (a *RemoteActor) IsFromDB() bool {
	panic("TODO(port): declaration")
}

// Server implements BaseActor.Server.
func (a *RemoteActor) Server() string {
	panic("TODO(port): declaration")
}

// LocalActor is the actor of this server. InitActor sets it.
//
// TODO(port): global state from the original (LOCAL_ACTOR), for a change after parity.
var LocalActor *RemoteActor

// InitActor sets LocalActor from the ActivityPub object of the local actor and the
// configuration. It returns the error of NewRemoteActor. Call it after the ActivityPub
// object of the local actor is set.
func InitActor(ctx context.Context) error {
	panic("TODO(port): declaration")
}

// PORT STATUS: confidence=medium todos=2 declarations-only
