// Translated from app/boxes.py.

package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/nevkontakte/microblog.go/internal/config"
	"github.com/nevkontakte/microblog.go/internal/database"
	"github.com/nevkontakte/microblog.go/internal/datetime"
	"github.com/nevkontakte/microblog.go/internal/text"
)

// The AnyboxObject of the original is in models.go (rulebook §4).

// IsNotificationEnabled reports whether the configuration allows notifications of
// notificationType. NotificationTypePendingIncomingFollower is always enabled, so that
// the user can review each follow request. config.Cfg.DisabledNotifications holds the
// disabled types as the names of the types in lower case, for example "undo_like".
func IsNotificationEnabled(notificationType NotificationType) bool {
	value := strings.ToLower(string(notificationType))
	if value == "pending_incoming_follower" {
		// This one cannot be disabled as it would prevent manually reviewing
		// follow requests.
		return true
	}
	if slices.Contains(config.Cfg.DisabledNotifications, value) {
		return false
	}
	return true
}

// AllocateOutboxID returns the public ID of a new object of the outbox: a random UUID of
// version 4 as 32 lower-case hexadecimal digits.
func AllocateOutboxID() string {
	var id [16]byte
	_, _ = rand.Read(id[:])   // It never returns an error.
	id[6] = id[6]&0x0f | 0x40 // version 4
	id[8] = id[8]&0x3f | 0x80 // variant of RFC 4122
	return hex.EncodeToString(id[:])
}

// OutboxObjectID returns the ActivityPub ID of the outbox object with the public ID
// outboxID.
func OutboxObjectID(outboxID string) string {
	return config.BaseURL + "/o/" + outboxID
}

// SaveOutboxObjectOptions gives the optional columns of a new OutboxObject. The zero
// value leaves all of them NULL, and the object is not transient.
type SaveOutboxObjectOptions struct {
	// RelatesToInboxObjectID is the ID of the InboxObject that the activity is about, or
	// nil.
	RelatesToInboxObjectID *int64
	// RelatesToOutboxObjectID is the ID of the OutboxObject that the activity is about,
	// or nil.
	RelatesToOutboxObjectID *int64
	// RelatesToActorID is the ID of the Actor that the activity is about, or nil.
	RelatesToActorID *int64
	// Source is the text that the user wrote, from which the content was made, or nil.
	Source *string
	// Conversation is the ID of the conversation of the object, or nil.
	Conversation *string
	// Slug is the part of the URL of an Article that comes from its name, or nil.
	Slug *string
	// IsTransient tells whether the object is only a message, for example a vote, and
	// not a post.
	IsTransient bool
}

// SaveOutboxObject adds rawObject to the outbox under the public ID publicID, and returns
// the new row. It takes the type, the ID, the context, the visibility and the other
// properties from rawObject, and gets the Open Graph data of its links. A reply is hidden
// from the home page. It does not commit.
//
// It returns an error when rawObject is not a usable object, or its actor cannot be
// fetched, and the errors of the database.
func SaveOutboxObject(
	ctx context.Context, dbSession *database.Session, publicID string, rawObject RawObject,
	opts SaveOutboxObjectOptions,
) (*OutboxObject, error) {
	ro, err := RemoteObjectFromRawObject(ctx, rawObject, nil)
	if err != nil {
		return nil, fmt.Errorf("make the object for the outbox: %w", err)
	}

	apType, err := ro.APType()
	if err != nil {
		return nil, fmt.Errorf("read the type of the new outbox object: %w", err)
	}
	apID, err := ro.APID()
	if err != nil {
		return nil, fmt.Errorf("read the ID of the new outbox object: %w", err)
	}
	apContext, err := ro.APContext()
	if err != nil {
		return nil, fmt.Errorf("read the context of the new outbox object %s: %w", apID, err)
	}
	visibility := ro.Visibility()
	ogMeta, err := OGMetaFromNote(ctx, dbSession, ro)
	if err != nil {
		return nil, fmt.Errorf("get the OG meta of %s: %w", apID, err)
	}
	activityObjectAPID, err := ro.ActivityObjectAPID()
	if err != nil {
		return nil, fmt.Errorf("read the object ID of the new outbox object %s: %w", apID, err)
	}
	inReplyTo, err := ro.InReplyTo()
	if err != nil {
		return nil, fmt.Errorf("read the inReplyTo of the new outbox object %s: %w", apID, err)
	}

	outboxObject := &OutboxObject{
		PublicID:                 publicID,
		APTypeColumn:             apType,
		APIDColumn:               apID,
		APContextColumn:          apContext,
		ObjectData:               ObjectData(ro.APObject()),
		VisibilityColumn:         visibility,
		OGMetaColumn:             ogMeta,
		RelatesToInboxObjectID:   opts.RelatesToInboxObjectID,
		RelatesToOutboxObjectID:  opts.RelatesToOutboxObjectID,
		RelatesToActorID:         opts.RelatesToActorID,
		ActivityObjectAPIDColumn: activityObjectAPID,
		IsHiddenFromHomepage:     inReplyTo != nil && *inReplyTo != "",
		Source:                   opts.Source,
		IsTransient:              opts.IsTransient,
		Conversation:             opts.Conversation,
		Slug:                     opts.Slug,
	}
	if err := dbSession.Insert(ctx, outboxObject); err != nil {
		return nil, fmt.Errorf("insert the outbox object %s: %w", apID, err)
	}
	// The refresh of the original. The ID of an outbox object is unique, so this loads the
	// new row.
	refreshed, err := GetOutboxObjectByAPID(ctx, dbSession, apID)
	if err != nil {
		return nil, fmt.Errorf("reload the outbox object %s: %w", apID, err)
	}
	if refreshed == nil {
		return nil, fmt.Errorf("reload the outbox object %s: no row", apID)
	}

	return refreshed, nil
}

