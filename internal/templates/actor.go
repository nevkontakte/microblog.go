// Translated from app/templates/utils.html.

package templates

import "github.com/nevkontakte/microblog.go/internal/app"

// ActorBox is the data of the template "actor", the macro display_actor: the box of an
// actor, with the actions of the admin when the admin is logged in. Layout.ActorBox makes
// it.
type ActorBox struct {
	Layout

	// Actor is the actor. It is never nil.
	Actor app.BaseActor
	// Metadata is the relation between the actor and the local actor, or nil when the page
	// has none for the actor. Without it, the box has no actions.
	Metadata *app.ActorMetadata
	// Embedded is true when the box is part of an object. Then it has no frame.
	Embedded bool
	// WithDetails adds the summary and the metadata of the profile, as on a profile page.
	WithDetails bool
	// PendingFollow is the notification of a follow request of the actor, or nil. The box
	// shows the request only when it has actions.
	PendingFollow *app.Notification
}

// ActorBox returns the box of actor. metadata holds the relations of the actors of the
// page, by the ID of the actor. It can be nil, and it can have no entry for actor. The
// caller sets Embedded, WithDetails and PendingFollow, which are false or nil here.
func (l Layout) ActorBox(actor app.BaseActor, metadata app.ActorsMetadata) ActorBox {
	box := ActorBox{Layout: l, Actor: actor}
	if entry, ok := metadata[actor.APID()]; ok {
		box.Metadata = &entry
	}
	return box
}

// IsBlocked reports whether the admin blocked the actor. It is false for an actor that is
// not an *app.Actor, because only the saved actor has this value.
func (b ActorBox) IsBlocked() bool {
	actor, ok := b.Actor.(*app.Actor)
	return ok && actor.IsBlocked
}

// AreAnnouncesHidden reports whether the stream hides the shares of the actor. It is false
// for an actor that is not an *app.Actor, because only the saved actor has this value.
func (b ActorBox) AreAnnouncesHidden() bool {
	actor, ok := b.Actor.(*app.Actor)
	return ok && actor.AreAnnouncesHiddenFromStream
}

// UndoFollowButton returns the button with the text label that undoes the Follow of the
// local actor. Metadata must not be nil. When Metadata has no ID of a Follow, the button
// sends the ID "None".
func (b ActorBox) UndoFollowButton(label string) PostButton {
	// BUG(port): as in the original, which writes None. The relation "following" and the
	// ID of the Follow come from two queries, so the ID can be missing.
	followID := "None"
	if b.Metadata.OutboxFollowAPID != nil {
		followID = *b.Metadata.OutboxFollowAPID
	}
	return b.UndoButton(followID, label, "")
}

// IsFollowAccepted reports whether the admin accepted the follow request of
// PendingFollow, which must not be nil. A template cannot test this itself, because it
// takes a pointer to false as true.
func (b ActorBox) IsFollowAccepted() bool {
	return b.PendingFollow.IsAccepted != nil && *b.PendingFollow.IsAccepted
}

// IsFollowRejected reports whether the admin rejected the follow request of
// PendingFollow, which must not be nil. See IsFollowAccepted.
func (b ActorBox) IsFollowRejected() bool {
	return b.PendingFollow.IsRejected != nil && *b.PendingFollow.IsRejected
}

// IsPropertyValue reports whether attachment, an entry of the attachments of the actor,
// is a field of the profile. A template cannot compare a value that is not a string, as
// a "type" that a remote actor sends as a list, with a string: it fails the page, where
// the original skips the entry.
func (b ActorBox) IsPropertyValue(attachment app.RawObject) bool {
	return attachment["type"] == "PropertyValue"
}

// PORT STATUS: confidence=high todos=0
