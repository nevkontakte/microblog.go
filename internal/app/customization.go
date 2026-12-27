// Translated from app/customization.py.

package app

import (
	"fmt"
	"log/slog"
)

// ObjectInfo is the data about a new object of the inbox that decides whether the stream
// shows the object.
type ObjectInfo struct {
	// IsReply tells whether the object is a reply.
	IsReply bool
	// IsLocalReply tells whether the object is a reply to an object of the outbox.
	IsLocalReply bool
	// IsMention tells whether the object mentions the local actor.
	IsMention bool
	// IsFromFollowing tells whether the object comes from an actor that the local actor
	// follows.
	IsFromFollowing bool
	// Hashtags are the names of the Hashtag tags of the object, for example
	// "#microblogpub".
	Hashtags []string
	// ActorHandle is the handle of the actor of the object, for example
	// "@dev@microblog.pub".
	ActorHandle string
	// RemoteObject is the object. It must not be nil.
	RemoteObject *RemoteObject
}

// DefaultStreamVisibilityCallback reports whether the stream shows the object that
// objectInfo describes, and logs objectInfo with the result. The stream shows a mention of
// the local actor, a reply to an object of the outbox, and an object that is not a reply
// and comes from an actor that the local actor follows.
func DefaultStreamVisibilityCallback(objectInfo ObjectInfo) bool {
	result := (!objectInfo.IsReply && objectInfo.IsFromFollowing) ||
		objectInfo.IsMention ||
		objectInfo.IsLocalReply
	slog.Info(fmt.Sprintf("object_info=ObjectInfo(is_reply=%v, is_local_reply=%v, is_mention=%v, "+
		"is_from_following=%v, hashtags=%q, actor_handle=%q, remote_object=%v)/result=%v",
		objectInfo.IsReply, objectInfo.IsLocalReply, objectInfo.IsMention,
		objectInfo.IsFromFollowing, objectInfo.Hashtags, objectInfo.ActorHandle,
		objectInfo.RemoteObject.APObject(), result))
	return result
}

// PORT STATUS: confidence=high todos=0