// FetchConversationRoot returns the ID of the conversation of obj, for objects of
// software that does not set a context (for example Misskey). It is the context of obj,
// or else that of the object that obj replies to, and so on up the thread. It fetches the
// objects that the database does not have. When it reaches an object with no context that
// it takes as the root, it returns "microblogpub:root:" and the ID of that object.
//
// isRoot tells it to take obj as the root when obj has no context. depth is the number of
// objects that it already went up; above 10, it takes obj as the root. Callers pass false
// and 0. An object that cannot be fetched, or that is not an object, makes its reply the
// root.
//
// It returns an error when obj or a fetched object is not usable, when a fetch fails in
// another way, and the errors of the database.
func FetchConversationRoot(
	ctx context.Context, dbSession *database.Session, obj BaseObject, isRoot bool,
	depth int,
) (string, error) {
	apID, err := obj.APID()
	if err != nil {
		return "", fmt.Errorf("read the ID of the object to find its conversation: %w", err)
	}
	slog.InfoContext(ctx, fmt.Sprintf("Fetching convo root for ap_id=%s/depth=%d", apID, depth))
	apContext, err := obj.APContext()
	if err != nil {
		return "", fmt.Errorf("read the context of %s: %w", apID, err)
	}
	if apContext != nil && *apContext != "" {
		return *apContext, nil
	}

	inReplyTo, err := obj.InReplyTo()
	if err != nil {
		return "", fmt.Errorf("read the inReplyTo of %s: %w", apID, err)
	}
	if inReplyTo == nil || *inReplyTo == "" || isRoot || depth > 10 {
		// Use the root AP ID if there'no context
		return "microblogpub:root:" + apID, nil
	}

	var inReplyToObject BaseObject
	inReplyToObject, err = GetAnyboxObjectByAPID(ctx, dbSession, *inReplyTo)
	if err != nil {
		return "", fmt.Errorf("look up the replied object %s: %w", *inReplyTo, err)
	}
	if inReplyToObject == nil {
		replyID, err := GetID(*inReplyTo)
		if err != nil {
			return "", fmt.Errorf("get the ID of the replied object: %w", err)
		}
		// httpx.HTTPStatusError can not reach here: Fetch makes it a FetchError.
		var fetchErr *FetchError
		var notAnObjectErr *NotAnObjectError
		rawReply, err := Fetch(ctx, replyID, nil, false)
		if errors.As(err, &fetchErr) || errors.As(err, &notAnObjectErr) {
			return FetchConversationRoot(ctx, dbSession, obj, true, depth+1)
		}
		if err != nil {
			return "", fmt.Errorf("fetch the replied object %s: %w", replyID, err)
		}
		actorID, err := GetActorID(rawReply)
		if err != nil {
			return "", fmt.Errorf("get the actor ID of the replied object %s: %w", replyID, err)
		}
		rawReplyActor, err := FetchActor(ctx, dbSession, actorID, true)
		if errors.As(err, &fetchErr) || errors.As(err, &notAnObjectErr) {
			return FetchConversationRoot(ctx, dbSession, obj, true, depth+1)
		}
		if err != nil {
			return "", fmt.Errorf("fetch the actor of the replied object %s: %w", replyID, err)
		}
		inReplyToObject, err = NewRemoteObject(rawReply, rawReplyActor)
		if err != nil {
			return "", fmt.Errorf("make the replied object %s: %w", replyID, err)
		}
	}

	return FetchConversationRoot(ctx, dbSession, inReplyToObject, false, depth+1)
}

// computeRecipients returns the set of the inbox URLs that must get apObject, from its
// "to", "cc", "bto" and "bcc". It leaves out the public collection and the local actor.
// An entry under config.BaseURL is a local collection of actors. Another entry is a saved
// actor, or else it fetches the entry: an actor, which it saves, or a collection of
// actors.
//
// It returns an error when an entry is not a string or cannot be fetched or used, and the
// errors of the database.
func computeRecipients(
	ctx context.Context, dbSession *database.Session, apObject RawObject,
) (map[string]struct{}, error) {
	recipientsList := []any{}
	for _, field := range []string{"to", "cc", "bto", "bcc"} {
		if value, ok := apObject[field]; ok {
			recipientsList = append(recipientsList, AsList(value)...)
		}
	}

	recipients := map[string]struct{}{}
	slog.InfoContext(ctx, fmt.Sprintf("%v", recipientsList))
	for _, rawRecipient := range recipientsList {
		r, ok := rawRecipient.(string)
		if !ok {
			return nil, fmt.Errorf("compute the recipients: %v is not a string", rawRecipient)
		}
		if r == ASPublic || r == config.ID {
			continue
		}

		// If we got a local collection, assume it's a collection of actors
		if strings.HasPrefix(r, config.BaseURL) {
			actors, err := FetchActorCollection(ctx, dbSession, r)
			if err != nil {
				return nil, fmt.Errorf("fetch the local actor collection %s: %w", r, err)
			}
			for _, actor := range actors {
				inbox, err := actor.SharedInboxURL()
				if err != nil {
					return nil, fmt.Errorf("read the inbox of an actor of %s: %w", r, err)
				}
				recipients[inbox] = struct{}{}
			}

			continue
		}

		// Is it a known actor?
		knownActor, err := oneActorOrNil(dbSession.Query(ctx,
			selectActor+"WHERE actor.ap_id = ?", r))
		if err != nil {
			return nil, fmt.Errorf("look up the recipient %s: %w", r, err)
		}
		if knownActor != nil {
			inbox, err := knownActor.SharedInboxURL()
			if err != nil {
				return nil, fmt.Errorf("read the inbox of the known actor %s: %w", r, err)
			}
			recipients[inbox] = struct{}{}
			continue
		}

		// Fetch the object
		rawObject, err := Fetch(ctx, r, nil, false)
		if err != nil {
			return nil, fmt.Errorf("fetch the recipient %s: %w", r, err)
		}
		if apType, ok := rawObject["type"].(string); ok && slices.Contains(ActorTypes, apType) {
			savedActor, err := SaveActor(ctx, dbSession, rawObject)
			if err != nil {
				return nil, fmt.Errorf("save the recipient %s: %w", r, err)
			}
			inbox, err := savedActor.SharedInboxURL()
			if err != nil {
				return nil, fmt.Errorf("read the inbox of the saved actor %s: %w", r, err)
			}
			recipients[inbox] = struct{}{}
		} else {
			// Assume it's a collection of actors
			rawActors, err := ParseCollection(ctx, "", rawObject, 0, 0)
			if err != nil {
				return nil, fmt.Errorf("parse the recipient collection %s: %w", r, err)
			}
			for _, rawActor := range rawActors {
				actorObject, ok := asObject(rawActor)
				if !ok {
					return nil, fmt.Errorf("read the collection %s: %v is not an actor", r, rawActor)
				}
				actor, err := NewRemoteActor(ctx, actorObject, nil)
				if err != nil {
					return nil, fmt.Errorf("make an actor of the collection %s: %w", r, err)
				}
				inbox, err := actor.SharedInboxURL()
				if err != nil {
					return nil, fmt.Errorf("read the inbox of a remote actor of %s: %w", r, err)
				}
				recipients[inbox] = struct{}{}
			}
		}
	}

	return recipients, nil
}

// ComputeAllKnownRecipients returns the set of the inbox URLs of all saved actors that
// are not deleted: the shared inbox of each, or its own inbox.
//
// It returns an error when an actor has no usable inbox, and the errors of the database.
func ComputeAllKnownRecipients(
	ctx context.Context, dbSession *database.Session,
) (map[string]struct{}, error) {
	rows, err := dbSession.Query(ctx,
		"SELECT actor.ap_actor FROM actor WHERE actor.is_deleted IS 0")
	if err != nil {
		return nil, fmt.Errorf("query the known actors: %w", err)
	}
	defer rows.Close()
	recipients := map[string]struct{}{}
	for rows.Next() {
		var actor ActorObject
		if err := rows.Scan(database.JSON(&actor)); err != nil {
			return nil, fmt.Errorf("scan a known actor: %w", err)
		}
		inbox, err := actor.SharedInboxURL()
		if err != nil {
			return nil, fmt.Errorf("read the shared inbox of a known actor: %w", err)
		}
		if inbox == "" {
			inbox, err = actor.InboxURL()
			if err != nil {
				return nil, fmt.Errorf("read the inbox of a known actor: %w", err)
			}
		}
		recipients[inbox] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the known actors: %w", err)
	}
	return recipients, nil
}

// GetFollowing returns all rows of the following collection, each with its Actor. It
// returns the errors of the database. It is _get_following of the original.
func GetFollowing(ctx context.Context, dbSession *database.Session) ([]*Following, error) {
	rows, err := dbSession.Query(ctx,
		`SELECT following.id, following.created_at, following.updated_at, following.actor_id,
			following.outbox_object_id, following.ap_actor_id, actor.id, actor.created_at,
			actor.updated_at, actor.ap_id, actor.ap_actor, actor.ap_type, actor.handle,
			actor.is_blocked, actor.is_deleted, actor.are_announces_hidden_from_stream
			FROM following JOIN actor ON actor.id = following.actor_id`)
	if err != nil {
		return nil, fmt.Errorf("query the following collection: %w", err)
	}
	defer rows.Close()
	out := []*Following{}
	for rows.Next() {
		following := &Following{}
		actor := &Actor{}
		err := rows.Scan(
			&following.ID, database.Time(&following.CreatedAt), database.Time(&following.UpdatedAt),
			&following.ActorID, &following.OutboxObjectID, &following.APActorID,
			&actor.ID, database.Time(&actor.CreatedAt), database.Time(&actor.UpdatedAt),
			&actor.APIDColumn, database.JSON(&actor.ActorObject), &actor.APTypeColumn,
			&actor.HandleColumn, &actor.IsBlocked, &actor.IsDeleted,
			&actor.AreAnnouncesHiddenFromStream,
		)
		if err != nil {
			return nil, fmt.Errorf("scan a row of the following collection: %w", err)
		}
		following.Actor = actor
		out = append(out, following)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the following collection: %w", err)
	}
	return out, nil
}

// getFollowers returns all rows of the follower collection, each with its Actor. It
// returns the errors of the database.
func getFollowers(ctx context.Context, dbSession *database.Session) ([]*Follower, error) {
	rows, err := dbSession.Query(ctx,
		`SELECT follower.id, follower.created_at, follower.updated_at, follower.actor_id,
			follower.inbox_object_id, follower.ap_actor_id, actor.id, actor.created_at,
			actor.updated_at, actor.ap_id, actor.ap_actor, actor.ap_type, actor.handle,
			actor.is_blocked, actor.is_deleted, actor.are_announces_hidden_from_stream
			FROM follower JOIN actor ON actor.id = follower.actor_id`)
	if err != nil {
		return nil, fmt.Errorf("query the follower collection: %w", err)
	}
	defer rows.Close()
	out := []*Follower{}
	for rows.Next() {
		follower := &Follower{}
		actor := &Actor{}
		err := rows.Scan(
			&follower.ID, database.Time(&follower.CreatedAt), database.Time(&follower.UpdatedAt),
			&follower.ActorID, &follower.InboxObjectID, &follower.APActorID,
			&actor.ID, database.Time(&actor.CreatedAt), database.Time(&actor.UpdatedAt),
			&actor.APIDColumn, database.JSON(&actor.ActorObject), &actor.APTypeColumn,
			&actor.HandleColumn, &actor.IsBlocked, &actor.IsDeleted,
			&actor.AreAnnouncesHiddenFromStream,
		)
		if err != nil {
			return nil, fmt.Errorf("scan a row of the follower collection: %w", err)
		}
		follower.Actor = actor
		out = append(out, follower)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the follower collection: %w", err)
	}
	return out, nil
}

// getFollowersRecipients returns the set of the shared inbox URLs of the followers,
// without the followers that have the ID of an actor in skipActors. skipActors can be nil.
//
// It returns an error when a follower has no usable inbox, and the errors of the
// database.
func getFollowersRecipients(
	ctx context.Context, dbSession *database.Session, skipActors []*Actor,
) (map[string]struct{}, error) {
	actorAPIDsToSkip := []string{}
	for _, actor := range skipActors {
		actorAPIDsToSkip = append(actorAPIDsToSkip, actor.APID())
	}

	followers, err := getFollowers(ctx, dbSession)
	if err != nil {
		return nil, fmt.Errorf("get the followers: %w", err)
	}
	recipients := map[string]struct{}{}
	for _, follower := range followers {
		if slices.Contains(actorAPIDsToSkip, follower.Actor.APID()) {
			continue
		}
		inbox, err := follower.Actor.SharedInboxURL()
		if err != nil {
			return nil, fmt.Errorf("read the shared inbox of the follower %s: %w",
				follower.Actor.APID(), err)
		}
		recipients[inbox] = struct{}{}
	}
	return recipients, nil
}

// TODO(port): rulebook §2 asks for one scan function for each model, and ADR 0059 asks
// each query for its own column list. May InboxObject and OutboxObject have a shared
// SELECT and scan function, as ADR 0069 gives Actor, and does it belong in models.go?

// selectInboxObject reads all the columns of an inbox object. A query adds its WHERE
// clause, and gives its rows to scanInboxObjects.
const selectInboxObject = `SELECT inbox.id, inbox.created_at, inbox.updated_at,
	inbox.actor_id, inbox.server, inbox.is_hidden_from_stream, inbox.ap_actor_id,
	inbox.ap_type, inbox.ap_id, inbox.ap_context, inbox.ap_published_at, inbox.ap_object,
	inbox.activity_object_ap_id, inbox.visibility, inbox.conversation,
	inbox.has_local_mention, inbox.relates_to_inbox_object_id,
	inbox.relates_to_outbox_object_id, inbox.undone_by_inbox_object_id,
	inbox.liked_via_outbox_object_ap_id, inbox.announced_via_outbox_object_ap_id,
	inbox.voted_for_answers, inbox.is_bookmarked, inbox.is_deleted, inbox.is_transient,
	inbox.replies_count, inbox.og_meta FROM inbox
`

// scanInboxObjects returns the inbox objects in rows, the result of a selectInboxObject
// query, without their relations. It returns err, the error of the query, when it is not
// nil. It closes rows.
func scanInboxObjects(rows *sql.Rows, err error) ([]*InboxObject, error) {
	if err != nil {
		return nil, fmt.Errorf("query the inbox objects: %w", err)
	}
	defer rows.Close()
	objects := []*InboxObject{}
	for rows.Next() {
		o := &InboxObject{}
		err := rows.Scan(
			&o.ID, database.Time(&o.CreatedAt), database.Time(&o.UpdatedAt), &o.ActorID,
			&o.Server, &o.IsHiddenFromStream, &o.APActorIDColumn, &o.APTypeColumn,
			&o.APIDColumn, &o.APContextColumn, database.Time(&o.APPublishedAtColumn),
			database.JSON(&o.ObjectData), &o.ActivityObjectAPIDColumn, &o.VisibilityColumn,
			&o.Conversation, &o.HasLocalMention, &o.RelatesToInboxObjectID,
			&o.RelatesToOutboxObjectID, &o.UndoneByInboxObjectID, &o.LikedViaOutboxObjectAPID,
			&o.AnnouncedViaOutboxObjectAPID, database.JSON(&o.VotedForAnswers),
			&o.IsBookmarked, &o.IsDeleted, &o.IsTransient, &o.RepliesCount,
			database.JSON(&o.OGMetaColumn),
		)
		if err != nil {
			return nil, fmt.Errorf("scan an inbox object: %w", err)
		}
		objects = append(objects, o)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the inbox objects: %w", err)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("close the query of the inbox objects: %w", err)
	}
	return objects, nil
}

// selectOutboxObject reads all the columns of an outbox object. A query adds its WHERE
// clause, and gives its rows to scanOutboxObjects.
const selectOutboxObject = `SELECT outbox.id, outbox.created_at, outbox.updated_at,
	outbox.is_hidden_from_homepage, outbox.public_id, outbox.slug, outbox.ap_type,
	outbox.ap_id, outbox.ap_context, outbox.ap_object, outbox.activity_object_ap_id,
	outbox.source, outbox.revisions, outbox.ap_published_at, outbox.visibility,
	outbox.conversation, outbox.likes_count, outbox.announces_count,
	outbox.replies_count, outbox.webmentions_count, outbox.og_meta, outbox.is_pinned,
	outbox.is_transient, outbox.is_deleted, outbox.relates_to_inbox_object_id,
	outbox.relates_to_outbox_object_id, outbox.relates_to_actor_id,
	outbox.undone_by_outbox_object_id FROM outbox
`

// scanOutboxObjects returns the outbox objects in rows, the result of a
// selectOutboxObject query, without their relations. It returns err, the error of the
// query, when it is not nil. It closes rows.
func scanOutboxObjects(rows *sql.Rows, err error) ([]*OutboxObject, error) {
	if err != nil {
		return nil, fmt.Errorf("query the outbox objects: %w", err)
	}
	defer rows.Close()
	objects := []*OutboxObject{}
	for rows.Next() {
		o := &OutboxObject{}
		err := rows.Scan(
			&o.ID, database.Time(&o.CreatedAt), database.Time(&o.UpdatedAt),
			&o.IsHiddenFromHomepage, &o.PublicID, &o.Slug, &o.APTypeColumn, &o.APIDColumn,
			&o.APContextColumn, database.JSON(&o.ObjectData), &o.ActivityObjectAPIDColumn,
			&o.Source, database.JSON(&o.Revisions), database.Time(&o.APPublishedAtColumn),
			&o.VisibilityColumn, &o.Conversation, &o.LikesCount, &o.AnnouncesCount,
			&o.RepliesCount, &o.WebmentionsCount, database.JSON(&o.OGMetaColumn),
			&o.IsPinned, &o.IsTransient, &o.IsDeleted, &o.RelatesToInboxObjectID,
			&o.RelatesToOutboxObjectID, &o.RelatesToActorID, &o.UndoneByOutboxObjectID,
		)
		if err != nil {
			return nil, fmt.Errorf("scan an outbox object: %w", err)
		}
		objects = append(objects, o)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the outbox objects: %w", err)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("close the query of the outbox objects: %w", err)
	}
	return objects, nil
}

// loadOutboxObjectAttachments sets the attachments of outboxObject, each with its Upload.
// It returns the errors of the database.
func loadOutboxObjectAttachments(
	ctx context.Context, dbSession *database.Session, outboxObject *OutboxObject,
) error {
	rows, err := dbSession.Query(ctx,
		`SELECT outbox_object_attachment.id, outbox_object_attachment.created_at,
			outbox_object_attachment.filename, outbox_object_attachment.alt,
			outbox_object_attachment.outbox_object_id, outbox_object_attachment.upload_id,
			upload.id, upload.created_at, upload.content_type, upload.content_hash,
			upload.has_thumbnail, upload.blurhash, upload.width, upload.height
			FROM outbox_object_attachment
			JOIN upload ON upload.id = outbox_object_attachment.upload_id
			WHERE outbox_object_attachment.outbox_object_id = ?`, outboxObject.ID)
	if err != nil {
		return fmt.Errorf("query the attachments: %w", err)
	}
	defer rows.Close()
	outboxObject.OutboxObjectAttachments = []*OutboxObjectAttachment{}
	for rows.Next() {
		a := &OutboxObjectAttachment{Upload: &Upload{}}
		err := rows.Scan(
			&a.ID, database.Time(&a.CreatedAt), &a.Filename, &a.Alt, &a.OutboxObjectID,
			&a.UploadID, &a.Upload.ID, database.Time(&a.Upload.CreatedAt), &a.Upload.ContentType,
			&a.Upload.ContentHash, &a.Upload.HasThumbnail, &a.Upload.Blurhash, &a.Upload.Width,
			&a.Upload.Height,
		)
		if err != nil {
			return fmt.Errorf("scan an attachment: %w", err)
		}
		outboxObject.OutboxObjectAttachments = append(outboxObject.OutboxObjectAttachments, a)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read the attachments: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close the query of the attachments: %w", err)
	}
	return nil
}

// GetNotificationByID returns the notification with the ID notificationID, with its
// InboxObject and the actor of that object. It returns nil when there is none, and the
// errors of the database.
func GetNotificationByID(
	ctx context.Context, dbSession *database.Session, notificationID int64,
) (*Notification, error) {
	notification := &Notification{}
	err := dbSession.QueryRow(ctx, []any{
		&notification.ID, database.Time(&notification.CreatedAt), &notification.NotificationType,
		&notification.IsNew, &notification.ActorID, &notification.OutboxObjectID,
		&notification.InboxObjectID, &notification.WebmentionID, &notification.IsAccepted,
		&notification.IsRejected,
	}, `SELECT notifications.id, notifications.created_at, notifications.notification_type,
		notifications.is_new, notifications.actor_id, notifications.outbox_object_id,
		notifications.inbox_object_id, notifications.webmention_id,
		notifications.is_accepted, notifications.is_rejected
		FROM notifications WHERE notifications.id = ?`, notificationID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("query the notification %d: %w", notificationID, err)
	}

	if notification.InboxObjectID == nil {
		return notification, nil
	}
	inboxObjects, err := scanInboxObjects(dbSession.Query(ctx,
		selectInboxObject+"WHERE inbox.id = ?", notification.InboxObjectID))
	if err != nil {
		return nil, fmt.Errorf("load the object of the notification %d: %w", notificationID, err)
	}
	if len(inboxObjects) == 0 {
		return notification, nil
	}
	notification.InboxObject = inboxObjects[0]
	notification.InboxObject.ActorRelation, err = oneActorOrNil(dbSession.Query(ctx,
		selectActor+"WHERE actor.id = ?", notification.InboxObject.ActorID))
	if err != nil {
		return nil, fmt.Errorf("load the actor of the notification %d: %w", notificationID, err)
	}
	return notification, nil
}

// GetInboxObjectByAPID returns the inbox object with the ActivityPub ID apID, with its
// actor and the objects that it relates to. It returns nil when there is none, and the
// errors of the database.
func GetInboxObjectByAPID(
	ctx context.Context, dbSession *database.Session, apID string,
) (*InboxObject, error) {
	inboxObjects, err := scanInboxObjects(dbSession.Query(ctx,
		selectInboxObject+"WHERE inbox.ap_id = ?", apID))
	if err != nil {
		return nil, fmt.Errorf("look up the inbox object %s: %w", apID, err)
	}
	if len(inboxObjects) == 0 {
		return nil, nil
	}
	inboxObject := inboxObjects[0]

	inboxObject.ActorRelation, err = oneActorOrNil(dbSession.Query(ctx,
		selectActor+"WHERE actor.id = ?", inboxObject.ActorID))
	if err != nil {
		return nil, fmt.Errorf("load the actor of the inbox object %s: %w", apID, err)
	}
	if inboxObject.RelatesToInboxObjectID != nil {
		related, err := scanInboxObjects(dbSession.Query(ctx,
			selectInboxObject+"WHERE inbox.id = ?", inboxObject.RelatesToInboxObjectID))
		if err != nil {
			return nil, fmt.Errorf("load the related inbox object of the inbox object %s: %w", apID, err)
		}
		if len(related) > 0 {
			inboxObject.RelatesToInboxObject = related[0]
		}
	}
	if inboxObject.RelatesToOutboxObjectID != nil {
		related, err := scanOutboxObjects(dbSession.Query(ctx,
			selectOutboxObject+"WHERE outbox.id = ?", inboxObject.RelatesToOutboxObjectID))
		if err != nil {
			return nil, fmt.Errorf("load the related outbox object of the inbox object %s: %w", apID, err)
		}
		if len(related) > 0 {
			inboxObject.RelatesToOutboxObject = related[0]
		}
	}
	return inboxObject, nil
}

// GetInboxDeleteForActivityObjectAPID returns the Delete of the inbox whose object has
// the ID activityObjectAPID, with its actor and the objects that it relates to. It
// returns nil when there is none. It returns an error when there is more than one, and
// the errors of the database.
func GetInboxDeleteForActivityObjectAPID(
	ctx context.Context, dbSession *database.Session, activityObjectAPID string,
) (*InboxObject, error) {
	inboxObjects, err := scanInboxObjects(dbSession.Query(ctx,
		selectInboxObject+"WHERE inbox.ap_type = ? AND inbox.activity_object_ap_id = ?",
		"Delete", activityObjectAPID))
	if err != nil {
		return nil, fmt.Errorf("look up the Delete of %s: %w", activityObjectAPID, err)
	}
	if len(inboxObjects) == 0 {
		return nil, nil
	}
	// BUG(port): a second Delete for one object makes later Creates for that object fail.
	if len(inboxObjects) > 1 {
		return nil, fmt.Errorf("more than one Delete of %s", activityObjectAPID)
	}
	deleteObject := inboxObjects[0]

	deleteObject.ActorRelation, err = oneActorOrNil(dbSession.Query(ctx,
		selectActor+"WHERE actor.id = ?", deleteObject.ActorID))
	if err != nil {
		return nil, fmt.Errorf("load the actor of the Delete of %s: %w", activityObjectAPID, err)
	}
	if deleteObject.RelatesToInboxObjectID != nil {
		related, err := scanInboxObjects(dbSession.Query(ctx,
			selectInboxObject+"WHERE inbox.id = ?", deleteObject.RelatesToInboxObjectID))
		if err != nil {
			return nil, fmt.Errorf("load the related inbox object of the Delete of %s: %w", activityObjectAPID, err)
		}
		if len(related) > 0 {
			deleteObject.RelatesToInboxObject = related[0]
		}
	}
	if deleteObject.RelatesToOutboxObjectID != nil {
		related, err := scanOutboxObjects(dbSession.Query(ctx,
			selectOutboxObject+"WHERE outbox.id = ?", deleteObject.RelatesToOutboxObjectID))
		if err != nil {
			return nil, fmt.Errorf("load the related outbox object of the Delete of %s: %w", activityObjectAPID, err)
		}
		if len(related) > 0 {
			deleteObject.RelatesToOutboxObject = related[0]
		}
	}
	return deleteObject, nil
}

// GetOutboxObjectByAPID returns the outbox object with the ActivityPub ID apID. It loads
// its attachments with their uploads, the inbox object that it relates to with its actor,
// and the outbox object that it relates to with its attachments. It returns nil when
// there is none, and the errors of the database.
func GetOutboxObjectByAPID(
	ctx context.Context, dbSession *database.Session, apID string,
) (*OutboxObject, error) {
	outboxObjects, err := scanOutboxObjects(dbSession.Query(ctx,
		selectOutboxObject+"WHERE outbox.ap_id = ?", apID))
	if err != nil {
		return nil, fmt.Errorf("look up the outbox object %s: %w", apID, err)
	}
	if len(outboxObjects) == 0 {
		return nil, nil
	}
	outboxObject := outboxObjects[0]
	if err := loadOutboxObjectAttachments(ctx, dbSession, outboxObject); err != nil {
		return nil, fmt.Errorf("load the attachments of %s: %w", apID, err)
	}
	if outboxObject.RelatesToInboxObjectID != nil {
		related, err := scanInboxObjects(dbSession.Query(ctx,
			selectInboxObject+"WHERE inbox.id = ?", outboxObject.RelatesToInboxObjectID))
		if err != nil {
			return nil, fmt.Errorf("load the related inbox object of %s: %w", apID, err)
		}
		if len(related) > 0 {
			outboxObject.RelatesToInboxObject = related[0]
			related[0].ActorRelation, err = oneActorOrNil(dbSession.Query(ctx,
				selectActor+"WHERE actor.id = ?", related[0].ActorID))
			if err != nil {
				return nil, fmt.Errorf("load the actor of the related object of %s: %w", apID, err)
			}
		}
	}
	if outboxObject.RelatesToOutboxObjectID != nil {
		related, err := scanOutboxObjects(dbSession.Query(ctx,
			selectOutboxObject+"WHERE outbox.id = ?", outboxObject.RelatesToOutboxObjectID))
		if err != nil {
			return nil, fmt.Errorf("load the related outbox object of %s: %w", apID, err)
		}
		if len(related) > 0 {
			outboxObject.RelatesToOutboxObject = related[0]
			if err := loadOutboxObjectAttachments(ctx, dbSession, related[0]); err != nil {
				return nil, fmt.Errorf("load the attachments of the related object of %s: %w",
					apID, err)
			}
		}
	}
	return outboxObject, nil
}

// GetOutboxObjectBySlugAndShortID returns the outbox object that is not deleted, has the
// slug slug and has a public ID that starts with shortID, with its attachments and their
// uploads. shortID is a SQL LIKE pattern, as in the original. It returns nil when there is
// none. It returns an error when more than one object matches, and the errors of the
// database.
func GetOutboxObjectBySlugAndShortID(
	ctx context.Context, dbSession *database.Session, slug string, shortID string,
) (*OutboxObject, error) {
	outboxObjects, err := scanOutboxObjects(dbSession.Query(ctx,
		selectOutboxObject+`WHERE outbox.public_id LIKE ? AND outbox.slug = ?
			AND outbox.is_deleted IS 0`,
		shortID+"%", slug))
	if err != nil {
		return nil, fmt.Errorf("look up the outbox object %s/%s: %w", shortID, slug, err)
	}
	if len(outboxObjects) == 0 {
		return nil, nil
	}
	// BUG(port): an ambiguous shortID gives a 500.
	if len(outboxObjects) > 1 {
		return nil, fmt.Errorf("more than one outbox object matches %s/%s", shortID, slug)
	}
	outboxObject := outboxObjects[0]
	if err := loadOutboxObjectAttachments(ctx, dbSession, outboxObject); err != nil {
		return nil, fmt.Errorf("load the attachments of %s/%s: %w", shortID, slug, err)
	}
	return outboxObject, nil
}

// GetAnyboxObjectByAPID returns the object with the ActivityPub ID apID: from the outbox
// when apID starts with config.BaseURL, else from the inbox. It returns a nil interface
// when there is none, and the errors of the database.
func GetAnyboxObjectByAPID(
	ctx context.Context, dbSession *database.Session, apID string,
) (AnyboxObject, error) {
	if strings.HasPrefix(apID, config.BaseURL) {
		outboxObject, err := GetOutboxObjectByAPID(ctx, dbSession, apID)
		if err != nil {
			return nil, fmt.Errorf("get the local object %s: %w", apID, err)
		}
		if outboxObject == nil {
			return nil, nil
		}
		return outboxObject, nil
	}
	inboxObject, err := GetInboxObjectByAPID(ctx, dbSession, apID)
	if err != nil {
		return nil, fmt.Errorf("get the remote object %s: %w", apID, err)
	}
	if inboxObject == nil {
		return nil, nil
	}
	return inboxObject, nil
}

// GetWebmentionByID returns the Webmention with the ID webmentionID, with its
// OutboxObject. It returns nil when there is none, and the errors of the database.
func GetWebmentionByID(
	ctx context.Context, dbSession *database.Session, webmentionID int64,
) (*Webmention, error) {
	webmentionRow := &Webmention{}
	err := dbSession.QueryRow(ctx, []any{
		&webmentionRow.ID, database.Time(&webmentionRow.CreatedAt), &webmentionRow.IsDeleted,
		&webmentionRow.Source, database.JSON(&webmentionRow.SourceMicroformats),
		&webmentionRow.Target, &webmentionRow.OutboxObjectID, &webmentionRow.WebmentionType,
	}, `SELECT webmention.id, webmention.created_at, webmention.is_deleted,
		webmention.source, webmention.source_microformats, webmention.target,
		webmention.outbox_object_id, webmention.webmention_type
		FROM webmention WHERE webmention.id = ?`, webmentionID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("query the Webmention %d: %w", webmentionID, err)
	}
	outboxObjects, err := scanOutboxObjects(dbSession.Query(ctx,
		selectOutboxObject+"WHERE outbox.id = ?", webmentionRow.OutboxObjectID))
	if err != nil {
		return nil, fmt.Errorf("load the object of the Webmention %d: %w", webmentionID, err)
	}
	if len(outboxObjects) > 0 {
		webmentionRow.OutboxObject = outboxObjects[0]
	}
	return webmentionRow, nil
}

// getRepliesCount returns the number of objects of the inbox and the outbox that are not
// deleted and reply to the object with the ID repliedObjectAPID. It returns the errors of
// the database.
func getRepliesCount(
	ctx context.Context, dbSession *database.Session, repliedObjectAPID string,
) (int64, error) {
	var inboxCount int64
	err := dbSession.QueryRow(ctx, []any{&inboxCount},
		`SELECT count(inbox.id) FROM inbox
			WHERE json_extract(inbox.ap_object, '$.inReplyTo') = ? AND inbox.is_deleted IS 0`,
		repliedObjectAPID)
	if err != nil {
		return 0, fmt.Errorf("count the inbox replies to %s: %w", repliedObjectAPID, err)
	}
	var outboxCount int64
	err = dbSession.QueryRow(ctx, []any{&outboxCount},
		`SELECT count(outbox.id) FROM outbox
			WHERE json_extract(outbox.ap_object, '$.inReplyTo') = ? AND outbox.is_deleted IS 0`,
		repliedObjectAPID)
	if err != nil {
		return 0, fmt.Errorf("count the outbox replies to %s: %w", repliedObjectAPID, err)
	}
	return inboxCount + outboxCount, nil
}

// GetOutboxRepliesCount returns the number of replies to outboxObject: the objects that
// getRepliesCount counts and the Webmentions of the reply type. It returns the errors of
// the database. It is _get_outbox_replies_count of the original.
func GetOutboxRepliesCount(
	ctx context.Context, dbSession *database.Session, outboxObject *OutboxObject,
) (int64, error) {
	repliesCount, err := getRepliesCount(ctx, dbSession, outboxObject.APIDColumn)
	if err != nil {
		return 0, fmt.Errorf("count the replies to %s: %w", outboxObject.APIDColumn, err)
	}
	var webmentionsCount int64
	err = dbSession.QueryRow(ctx, []any{&webmentionsCount},
		`SELECT count(webmention.id) FROM webmention WHERE webmention.is_deleted IS 0
			AND webmention.outbox_object_id = ? AND webmention.webmention_type = ?`,
		outboxObject.ID, WebmentionTypeReply)
	if err != nil {
		return 0, fmt.Errorf("count the Webmention replies to %s: %w",
			outboxObject.APIDColumn, err)
	}
	return repliesCount + webmentionsCount, nil
}

// GetOutboxLikesCount returns the number of likes of outboxObject: the Likes of the inbox
// and the Webmentions of the like type, without the deleted ones. It returns the errors of
// the database. It is _get_outbox_likes_count of the original.
func GetOutboxLikesCount(
	ctx context.Context, dbSession *database.Session, outboxObject *OutboxObject,
) (int64, error) {
	var inboxCount int64
	err := dbSession.QueryRow(ctx, []any{&inboxCount},
		`SELECT count(inbox.id) FROM inbox WHERE inbox.ap_type = ?
			AND inbox.relates_to_outbox_object_id = ? AND inbox.is_deleted IS 0`,
		"Like", outboxObject.ID)
	if err != nil {
		return 0, fmt.Errorf("count the inbox likes of %s: %w", outboxObject.APIDColumn, err)
	}
	var webmentionsCount int64
	err = dbSession.QueryRow(ctx, []any{&webmentionsCount},
		`SELECT count(webmention.id) FROM webmention WHERE webmention.is_deleted IS 0
			AND webmention.outbox_object_id = ? AND webmention.webmention_type = ?`,
		outboxObject.ID, WebmentionTypeLike)
	if err != nil {
		return 0, fmt.Errorf("count the Webmention likes of %s: %w",
			outboxObject.APIDColumn, err)
	}
	return inboxCount + webmentionsCount, nil
}

// GetOutboxAnnouncesCount returns the number of shares of outboxObject: the Announces of
// the inbox and the Webmentions of the repost type, without the deleted ones. It returns
// the errors of the database. It is _get_outbox_announces_count of the original.
func GetOutboxAnnouncesCount(
	ctx context.Context, dbSession *database.Session, outboxObject *OutboxObject,
) (int64, error) {
	var inboxCount int64
	err := dbSession.QueryRow(ctx, []any{&inboxCount},
		`SELECT count(inbox.id) FROM inbox WHERE inbox.ap_type = ?
			AND inbox.relates_to_outbox_object_id = ? AND inbox.is_deleted IS 0`,
		"Announce", outboxObject.ID)
	if err != nil {
		return 0, fmt.Errorf("count the inbox shares of %s: %w", outboxObject.APIDColumn, err)
	}
	var webmentionsCount int64
	err = dbSession.QueryRow(ctx, []any{&webmentionsCount},
		`SELECT count(webmention.id) FROM webmention WHERE webmention.is_deleted IS 0
			AND webmention.outbox_object_id = ? AND webmention.webmention_type = ?`,
		outboxObject.ID, WebmentionTypeRepost)
	if err != nil {
		return 0, fmt.Errorf("count the Webmention shares of %s: %w",
			outboxObject.APIDColumn, err)
	}
	return inboxCount + webmentionsCount, nil
}

// SaveObjectToInbox saves the object rawObject that no activity delivered, hidden from the
// stream, and returns the new row. Use it to act on an object, for example to like it, or
// to fill the inbox from an actor that accepted a follow request. It does not commit.
//
// It returns an error when the object or its actor cannot be fetched or used, and the
// errors of the database.
func SaveObjectToInbox(
	ctx context.Context, dbSession *database.Session, rawObject RawObject,
) (*InboxObject, error) {
	actorID, err := GetActorID(rawObject)
	if err != nil {
		return nil, fmt.Errorf("get the actor ID of the object to save: %w", err)
	}
	objActor, err := FetchActor(ctx, dbSession, actorID, true)
	if err != nil {
		return nil, fmt.Errorf("fetch the actor %s of the object to save: %w", actorID, err)
	}

	ro, err := NewRemoteObject(rawObject, objActor)
	if err != nil {
		return nil, fmt.Errorf("make the object to save: %w", err)
	}

	apPublishedAt := datetime.Now()
	if value, ok := ro.APObject()["published"]; ok {
		published, ok := value.(string)
		if !ok {
			return nil, fmt.Errorf("read the published time of the object to save: %v is not a string", value)
		}
		t, err := datetime.ParseIsoformat(published)
		if err != nil {
			return nil, fmt.Errorf("parse the published time of the object to save: %w", err)
		}
		apPublishedAt = t
	}

	apID, err := ro.APID()
	if err != nil {
		return nil, fmt.Errorf("read the ID of the object to save: %w", err)
	}
	apURL, err := url.Parse(apID)
	if err != nil {
		return nil, fmt.Errorf("parse the ID %s of the object to save: %w", apID, err)
	}
	server := text.PyLower(apURL.Hostname())
	if server == "" {
		// The column server is NOT NULL, so the insert of the original fails.
		return nil, fmt.Errorf("read the server of the object to save: the ID %s has no host", apID)
	}
	apType, err := ro.APType()
	if err != nil {
		return nil, fmt.Errorf("read the type of the object %s: %w", apID, err)
	}
	apContext, err := ro.APContext()
	if err != nil {
		return nil, fmt.Errorf("read the context of the object %s: %w", apID, err)
	}
	conversation, err := FetchConversationRoot(ctx, dbSession, ro, false, 0)
	if err != nil {
		return nil, fmt.Errorf("find the conversation of the object %s: %w", apID, err)
	}
	activityObjectAPID, err := ro.ActivityObjectAPID()
	if err != nil {
		return nil, fmt.Errorf("read the object ID of the object %s: %w", apID, err)
	}
	ogMeta, err := OGMetaFromNote(ctx, dbSession, ro)
	if err != nil {
		return nil, fmt.Errorf("get the OG meta of the object %s: %w", apID, err)
	}
	inboxObject := &InboxObject{
		Server:                   server,
		ActorID:                  objActor.ID,
		APActorIDColumn:          objActor.APID(),
		APTypeColumn:             apType,
		APIDColumn:               apID,
		APContextColumn:          apContext,
		Conversation:             &conversation,
		APPublishedAtColumn:      apPublishedAt,
		ObjectData:               ObjectData(ro.APObject()),
		VisibilityColumn:         ro.Visibility(),
		RelatesToInboxObjectID:   nil,
		RelatesToOutboxObjectID:  nil,
		ActivityObjectAPIDColumn: activityObjectAPID,
		OGMetaColumn:             ogMeta,
		IsHiddenFromStream:       true,
	}

	if err := dbSession.Insert(ctx, inboxObject); err != nil {
		return nil, fmt.Errorf("insert the object %s: %w", apID, err)
	}
	inboxObject, err = GetInboxObjectByAPID(ctx, dbSession, apID)
	if err != nil {
		return nil, fmt.Errorf("refresh the object %s: %w", apID, err)
	}
	if inboxObject == nil {
		return nil, fmt.Errorf("the inserted object %s is missing", apID)
	}
	return inboxObject, nil
}

// PublicOutboxObjectsCount returns the number of public outbox objects that are not
// deleted. It returns the errors of the database.
func PublicOutboxObjectsCount(
	ctx context.Context, dbSession *database.Session,
) (int64, error) {
	var count int64
	if err := dbSession.QueryRow(ctx, []any{&count},
		"SELECT count(id) FROM outbox WHERE visibility = ? AND is_deleted IS 0",
		VisibilityPublic,
	); err != nil {
		return 0, fmt.Errorf("count the public outbox objects: %w", err)
	}
	return count, nil
}

// FetchActorCollection returns the actors of the collection at url. The only local
// collection is the followers, whose actors are saved actors. It fetches a remote
// collection, and returns its actors as remote actors.
//
// It returns an error for another URL under config.BaseURL, when the collection cannot be
// fetched or holds an item that is not a usable actor, and the errors of the database.
func FetchActorCollection(
	ctx context.Context, dbSession *database.Session, url string,
) ([]BaseActor, error) {
	if strings.HasPrefix(url, config.BaseURL) {
		if url == config.BaseURL+"/followers" {
			// The query of the original is the one of getFollowers.
			followers, err := getFollowers(ctx, dbSession)
			if err != nil {
				return nil, fmt.Errorf("load the followers collection: %w", err)
			}
			actors := []BaseActor{}
			for _, follower := range followers {
				actors = append(actors, follower.Actor)
			}
			return actors, nil
		}
		return nil, fmt.Errorf("internal collection for %s) not supported", url)
	}

	items, err := ParseCollection(ctx, url, nil, 0, 0)
	if err != nil {
		return nil, fmt.Errorf("read the actor collection %s: %w", url, err)
	}
	actors := []BaseActor{}
	for _, item := range items {
		rawActor, ok := asObject(item)
		if !ok {
			return nil, fmt.Errorf("read the actor collection %s: item %v is not an object", url, item)
		}
		actor, err := NewRemoteActor(ctx, rawActor, nil)
		if err != nil {
			return nil, fmt.Errorf("make a remote actor of the actor collection %s: %w", url, err)
		}
		actors = append(actors, actor)
	}
	return actors, nil
}

// ReplyTreeNode is one reply, or the root, of the tree of a conversation. APObject or
// WmReply is set.
type ReplyTreeNode struct {
	// APObject is the object of the node, or nil when the node is a Webmention reply.
	APObject AnyboxObject
	// WmReply is the Webmention reply of the node, or nil.
	WmReply *WebmentionReply
	// Children are the replies to the node, the oldest first.
	Children []*ReplyTreeNode
	// IsRequested tells whether the node is the object that the page shows.
	IsRequested bool
	// IsRoot tells whether the node is the root of the tree.
	IsRoot bool
}

// PublishedAt returns the time of APObject, or else of WmReply. It panics when both are
// nil.
func (n *ReplyTreeNode) PublishedAt() time.Time {
	if n.APObject != nil {
		// APObject is a saved object, which reads the time from a column: it always has one,
		// and returns no error.
		publishedAt, _, _ := n.APObject.APPublishedAt()
		return publishedAt
	}
	if n.WmReply != nil {
		return n.WmReply.PublishedAt
	}
	panic("Should never happen")
}

// GetRepliesTree returns the tree of the conversation of requestedObject. It holds the
// Notes, Pages, Articles and Questions of the inbox and the outbox that are not deleted.
// Unless isCurrentUserAdmin, it holds only the public and unlisted ones. When
// requestedObject has no conversation, the tree is that object alone. The root is the
// object that is not a reply, or else the oldest one.
//
// It returns an error when more than one object is not a reply, when no object is in the
// tree, when an "inReplyTo" is not usable, when the replies form a cycle, and the errors
// of the database.
func GetRepliesTree(
	ctx context.Context, dbSession *database.Session, requestedObject AnyboxObject,
	isCurrentUserAdmin bool,
) (*ReplyTreeNode, error) {
	// XXX: PeerTube video don't use context
	var treeNodes []AnyboxObject
	var conversation *string
	switch o := requestedObject.(type) {
	case *InboxObject:
		conversation = o.Conversation
	case *OutboxObject:
		conversation = o.Conversation
	}
	if conversation == nil {
		treeNodes = []AnyboxObject{requestedObject}
	} else {
		allowedVisibility := []VisibilityEnum{VisibilityPublic, VisibilityUnlisted}
		if isCurrentUserAdmin {
			allowedVisibility = []VisibilityEnum{
				VisibilityPublic, VisibilityUnlisted, VisibilityFollowersOnly, VisibilityDirect,
			}
		}

		// PERF(port): one more query for each object loads its actor or its attachments.
		// The fast version joins them in the two queries of the conversation, as the
		// original does.
		inboxObjects, err := scanInboxObjects(dbSession.Query(ctx,
			selectInboxObject+`WHERE inbox.conversation = ?
				AND inbox.ap_type IN ('Note', 'Page', 'Article', 'Question')
				AND inbox.is_deleted IS 0
				AND inbox.visibility IN (SELECT value FROM json_each(?))`,
			*conversation, allowedVisibility))
		if err != nil {
			return nil, fmt.Errorf("load the inbox objects of the conversation %s: %w", *conversation, err)
		}
		for _, inboxObject := range inboxObjects {
			inboxObject.ActorRelation, err = oneActorOrNil(dbSession.Query(ctx,
				selectActor+"WHERE actor.id = ?", inboxObject.ActorID))
			if err != nil {
				return nil, fmt.Errorf("load the actor of the inbox object %s of the replies tree: %w",
					inboxObject.APIDColumn, err)
			}
			treeNodes = append(treeNodes, inboxObject)
		}

		outboxObjects, err := scanOutboxObjects(dbSession.Query(ctx,
			selectOutboxObject+`WHERE outbox.conversation = ? AND outbox.is_deleted IS 0
				AND outbox.ap_type IN ('Note', 'Page', 'Article', 'Question')
				AND outbox.visibility IN (SELECT value FROM json_each(?))`,
			*conversation, allowedVisibility))
		if err != nil {
			return nil, fmt.Errorf("load the outbox objects of the conversation %s: %w", *conversation, err)
		}
		for _, outboxObject := range outboxObjects {
			if err := loadOutboxObjectAttachments(ctx, dbSession, outboxObject); err != nil {
				return nil, fmt.Errorf("load the attachments of the outbox object %s: %w", outboxObject.APIDColumn, err)
			}
			treeNodes = append(treeNodes, outboxObject)
		}
	}
	// noParent holds the objects with no "inReplyTo", the None key of the original.
	var noParent []AnyboxObject
	nodesByInReplyTo := map[string][]AnyboxObject{}
	for _, node := range treeNodes {
		switch inReplyTo := node.APObject()["inReplyTo"].(type) {
		case nil:
			noParent = append(noParent, node)
		case string:
			nodesByInReplyTo[inReplyTo] = append(nodesByInReplyTo[inReplyTo], node)
		case map[string]any, RawObject, []any:
			// BUG(port): an "inReplyTo" that is an object or a list gives a 500.
			return nil, fmt.Errorf("index the replies tree: inReplyTo %v is not a string", inReplyTo)
		}
	}
	slog.InfoContext(ctx, fmt.Sprintf("None: %v, %v", noParent, nodesByInReplyTo))

	if len(noParent) > 1 {
		// BUG(port): two objects without inReplyTo in one conversation give a 500 on the
		// object page.
		apObjects := []RawObject{}
		for _, n := range treeNodes {
			apObjects = append(apObjects, n.APObject())
		}
		return nil, fmt.Errorf("Invalid replies tree: %v", apObjects)
	}

	// The saved objects read their ID from a column, so APID returns no error.
	requestedAPID, _ := requestedObject.APID()

	// path holds the AP IDs of the nodes from the root to the current node.
	path := map[string]bool{}
	var getReplyNodeChildren func(
		node *ReplyTreeNode, index map[string][]AnyboxObject,
	) ([]*ReplyTreeNode, error)
	getReplyNodeChildren = func(
		node *ReplyTreeNode, index map[string][]AnyboxObject,
	) ([]*ReplyTreeNode, error) {
		var children []*ReplyTreeNode
		nodeAPID, _ := node.APObject.APID()
		// BUG(port): a cycle of inReplyTo gives a 500.
		if path[nodeAPID] {
			return nil, fmt.Errorf("build the replies tree of %s: the replies form a cycle", nodeAPID)
		}
		path[nodeAPID] = true
		defer delete(path, nodeAPID)
		for _, child := range index[nodeAPID] {
			childAPID, _ := child.APID()
			childNode := &ReplyTreeNode{
				APObject:    child,
				WmReply:     nil,
				IsRequested: childAPID == requestedAPID,
				Children:    nil,
			}
			grandchildren, err := getReplyNodeChildren(childNode, index)
			if err != nil {
				return nil, fmt.Errorf("get the replies to %s: %w", childAPID, err)
			}
			childNode.Children = grandchildren
			children = append(children, childNode)
		}

		slices.SortStableFunc(children, func(a, b *ReplyTreeNode) int {
			return a.PublishedAt().Compare(b.PublishedAt())
		})
		return children, nil
	}

	var rootAPObject AnyboxObject
	switch {
	case len(noParent) > 0:
		rootAPObject = noParent[0]
	case len(treeNodes) > 0:
		sortedNodes := slices.Clone(treeNodes)
		slices.SortStableFunc(sortedNodes, func(a, b AnyboxObject) int {
			// The saved objects always have the time, and return no error.
			aPublishedAt, _, _ := a.APPublishedAt()
			bPublishedAt, _, _ := b.APPublishedAt()
			return aPublishedAt.Compare(bPublishedAt)
		})
		rootAPObject = sortedNodes[0]
	default:
		return nil, errors.New("no object in the replies tree")
	}

	rootAPID, _ := rootAPObject.APID()
	rootNode := &ReplyTreeNode{
		APObject:    rootAPObject,
		WmReply:     nil,
		IsRoot:      true,
		IsRequested: rootAPID == requestedAPID,
		Children:    nil,
	}
	children, err := getReplyNodeChildren(rootNode, nodesByInReplyTo)
	if err != nil {
		return nil, fmt.Errorf("get the replies to the root %s: %w", rootAPID, err)
	}
	rootNode.Children = children
	return rootNode, nil
}

// PORT STATUS: confidence=medium todos=1
