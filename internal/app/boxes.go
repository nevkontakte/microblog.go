// Translated from app/boxes.py.

package app

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/url"
	"slices"
	"strings"
	"time"
	"uuid"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"github.com/nevkontakte/microblog.go/internal/config"
	"github.com/nevkontakte/microblog.go/internal/database"
	"github.com/nevkontakte/microblog.go/internal/datetime"
	"github.com/nevkontakte/microblog.go/internal/text"
	"github.com/nevkontakte/microblog.go/internal/urlcheck"
	"github.com/nevkontakte/microblog.go/internal/webmention"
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
	return !slices.Contains(config.Cfg.DisabledNotifications, value)
}

// AllocateOutboxID returns the public ID of a new object of the outbox: a random UUID of
// version 4 as 32 lower-case hexadecimal digits.
func AllocateOutboxID() string {
	id := uuid.NewV4()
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
		return nil, fmt.Errorf("get the OG meta of the new outbox object %s: %w", apID, err)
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

// SendUnblock undoes the Block of the actor with the ID apActorID, and commits.
//
// It returns an error when no outbox object that is not deleted has the actor as its
// object, when more than one has, when the actor cannot be fetched, and the errors of
// the database.
func SendUnblock(ctx context.Context, dbSession *database.Session, apActorID string) error {
	actor, err := FetchActor(ctx, dbSession, apActorID, true)
	if err != nil {
		return fmt.Errorf("fetch the actor %s to unblock: %w", apActorID, err)
	}

	// No filter on the type of the activity, as in the original.
	rows, err := dbSession.Query(ctx,
		`SELECT outbox.ap_id FROM outbox
			WHERE outbox.activity_object_ap_id = ? AND outbox.is_deleted IS 0`,
		actor.APID())
	if err != nil {
		return fmt.Errorf("query the Block of %s: %w", apActorID, err)
	}
	defer rows.Close()
	var blockActivityAPID *string
	for rows.Next() {
		if blockActivityAPID != nil {
			return fmt.Errorf("query the Block of %s: more than one activity matches", apActorID)
		}
		if err := rows.Scan(&blockActivityAPID); err != nil {
			return fmt.Errorf("scan the Block of %s: %w", apActorID, err)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read the Block of %s: %w", apActorID, err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close the query of the Block of %s: %w", apActorID, err)
	}
	if blockActivityAPID == nil {
		// BUG(port): the query has no type filter, so a live Follow alone is undone in
		// place of a Block, and without any live activity the request gives a 500.
		return fmt.Errorf("No Block activity for %s", apActorID)
	}

	if err := sendUndo(ctx, dbSession, *blockActivityAPID); err != nil {
		return fmt.Errorf("undo the Block of %s: %w", apActorID, err)
	}

	if err := dbSession.Commit(ctx); err != nil {
		return fmt.Errorf("commit the unblock of %s: %w", apActorID, err)
	}
	return nil
}

// SendBlock blocks the actor with the ID apActorID, and commits. It also undoes the
// Follow of the actor, rejects and removes the actor as a follower, queues the Block for
// delivery, and adds a notification.
//
// It returns an error when the actor cannot be fetched or has no usable inbox, and the
// errors of the database.
func SendBlock(ctx context.Context, dbSession *database.Session, apActorID string) error {
	slog.InfoContext(ctx, "Blocking "+apActorID)
	actor, err := FetchActor(ctx, dbSession, apActorID, true)
	if err != nil {
		return fmt.Errorf("fetch the actor %s to block: %w", apActorID, err)
	}
	actor.IsBlocked = true
	if err := dbSession.Update(ctx, actor, "is_blocked"); err != nil {
		return fmt.Errorf("mark the actor %s as blocked: %w", apActorID, err)
	}

	// 1. Unfollow the actor
	// The ID of the actor is unique in following and in follower, so each query gives at
	// most one row.
	var followActivityAPID string
	err = dbSession.QueryRow(ctx, []any{&followActivityAPID},
		`SELECT outbox.ap_id FROM following JOIN outbox ON outbox.id = following.outbox_object_id
			WHERE following.ap_actor_id = ?`,
		actor.APID())
	switch {
	case errors.Is(err, sql.ErrNoRows):
		// The actor is not followed.
	case err != nil:
		return fmt.Errorf("query the Follow of %s: %w", apActorID, err)
	default:
		if err := sendUndo(ctx, dbSession, followActivityAPID); err != nil {
			return fmt.Errorf("unfollow %s: %w", apActorID, err)
		}
	}

	// 2. If the blocked actor is a follower, reject the follow request
	var followerID int64
	var followAPID string
	err = dbSession.QueryRow(ctx, []any{&followerID, &followAPID},
		`SELECT follower.id, inbox.ap_id FROM follower JOIN inbox ON inbox.id = follower.inbox_object_id
			WHERE follower.ap_actor_id = ?`,
		actor.APID())
	switch {
	case errors.Is(err, sql.ErrNoRows):
		// The actor is not a follower.
	case err != nil:
		return fmt.Errorf("query the follower %s: %w", apActorID, err)
	default:
		follow, err := GetInboxObjectByAPID(ctx, dbSession, followAPID)
		if err != nil {
			return fmt.Errorf("load the Follow %s of the follower: %w", followAPID, err)
		}
		if err := sendReject(ctx, dbSession, actor, follow); err != nil {
			return fmt.Errorf("reject the follower %s: %w", apActorID, err)
		}
		if _, err := dbSession.Exec(ctx,
			"DELETE FROM follower WHERE follower.id = ?", followerID,
		); err != nil {
			return fmt.Errorf("delete the follower %s: %w", apActorID, err)
		}
	}

	// 3. Send a block
	blockID := AllocateOutboxID()
	block := RawObject{
		"@context": ASExtendedCtx,
		"id":       OutboxObjectID(blockID),
		"type":     "Block",
		"actor":    LocalActor.APID(),
		"object":   actor.APID(),
	}
	outboxObject, err := SaveOutboxObject(ctx, dbSession, blockID, block, SaveOutboxObjectOptions{})
	if err != nil {
		return fmt.Errorf("save the Block of %s: %w", apActorID, err)
	}
	if outboxObject.ID == 0 {
		return fmt.Errorf("Should never happen: save the Block of %s: the new outbox object has no ID",
			apActorID)
	}

	inboxURL, err := actor.InboxURL()
	if err != nil {
		return fmt.Errorf("read the inbox of the blocked actor %s: %w", apActorID, err)
	}
	if _, err := NewOutgoingActivity(ctx, dbSession, inboxURL, NewOutgoingActivityOptions{
		OutboxObjectID: &outboxObject.ID,
	}); err != nil {
		return fmt.Errorf("queue the Block for %s: %w", inboxURL, err)
	}

	// 4. Create a notification
	if IsNotificationEnabled(NotificationTypeBlock) {
		notificationType := NotificationTypeBlock
		notif := &Notification{
			NotificationType: &notificationType,
			ActorID:          &actor.ID,
			OutboxObjectID:   &outboxObject.ID,
		}
		if err := dbSession.Insert(ctx, notif); err != nil {
			return fmt.Errorf("insert the Block notification of %s: %w", apActorID, err)
		}
	}

	if err := dbSession.Commit(ctx); err != nil {
		return fmt.Errorf("commit the block of %s: %w", apActorID, err)
	}
	return nil
}

// SendDelete deletes the outbox object with the ID apObjectID, queues a Delete for its
// recipients, updates the reply count of the object that it replies to, and commits.
//
// It returns an error when the outbox has no such object, when the recipients cannot be
// computed, and the errors of the database.
func SendDelete(ctx context.Context, dbSession *database.Session, apObjectID string) error {
	outboxObjectToDelete, err := GetOutboxObjectByAPID(ctx, dbSession, apObjectID)
	if err != nil {
		return fmt.Errorf("look up the object %s to delete: %w", apObjectID, err)
	}
	if outboxObjectToDelete == nil {
		// BUG(port): the admin delete of an unknown object gives a 500.
		return fmt.Errorf("%s not found in the outbox, cannot delete it", apObjectID)
	}

	deleteID := AllocateOutboxID()
	// FIXME addressing
	deleteActivity := RawObject{
		"@context": ASExtendedCtx,
		"id":       OutboxObjectID(deleteID),
		"type":     "Delete",
		"actor":    config.ID,
		"object": RawObject{
			"type": "Tombstone",
			"id":   apObjectID,
		},
	}
	outboxObject, err := SaveOutboxObject(ctx, dbSession, deleteID, deleteActivity,
		SaveOutboxObjectOptions{RelatesToOutboxObjectID: &outboxObjectToDelete.ID})
	if err != nil {
		return fmt.Errorf("save the Delete of %s: %w", apObjectID, err)
	}
	if outboxObject.ID == 0 {
		return fmt.Errorf("Should never happen: save the Delete of %s: the new outbox object has no ID",
			apObjectID)
	}

	outboxObjectToDelete.IsDeleted = true
	if err := dbSession.Update(ctx, outboxObjectToDelete, "is_deleted"); err != nil {
		return fmt.Errorf("mark %s as deleted: %w", apObjectID, err)
	}

	// Compute the original recipients
	recipients, err := computeRecipients(ctx, dbSession, outboxObjectToDelete.APObject())
	if err != nil {
		return fmt.Errorf("compute the recipients of the Delete of %s: %w", apObjectID, err)
	}
	for _, rcp := range slices.Sorted(maps.Keys(recipients)) {
		if _, err := NewOutgoingActivity(ctx, dbSession, rcp, NewOutgoingActivityOptions{
			OutboxObjectID: &outboxObject.ID,
		}); err != nil {
			return fmt.Errorf("queue the Delete for %s: %w", rcp, err)
		}
	}

	// Revert side effects
	inReplyTo, err := outboxObjectToDelete.InReplyTo()
	if err != nil {
		return fmt.Errorf("read the inReplyTo of the deleted object %s: %w", apObjectID, err)
	}
	if inReplyTo != nil && *inReplyTo != "" {
		repliedObject, err := GetAnyboxObjectByAPID(ctx, dbSession, *inReplyTo)
		if err != nil {
			return fmt.Errorf("look up the object %s that the deleted object replies to: %w", *inReplyTo, err)
		}
		switch replied := repliedObject.(type) {
		case *OutboxObject:
			// Different helper here because we also count webmentions
			newRepliesCount, err := GetOutboxRepliesCount(ctx, dbSession, replied)
			if err != nil {
				return fmt.Errorf("count the replies of the local object %s: %w", *inReplyTo, err)
			}
			replied.RepliesCount = newRepliesCount
			if err := dbSession.Update(ctx, replied, "replies_count"); err != nil {
				return fmt.Errorf("update the replies count of the local object %s after the delete: %w",
					*inReplyTo, err)
			}
		case *InboxObject:
			newRepliesCount, err := getRepliesCount(ctx, dbSession, replied.APIDColumn)
			if err != nil {
				return fmt.Errorf("count the replies of the remote object %s: %w", *inReplyTo, err)
			}
			replied.RepliesCount = newRepliesCount
			if err := dbSession.Update(ctx, replied, "replies_count"); err != nil {
				return fmt.Errorf("update the replies count of the remote object %s after the delete: %w",
					*inReplyTo, err)
			}
		default:
			slog.InfoContext(ctx, *inReplyTo+" not found")
		}
	}

	if err := dbSession.Commit(ctx); err != nil {
		return fmt.Errorf("commit the delete of %s: %w", apObjectID, err)
	}
	return nil
}

// SendLike likes the object with the ID apObjectID, queues the Like for its actor, and
// commits. When the inbox does not have the object, it first fetches, saves and commits
// it.
//
// It returns an error when the object cannot be fetched or saved, when the saved object
// has another ID than apObjectID, when its actor has no usable inbox, and the errors of
// the database.
func SendLike(ctx context.Context, dbSession *database.Session, apObjectID string) error {
	inboxObject, err := GetInboxObjectByAPID(ctx, dbSession, apObjectID)
	if err != nil {
		return fmt.Errorf("look up the object %s to like: %w", apObjectID, err)
	}
	if inboxObject == nil {
		slog.InfoContext(ctx, "Saving unknwown object "+apObjectID)
		fetchID, err := GetID(apObjectID)
		if err != nil {
			return fmt.Errorf("get the ID of the object to like: %w", err)
		}
		rawObject, err := Fetch(ctx, fetchID, nil, false)
		if err != nil {
			return fmt.Errorf("fetch the object %s to like: %w", apObjectID, err)
		}
		if _, err := SaveObjectToInbox(ctx, dbSession, rawObject); err != nil {
			return fmt.Errorf("save the object %s to like: %w", apObjectID, err)
		}
		if err := dbSession.Commit(ctx); err != nil {
			return fmt.Errorf("commit the object %s to like: %w", apObjectID, err)
		}
		// XXX: we need to reload it as lazy-loading the actor will fail
		// (asyncio SQLAlchemy issue)
		inboxObject, err = GetInboxObjectByAPID(ctx, dbSession, apObjectID)
		if err != nil {
			return fmt.Errorf("reload the object %s to like: %w", apObjectID, err)
		}
		if inboxObject == nil {
			// BUG(port): when the ID of the fetched object is not apObjectID, the object
			// stays saved and the request gives a 500.
			return fmt.Errorf("Should never happen: the liked object %s is not in the inbox after the save",
				apObjectID)
		}
	}

	likeID := AllocateOutboxID()
	like := RawObject{
		"@context": ASCtx,
		"id":       OutboxObjectID(likeID),
		"type":     "Like",
		"actor":    config.ID,
		"object":   apObjectID,
	}
	outboxObject, err := SaveOutboxObject(ctx, dbSession, likeID, like,
		SaveOutboxObjectOptions{RelatesToInboxObjectID: &inboxObject.ID})
	if err != nil {
		return fmt.Errorf("save the Like of %s: %w", apObjectID, err)
	}
	if outboxObject.ID == 0 {
		return fmt.Errorf("Should never happen: save the Like of %s: the new outbox object has no ID",
			apObjectID)
	}

	inboxObject.LikedViaOutboxObjectAPID = &outboxObject.APIDColumn
	if err := dbSession.Update(ctx, inboxObject, "liked_via_outbox_object_ap_id"); err != nil {
		return fmt.Errorf("mark %s as liked: %w", apObjectID, err)
	}

	inboxURL, err := inboxObject.ActorRelation.InboxURL()
	if err != nil {
		return fmt.Errorf("read the inbox of the actor of the liked object %s: %w", apObjectID, err)
	}
	if _, err := NewOutgoingActivity(ctx, dbSession, inboxURL, NewOutgoingActivityOptions{
		OutboxObjectID: &outboxObject.ID,
	}); err != nil {
		return fmt.Errorf("queue the Like for %s: %w", inboxURL, err)
	}
	if err := dbSession.Commit(ctx); err != nil {
		return fmt.Errorf("commit the like of %s: %w", apObjectID, err)
	}
	return nil
}

// SendAnnounce shares the object with the ID apObjectID with the followers, queues the
// Announce, and commits. When the inbox does not have the object, it first fetches, saves
// and commits it.
//
// It returns an error when the object is not public or unlisted, in the cases of
// SendLike, and when the recipients cannot be computed.
func SendAnnounce(ctx context.Context, dbSession *database.Session, apObjectID string) error {
	inboxObject, err := GetInboxObjectByAPID(ctx, dbSession, apObjectID)
	if err != nil {
		return fmt.Errorf("look up the object %s to announce: %w", apObjectID, err)
	}
	if inboxObject == nil {
		slog.InfoContext(ctx, "Saving unknwown object "+apObjectID)
		fetchID, err := GetID(apObjectID)
		if err != nil {
			return fmt.Errorf("get the ID of the object to announce: %w", err)
		}
		rawObject, err := Fetch(ctx, fetchID, nil, false)
		if err != nil {
			return fmt.Errorf("fetch the object %s to announce: %w", apObjectID, err)
		}
		if _, err := SaveObjectToInbox(ctx, dbSession, rawObject); err != nil {
			return fmt.Errorf("save the object %s to announce: %w", apObjectID, err)
		}
		if err := dbSession.Commit(ctx); err != nil {
			return fmt.Errorf("commit the object %s to announce: %w", apObjectID, err)
		}
		// XXX: we need to reload it as lazy-loading the actor will fail
		// (asyncio SQLAlchemy issue)
		inboxObject, err = GetInboxObjectByAPID(ctx, dbSession, apObjectID)
		if err != nil {
			return fmt.Errorf("reload the object %s to announce: %w", apObjectID, err)
		}
		if inboxObject == nil {
			// BUG(port): when the ID of the fetched object is not apObjectID, the object
			// stays saved and the request gives a 500.
			return fmt.Errorf("Should never happen: the announced object %s is not in the inbox after the save",
				apObjectID)
		}
	}

	if v := inboxObject.Visibility(); v != VisibilityPublic && v != VisibilityUnlisted {
		// BUG(port): the share of a followers-only or direct object gives a 500.
		return errors.New("Cannot announce non-public object")
	}

	announceID := AllocateOutboxID()
	announce := RawObject{
		"@context": ASCtx,
		"id":       OutboxObjectID(announceID),
		"type":     "Announce",
		"actor":    config.ID,
		"object":   apObjectID,
		"to":       []any{ASPublic},
		"cc": []any{
			config.BaseURL + "/followers",
			inboxObject.APActorIDColumn,
		},
	}
	outboxObject, err := SaveOutboxObject(ctx, dbSession, announceID, announce,
		SaveOutboxObjectOptions{RelatesToInboxObjectID: &inboxObject.ID})
	if err != nil {
		return fmt.Errorf("save the Announce of %s: %w", apObjectID, err)
	}
	if outboxObject.ID == 0 {
		return fmt.Errorf("Should never happen: save the Announce of %s: the new outbox object has no ID",
			apObjectID)
	}

	inboxObject.AnnouncedViaOutboxObjectAPID = &outboxObject.APIDColumn
	if err := dbSession.Update(ctx, inboxObject, "announced_via_outbox_object_ap_id"); err != nil {
		return fmt.Errorf("mark %s as announced: %w", apObjectID, err)
	}

	recipients, err := computeRecipients(ctx, dbSession, announce)
	if err != nil {
		return fmt.Errorf("compute the recipients of the Announce of %s: %w", apObjectID, err)
	}
	for _, rcp := range slices.Sorted(maps.Keys(recipients)) {
		if _, err := NewOutgoingActivity(ctx, dbSession, rcp, NewOutgoingActivityOptions{
			OutboxObjectID: &outboxObject.ID,
		}); err != nil {
			return fmt.Errorf("queue the Announce for %s: %w", rcp, err)
		}
	}

	if err := dbSession.Commit(ctx); err != nil {
		return fmt.Errorf("commit the announce of %s: %w", apObjectID, err)
	}
	return nil
}

// SendFollow sends a Follow to the actor with the ID apActorID, and commits. It returns
// the errors of SendFollowNoCommit and of the commit.
func SendFollow(ctx context.Context, dbSession *database.Session, apActorID string) error {
	if err := SendFollowNoCommit(ctx, dbSession, apActorID); err != nil {
		return fmt.Errorf("follow %s: %w", apActorID, err)
	}
	if err := dbSession.Commit(ctx); err != nil {
		return fmt.Errorf("commit the follow of %s: %w", apActorID, err)
	}
	return nil
}

// SendFollowNoCommit saves a Follow of the actor with the ID apActorID and queues it for
// delivery. It does not commit: the caller does. It is _send_follow of the original.
//
// It returns an error when the actor cannot be fetched or has no usable inbox, and the
// errors of the database.
func SendFollowNoCommit(
	ctx context.Context, dbSession *database.Session, apActorID string,
) error {
	actor, err := FetchActor(ctx, dbSession, apActorID, true)
	if err != nil {
		return fmt.Errorf("fetch the actor %s to follow: %w", apActorID, err)
	}

	followID := AllocateOutboxID()
	follow := RawObject{
		"@context": ASCtx,
		"id":       OutboxObjectID(followID),
		"type":     "Follow",
		"actor":    config.ID,
		"object":   apActorID,
	}

	outboxObject, err := SaveOutboxObject(ctx, dbSession, followID, follow,
		SaveOutboxObjectOptions{RelatesToActorID: &actor.ID})
	if err != nil {
		return fmt.Errorf("save the Follow of %s: %w", apActorID, err)
	}
	if outboxObject.ID == 0 {
		return fmt.Errorf("Should never happen: save the Follow of %s: the new outbox object has no ID",
			apActorID)
	}

	inboxURL, err := actor.InboxURL()
	if err != nil {
		return fmt.Errorf("read the inbox of the followed actor %s: %w", apActorID, err)
	}
	if _, err := NewOutgoingActivity(ctx, dbSession, inboxURL, NewOutgoingActivityOptions{
		OutboxObjectID: &outboxObject.ID,
	}); err != nil {
		return fmt.Errorf("queue the Follow for %s: %w", inboxURL, err)
	}

	// Caller should commit
	return nil
}

// SendUndo undoes the Follow, Like, Announce or Block with the ID apObjectID, and
// commits. It returns the errors of sendUndo and of the commit.
func SendUndo(ctx context.Context, dbSession *database.Session, apObjectID string) error {
	if err := sendUndo(ctx, dbSession, apObjectID); err != nil {
		return fmt.Errorf("undo %s: %w", apObjectID, err)
	}
	if err := dbSession.Commit(ctx); err != nil {
		return fmt.Errorf("commit the undo of %s: %w", apObjectID, err)
	}
	return nil
}

// sendUndo saves an Undo of the outbox object with the ID apObjectID, queues it for
// delivery, marks the object as deleted and reverts what the object did. It does not
// commit: the caller does.
//
// It returns an error when the outbox has no such object, when the object is not a
// Follow, a Like, an Announce or a Block, when the target of the object is missing or
// unknown, and the errors of the fetches and of the database.
func sendUndo(ctx context.Context, dbSession *database.Session, apObjectID string) error {
	outboxObjectToUndo, err := GetOutboxObjectByAPID(ctx, dbSession, apObjectID)
	if err != nil {
		return fmt.Errorf("look up the activity %s to undo: %w", apObjectID, err)
	}
	if outboxObjectToUndo == nil {
		// BUG(port): the admin undo of an unknown activity gives a 500.
		return fmt.Errorf("%s not found in the outbox, cannot undo it", apObjectID)
	}

	if !slices.Contains([]string{"Follow", "Like", "Announce", "Block"}, outboxObjectToUndo.APTypeColumn) {
		// BUG(port): the admin undo of another type, such as a Note, gives a 500.
		return fmt.Errorf("Cannot build Undo for %s activity", outboxObjectToUndo.APTypeColumn)
	}

	undoID := AllocateOutboxID()
	undo := RawObject{
		"@context": ASCtx,
		"id":       OutboxObjectID(undoID),
		"type":     "Undo",
		"actor":    config.ID,
		"object":   RemoveContext(outboxObjectToUndo.APObject()),
	}

	outboxObject, err := SaveOutboxObject(ctx, dbSession, undoID, undo,
		SaveOutboxObjectOptions{RelatesToOutboxObjectID: &outboxObjectToUndo.ID})
	if err != nil {
		return fmt.Errorf("save the Undo of %s: %w", apObjectID, err)
	}
	if outboxObject.ID == 0 {
		return fmt.Errorf("Should never happen: save the Undo of %s: the new outbox object has no ID",
			apObjectID)
	}

	outboxObjectToUndo.UndoneByOutboxObjectID = &outboxObject.ID
	outboxObjectToUndo.IsDeleted = true
	if err := dbSession.Update(
		ctx, outboxObjectToUndo, "undone_by_outbox_object_id", "is_deleted",
	); err != nil {
		return fmt.Errorf("mark %s as undone: %w", apObjectID, err)
	}

	switch outboxObjectToUndo.APTypeColumn {
	case "Follow":
		followedActorID := outboxObjectToUndo.ActivityObjectAPIDColumn
		if followedActorID == nil || *followedActorID == "" {
			// BUG(port): a Follow without "object", which a client can post to the outbox,
			// gives a 500.
			return fmt.Errorf("Should never happen: the outbox Follow %s to undo has no object", apObjectID)
		}
		followedActor, err := FetchActor(ctx, dbSession, *followedActorID, true)
		if err != nil {
			return fmt.Errorf("fetch the followed actor %s: %w", *followedActorID, err)
		}
		inboxURL, err := followedActor.InboxURL()
		if err != nil {
			return fmt.Errorf("read the inbox of the unfollowed actor %s: %w", *followedActorID, err)
		}
		if _, err := NewOutgoingActivity(ctx, dbSession, inboxURL, NewOutgoingActivityOptions{
			OutboxObjectID: &outboxObject.ID,
		}); err != nil {
			return fmt.Errorf("queue the Undo of the Follow for %s: %w", inboxURL, err)
		}
		// Also remove the follow from the following collection
		if _, err := dbSession.Exec(ctx,
			"DELETE FROM following WHERE following.ap_actor_id = ?", followedActor.APID(),
		); err != nil {
			return fmt.Errorf("remove %s from the following collection: %w", *followedActorID, err)
		}
	case "Like":
		likedObjectAPID := outboxObjectToUndo.ActivityObjectAPIDColumn
		if likedObjectAPID == nil || *likedObjectAPID == "" {
			// BUG(port): a Like without "object", which a client can post to the outbox,
			// gives a 500.
			return fmt.Errorf("Should never happen: the outbox Like %s to undo has no object", apObjectID)
		}
		likedObject, err := GetInboxObjectByAPID(ctx, dbSession, *likedObjectAPID)
		if err != nil {
			return fmt.Errorf("look up the liked object %s: %w", *likedObjectAPID, err)
		}
		if likedObject == nil {
			// BUG(port): a second undo of a Like gives a 500 after prune deleted the
			// liked object.
			return fmt.Errorf("Cannot find liked object %s", *likedObjectAPID)
		}
		likedObject.LikedViaOutboxObjectAPID = nil
		if err := dbSession.Update(ctx, likedObject, "liked_via_outbox_object_ap_id"); err != nil {
			return fmt.Errorf("mark %s as not liked: %w", *likedObjectAPID, err)
		}

		// Send the Undo to the liked object's actor
		inboxURL, err := likedObject.ActorRelation.InboxURL()
		if err != nil {
			return fmt.Errorf("read the inbox of the actor of %s: %w", *likedObjectAPID, err)
		}
		if _, err := NewOutgoingActivity(ctx, dbSession, inboxURL, NewOutgoingActivityOptions{
			OutboxObjectID: &outboxObject.ID,
		}); err != nil {
			return fmt.Errorf("queue the Undo of the Like for %s: %w", inboxURL, err)
		}
	case "Announce":
		announcedObjectAPID := outboxObjectToUndo.ActivityObjectAPIDColumn
		if announcedObjectAPID == nil || *announcedObjectAPID == "" {
			// BUG(port): an Announce without "object", which a client can post to the
			// outbox, gives a 500.
			return fmt.Errorf("Should never happen: the outbox Announce %s to undo has no object", apObjectID)
		}
		announcedObject, err := GetInboxObjectByAPID(ctx, dbSession, *announcedObjectAPID)
		if err != nil {
			return fmt.Errorf("look up the announced object %s: %w", *announcedObjectAPID, err)
		}
		if announcedObject == nil {
			// BUG(port): a second undo of an Announce gives a 500 after prune deleted the
			// announced object.
			return fmt.Errorf("Cannot find announced object %s", *announcedObjectAPID)
		}
		announcedObject.AnnouncedViaOutboxObjectAPID = nil
		if err := dbSession.Update(ctx, announcedObject, "announced_via_outbox_object_ap_id"); err != nil {
			return fmt.Errorf("mark %s as not announced: %w", *announcedObjectAPID, err)
		}

		// Send the Undo to the original recipients
		recipients, err := computeRecipients(ctx, dbSession, outboxObjectToUndo.APObject())
		if err != nil {
			return fmt.Errorf("compute the recipients of the Undo of %s: %w", apObjectID, err)
		}
		for _, rcp := range slices.Sorted(maps.Keys(recipients)) {
			if _, err := NewOutgoingActivity(ctx, dbSession, rcp, NewOutgoingActivityOptions{
				OutboxObjectID: &outboxObject.ID,
			}); err != nil {
				return fmt.Errorf("queue the Undo of the Announce for %s: %w", rcp, err)
			}
		}
	case "Block":
		blockedActorID := outboxObjectToUndo.ActivityObjectAPIDColumn
		if blockedActorID == nil || *blockedActorID == "" {
			// BUG(port): a Block without "object", which a client can post to the outbox,
			// gives a 500.
			return fmt.Errorf("Invalid block activity %s", outboxObjectToUndo.APIDColumn)
		}

		// Send the Undo to the blocked actor
		blockedActor, err := FetchActor(ctx, dbSession, *blockedActorID, true)
		if err != nil {
			return fmt.Errorf("fetch the blocked actor %s: %w", *blockedActorID, err)
		}

		blockedActor.IsBlocked = false
		if err := dbSession.Update(ctx, blockedActor, "is_blocked"); err != nil {
			return fmt.Errorf("mark the actor %s as not blocked: %w", *blockedActorID, err)
		}

		inboxURL, err := blockedActor.InboxURL()
		if err != nil {
			return fmt.Errorf("read the inbox of the unblocked actor %s: %w", *blockedActorID, err)
		}
		if _, err := NewOutgoingActivity(ctx, dbSession, inboxURL, NewOutgoingActivityOptions{
			OutboxObjectID: &outboxObject.ID,
		}); err != nil {
			return fmt.Errorf("queue the Undo of the Block for %s: %w", inboxURL, err)
		}

		if IsNotificationEnabled(NotificationTypeUnblock) {
			notificationType := NotificationTypeUnblock
			notif := &Notification{
				NotificationType: &notificationType,
				ActorID:          &blockedActor.ID,
				OutboxObjectID:   &outboxObject.ID,
			}
			if err := dbSession.Insert(ctx, notif); err != nil {
				return fmt.Errorf("insert the Unblock notification of %s: %w", *blockedActorID, err)
			}
		}

	default:
		return fmt.Errorf("Should never happen: cannot undo the %s activity %s",
			outboxObjectToUndo.APTypeColumn, apObjectID)
	}

	// called should commit
	return nil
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

// SendMove tells the followers that the account moved to the actor with the ID target,
// records the new address for the profile, and commits.
//
// It returns an error when the address cannot be written, and the errors of
// SaveOutboxObject, of the recipients and of the database.
func SendMove(ctx context.Context, dbSession *database.Session, target string) error {
	moveID := AllocateOutboxID()
	obj := RawObject{
		"@context": ASCtx,
		"type":     "Move",
		"id":       OutboxObjectID(moveID),
		"actor":    LocalActor.APID(),
		"object":   LocalActor.APID(),
		"target":   target,
	}

	outboxObject, err := SaveOutboxObject(ctx, dbSession, moveID, obj, SaveOutboxObjectOptions{})
	if err != nil {
		return fmt.Errorf("save the Move to %s: %w", target, err)
	}
	if outboxObject.ID == 0 {
		return fmt.Errorf("Should never happen: save the Move to %s: the new outbox object has no ID",
			target)
	}

	recipients, err := getFollowersRecipients(ctx, dbSession, nil)
	if err != nil {
		return fmt.Errorf("compute the recipients of the Move to %s: %w", target, err)
	}
	for _, rcp := range slices.Sorted(maps.Keys(recipients)) {
		if _, err := NewOutgoingActivity(ctx, dbSession, rcp, NewOutgoingActivityOptions{
			OutboxObjectID: &outboxObject.ID,
		}); err != nil {
			return fmt.Errorf("queue the Move for %s: %w", rcp, err)
		}
	}

	// Store the moved to in order to update the profile
	if err := config.SetMovedTo(target); err != nil {
		return fmt.Errorf("store the new address %s: %w", target, err)
	}

	if err := dbSession.Commit(ctx); err != nil {
		return fmt.Errorf("commit the move to %s: %w", target, err)
	}
	return nil
}

// SendSelfDestruct queues a Delete of the local actor for all the known actors, and
// commits.
//
// It returns the errors of SaveOutboxObject, of the recipients and of the database.
func SendSelfDestruct(ctx context.Context, dbSession *database.Session) error {
	deleteID := AllocateOutboxID()
	deleteActivity := RawObject{
		"@context": ASExtendedCtx,
		"id":       OutboxObjectID(deleteID),
		"type":     "Delete",
		"actor":    config.ID,
		"object":   config.ID,
		"to":       []any{ASPublic},
	}
	outboxObject, err := SaveOutboxObject(
		ctx, dbSession, deleteID, deleteActivity, SaveOutboxObjectOptions{})
	if err != nil {
		return fmt.Errorf("save the Delete of the local actor: %w", err)
	}
	if outboxObject.ID == 0 {
		return errors.New(
			"Should never happen: save the Delete of the local actor: the new outbox object has no ID")
	}

	recipients, err := ComputeAllKnownRecipients(ctx, dbSession)
	if err != nil {
		return fmt.Errorf("compute the recipients of the Delete of the local actor: %w", err)
	}
	for _, rcp := range slices.Sorted(maps.Keys(recipients)) {
		if _, err := NewOutgoingActivity(ctx, dbSession, rcp, NewOutgoingActivityOptions{
			OutboxObjectID: &outboxObject.ID,
		}); err != nil {
			return fmt.Errorf("queue the Delete of the local actor for %s: %w", rcp, err)
		}
	}

	if err := dbSession.Commit(ctx); err != nil {
		return fmt.Errorf("commit the Delete of the local actor: %w", err)
	}
	return nil
}

// UploadWithName is an upload that a new object attaches. It is one tuple of the uploads
// argument of send_create in the original.
type UploadWithName struct {
	// Upload is the saved file. It must not be nil.
	Upload *Upload
	// Filename is the file name in the URL of the attachment.
	Filename string
	// Alt is the alternative text of the attachment, or nil.
	Alt *string
}

// SendCreateOptions gives the optional arguments of SendCreate.
type SendCreateOptions struct {
	// ContentWarning is the "summary" of the object, or nil. nil federates as null, and
	// "" as "".
	ContentWarning *string
	// IsSensitive is the "sensitive" of the object.
	IsSensitive bool
	// PollType is the key of the answers of a Question, "oneOf" or "anyOf", or nil.
	PollType *string
	// PollAnswers are the names of the answers of a Question. nil and empty are the same.
	PollAnswers []string
	// PollDuration is how long a Question takes votes, from the time of the post. Zero
	// means none, and then SendCreate returns an error for a Question.
	PollDuration time.Duration
	// Name is the title of an Article, or nil.
	Name *string
}

// SendCreate publishes a new object, queues it and its Webmentions for delivery, commits,
// updates the reply count of the replied object, and commits again. It returns the public
// ID of the object and its row.
//
// apType is the ActivityPub type, for example "Note", "Article" or "Question". source is
// the Markdown text of the user. uploads are the attachments, in order. inReplyTo is the
// ID of the object that it replies to, or nil; "" goes into the object as "" but counts
// as no reply. visibility sets the recipients. opts gives the other properties.
//
// It returns an error when visibility is not a known value, when inReplyTo names an
// unknown object, when a Question has fewer than 2 answers, no poll type or no duration,
// when an Article has no name, when the text or the recipients cannot be processed, and
// the errors of the database. A failure to find the conversation of the replied object is
// only logged, unless ctx is done.
func SendCreate(
	ctx context.Context, dbSession *database.Session, apType string, source string,
	uploads []UploadWithName, inReplyTo *string, visibility VisibilityEnum,
	opts SendCreateOptions,
) (string, *OutboxObject, error) {
	noteID := AllocateOutboxID()
	published := datetime.Now().Truncate(time.Second).Format("2006-01-02T15:04:05Z")
	// The second random UUID of the original has the form of an outbox ID.
	apContext := config.ID + "/contexts/" + AllocateOutboxID()
	conversation := apContext
	content, tags, mentionedActors, err := Markdownify(ctx, dbSession, source, true, true)
	if err != nil {
		return "", nil, fmt.Errorf("render the source of the new %s: %w", apType, err)
	}

	var inReplyToObject AnyboxObject
	if inReplyTo != nil && *inReplyTo != "" {
		inReplyToObject, err = GetAnyboxObjectByAPID(ctx, dbSession, *inReplyTo)
		if err != nil {
			return "", nil, fmt.Errorf("look up the object %s to reply to: %w", *inReplyTo, err)
		}
		if inReplyToObject == nil {
			// BUG(port): a reply to an unknown object gives a 500.
			return "", nil, fmt.Errorf("Invalid in reply to in_reply_to='%s': the object to reply to is unknown",
				*inReplyTo)
		}
		repliedContext, err := inReplyToObject.APContext()
		if err != nil {
			return "", nil, fmt.Errorf("read the context of the replied object %s: %w", *inReplyTo, err)
		}
		if repliedContext == nil || *repliedContext == "" {
			slog.WarnContext(ctx, "Replied object "+*inReplyTo+" has no context")
			root, err := FetchConversationRoot(ctx, dbSession, inReplyToObject, false, 0)
			switch {
			case err == nil:
				conversation = root
			case ctx.Err() != nil:
				return "", nil, fmt.Errorf("find the conversation of %s: %w", *inReplyTo, err)
			default:
				slog.ErrorContext(ctx, "Failed to fetch convo root "+*inReplyTo, "error", err)
			}
		} else {
			apContext = *repliedContext
			conversation = *repliedContext
		}
	}

	attachments := []any{}
	for _, upload := range uploads {
		altText := ""
		if upload.Alt != nil {
			altText = *upload.Alt
		}
		attachments = append(attachments, UploadToAttachment(upload.Upload, upload.Filename, altText))
	}

	var to, cc []any
	mentionedActorAPIDs := []any{}
	for _, actor := range mentionedActors {
		mentionedActorAPIDs = append(mentionedActorAPIDs, actor.APID())
	}
	switch visibility {
	case VisibilityPublic:
		to = []any{ASPublic}
		cc = append([]any{config.BaseURL + "/followers"}, mentionedActorAPIDs...)
	case VisibilityUnlisted:
		to = []any{config.BaseURL + "/followers"}
		cc = append([]any{ASPublic}, mentionedActorAPIDs...)
	case VisibilityFollowersOnly:
		to = []any{config.BaseURL + "/followers"}
		cc = mentionedActorAPIDs
	case VisibilityDirect:
		to = mentionedActorAPIDs
		cc = []any{}
	default:
		return "", nil, fmt.Errorf("Unhandled visibility %s", visibility)
	}

	var slug *string
	objectURL := OutboxObjectID(noteID)

	var extraObjAttrs RawObject
	switch apType {
	case "Question":
		if len(opts.PollAnswers) < 2 {
			// BUG(port): a client that posts a Question to the outbox gets a 500,
			// because that route passes no answers.
			return "", nil, errors.New("Question must have at least 2 possible answers")
		}

		if opts.PollType == nil || *opts.PollType == "" {
			return "", nil, errors.New("Mising poll_type")
		}

		if opts.PollDuration == 0 {
			// BUG(port): the admin form with a poll duration of 0 gives a 500.
			return "", nil, errors.New("Missing poll_duration_in_minutes")
		}

		answers := []any{}
		for _, answer := range opts.PollAnswers {
			answers = append(answers, RawObject{
				"type":    "Note",
				"name":    answer,
				"replies": RawObject{"type": "Collection", "totalItems": 0},
			})
		}
		extraObjAttrs = RawObject{
			"votersCount":  0,
			"endTime":      pyISOFormatZ(datetime.Now().Add(opts.PollDuration)),
			*opts.PollType: answers,
		}
	case "Article":
		if opts.Name == nil || *opts.Name == "" {
			// BUG(port): a client that posts an Article to the outbox gets a 500,
			// because that route passes no name.
			return "", nil, errors.New("Article must have a name")
		}

		articleSlug := text.Slugify(*opts.Name)
		slug = &articleSlug
		objectURL = config.BaseURL + "/articles/" + noteID[:7] + "/" + articleSlug
		extraObjAttrs = RawObject{"name": *opts.Name}
	}

	objectTags := []any{}
	for _, tag := range DedupTags(tags) {
		objectTags = append(objectTags, tag)
	}
	// A RawObject holds JSON values, not pointers.
	var summary, replyTo any
	if opts.ContentWarning != nil {
		summary = *opts.ContentWarning
	}
	if inReplyTo != nil {
		replyTo = *inReplyTo
	}
	obj := RawObject{
		"@context":     ASExtendedCtx,
		"type":         apType,
		"id":           OutboxObjectID(noteID),
		"attributedTo": config.ID,
		"content":      content,
		"to":           to,
		"cc":           cc,
		"published":    published,
		"context":      apContext,
		"conversation": apContext,
		"url":          objectURL,
		"tag":          objectTags,
		"summary":      summary,
		"inReplyTo":    replyTo,
		"sensitive":    opts.IsSensitive,
		"attachment":   attachments,
	}
	maps.Copy(obj, extraObjAttrs)
	outboxObject, err := SaveOutboxObject(ctx, dbSession, noteID, obj, SaveOutboxObjectOptions{
		Source:       &source,
		Conversation: &conversation,
		Slug:         slug,
	})
	if err != nil {
		return "", nil, fmt.Errorf("save the new %s: %w", apType, err)
	}
	if outboxObject.ID == 0 {
		return "", nil, fmt.Errorf(
			"Should never happen: save the new %s: the new outbox object has no ID", apType)
	}

	for _, tag := range tags {
		if tag["type"] != "Hashtag" {
			continue
		}
		tagName, ok := tag["name"].(string)
		if !ok {
			return "", nil, fmt.Errorf("read the name of a hashtag: %v is not a string", tag["name"])
		}
		taggedObject := &TaggedOutboxObject{
			// The first character is the ASCII "#".
			Tag:            text.PyLower(tagName[1:]),
			OutboxObjectID: outboxObject.ID,
		}
		if err := dbSession.Insert(ctx, taggedObject); err != nil {
			return "", nil, fmt.Errorf("insert the hashtag %s: %w", tagName, err)
		}
	}

	for _, upload := range uploads {
		outboxObjectAttachment := &OutboxObjectAttachment{
			Filename:       upload.Filename,
			Alt:            upload.Alt,
			OutboxObjectID: outboxObject.ID,
			UploadID:       upload.Upload.ID,
		}
		if err := dbSession.Insert(ctx, outboxObjectAttachment); err != nil {
			return "", nil, fmt.Errorf("insert the attachment %s: %w", upload.Filename, err)
		}
	}

	recipients, err := computeRecipients(ctx, dbSession, obj)
	if err != nil {
		return "", nil, fmt.Errorf("compute the recipients of the new %s: %w", apType, err)
	}
	for _, rcp := range slices.Sorted(maps.Keys(recipients)) {
		if _, err := NewOutgoingActivity(ctx, dbSession, rcp, NewOutgoingActivityOptions{
			OutboxObjectID: &outboxObject.ID,
		}); err != nil {
			return "", nil, fmt.Errorf("queue the new %s for %s: %w", apType, rcp, err)
		}
	}

	// If the note is public, check if we need to send any webmentions
	if visibility == VisibilityPublic {
		externalURLs, err := ExternalURLs(ctx, dbSession, outboxObject)
		if err != nil {
			return "", nil, fmt.Errorf("find the links of the new %s: %w", apType, err)
		}
		possibleTargets := slices.Sorted(maps.Keys(externalURLs))
		slog.InfoContext(ctx, fmt.Sprintf("webmentions possible targert %q", possibleTargets))
		for _, target := range possibleTargets {
			webmentionEndpoint, err := webmention.DiscoverWebmentionEndpoint(ctx, target)
			if err != nil {
				return "", nil, fmt.Errorf("find the Webmention endpoint of a link of the new %s: %w", apType, err)
			}
			slog.InfoContext(ctx, fmt.Sprintf("target=%q webmention_endpoint=%q", target, webmentionEndpoint))
			if webmentionEndpoint == "" {
				continue
			}
			if _, err := NewOutgoingActivity(ctx, dbSession, webmentionEndpoint, NewOutgoingActivityOptions{
				OutboxObjectID:   &outboxObject.ID,
				WebmentionTarget: &target,
			}); err != nil {
				return "", nil, fmt.Errorf("queue the Webmention of %s: %w", target, err)
			}
		}
	}

	if err := dbSession.Commit(ctx); err != nil {
		return "", nil, fmt.Errorf("commit the new %s: %w", apType, err)
	}

	// Refresh the replies counter if needed
	if inReplyToObject != nil {
		repliedAPID, err := inReplyToObject.APID()
		if err != nil {
			return "", nil, fmt.Errorf("read the ID of the replied object: %w", err)
		}
		// BUG(port): for a local object, this count leaves out the Webmention replies,
		// which GetOutboxRepliesCount adds.
		newRepliesCount, err := getRepliesCount(ctx, dbSession, repliedAPID)
		if err != nil {
			return "", nil, fmt.Errorf("count the replies of %s: %w", repliedAPID, err)
		}
		if inReplyToObject.IsFromOutbox() {
			if _, err := dbSession.Exec(ctx,
				"UPDATE outbox SET replies_count = ? WHERE outbox.ap_id = ?", newRepliesCount, repliedAPID,
			); err != nil {
				return "", nil, fmt.Errorf("update the replies count of the local object %s after the new reply: %w",
					repliedAPID, err)
			}
		} else if inReplyToObject.IsFromInbox() {
			if _, err := dbSession.Exec(ctx,
				"UPDATE inbox SET replies_count = ? WHERE inbox.ap_id = ?", newRepliesCount, repliedAPID,
			); err != nil {
				return "", nil, fmt.Errorf("update the replies count of the remote object %s after the new reply: %w",
					repliedAPID, err)
			}
		}
	}

	if err := dbSession.Commit(ctx); err != nil {
		return "", nil, fmt.Errorf("commit the replies count after the new %s: %w", apType, err)
	}

	return noteID, outboxObject, nil
}

// pyISOFormatZ is t.isoformat().replace("+00:00", "Z") for an aware UTC time of Python,
// which has microseconds. It writes no fraction when the microseconds are 0.
func pyISOFormatZ(t time.Time) string {
	t = t.Truncate(time.Microsecond)
	if t.Nanosecond() == 0 {
		return t.Format("2006-01-02T15:04:05Z")
	}
	return t.Format("2006-01-02T15:04:05.000000Z")
}

// SendVote votes on the poll with the ID inReplyTo, with one object for each name in
// names, commits, and returns the public ID of the last vote. It also records names as
// the answers of the local actor. names must not be nil, because it is stored as a JSON
// list.
//
// It returns an error when the inbox does not have the poll, when the poll has no
// context, when names is empty (after the commit), and the errors of the recipients and
// of the database.
func SendVote(
	ctx context.Context, dbSession *database.Session, inReplyTo string, names []string,
) (string, error) {
	slog.InfoContext(ctx, fmt.Sprintf("Send vote %q", names))
	published := datetime.Now().Truncate(time.Second).Format("2006-01-02T15:04:05Z")

	inReplyToObject, err := GetInboxObjectByAPID(ctx, dbSession, inReplyTo)
	if err != nil {
		return "", fmt.Errorf("look up the poll %s: %w", inReplyTo, err)
	}
	if inReplyToObject == nil {
		// BUG(port): a vote for an unknown object gives a 500.
		return "", fmt.Errorf("Invalid in reply to in_reply_to='%s': the poll to vote in is unknown",
			inReplyTo)
	}
	if inReplyToObject.APContextColumn == nil || *inReplyToObject.APContextColumn == "" {
		// BUG(port): a vote on a remote Question without context or conversation gives
		// a 500.
		return "", errors.New("Object has no context")
	}
	apContext := *inReplyToObject.APContextColumn

	// TODO: ensure the name are valid?

	// Save the answers
	inReplyToObject.VotedForAnswers = names
	if err := dbSession.Update(ctx, inReplyToObject, "voted_for_answers"); err != nil {
		return "", fmt.Errorf("save the answers to the poll %s: %w", inReplyTo, err)
	}

	to := []any{inReplyToObject.ActorRelation.APID()}

	var voteID string
	for _, name := range names {
		voteID = AllocateOutboxID()
		note := RawObject{
			"@context":     ASExtendedCtx,
			"type":         "Note",
			"id":           OutboxObjectID(voteID),
			"attributedTo": config.ID,
			"name":         name,
			"to":           to,
			"cc":           []any{},
			"published":    published,
			"context":      apContext,
			"conversation": apContext,
			"url":          OutboxObjectID(voteID),
			"inReplyTo":    inReplyTo,
		}
		outboxObject, err := SaveOutboxObject(
			ctx, dbSession, voteID, note, SaveOutboxObjectOptions{IsTransient: true})
		if err != nil {
			return "", fmt.Errorf("save a vote on %s: %w", inReplyTo, err)
		}
		if outboxObject.ID == 0 {
			return "", fmt.Errorf(
				"Should never happen: save a vote on %s: the new outbox object has no ID", inReplyTo)
		}

		recipients, err := computeRecipients(ctx, dbSession, note)
		if err != nil {
			return "", fmt.Errorf("compute the recipients of a vote on %s: %w", inReplyTo, err)
		}
		for _, rcp := range slices.Sorted(maps.Keys(recipients)) {
			if _, err := NewOutgoingActivity(ctx, dbSession, rcp, NewOutgoingActivityOptions{
				OutboxObjectID: &outboxObject.ID,
			}); err != nil {
				return "", fmt.Errorf("queue a vote for %s: %w", rcp, err)
			}
		}
	}

	if err := dbSession.Commit(ctx); err != nil {
		return "", fmt.Errorf("commit the votes on %s: %w", inReplyTo, err)
	}
	if len(names) == 0 {
		// BUG(port): a vote without answers stores the empty list, and then gives a 500.
		return "", fmt.Errorf("no vote on %s: local variable 'vote_id' referenced before assignment", inReplyTo)
	}
	return voteID, nil
}

// SendUpdate replaces the content of the outbox object with the ID apID by the Markdown
// text source, keeps the old version as a revision, queues an Update and the Webmentions,
// commits, and returns the public ID of the object. Nothing in the original calls it.
//
// It returns an error when the outbox has no such object, when the text or the recipients
// cannot be processed, and the errors of the database.
func SendUpdate(
	ctx context.Context, dbSession *database.Session, apID string, source string,
) (string, error) {
	outboxObject, err := GetOutboxObjectByAPID(ctx, dbSession, apID)
	if err != nil {
		return "", fmt.Errorf("look up the object %s to update: %w", apID, err)
	}
	if outboxObject == nil {
		return "", fmt.Errorf("%s not found", apID)
	}

	oldObject := outboxObject.APObject()
	var oldSource any
	if outboxObject.Source != nil {
		oldSource = *outboxObject.Source
	}
	oldUpdated := oldObject["published"]
	if oldObject.Truthy("updated") {
		oldUpdated = oldObject["updated"]
	}
	// BUG(port): from the second edit on, the new revision is not stored. SQLAlchemy does
	// not see a change of the list that it loaded.
	storeRevisions := len(outboxObject.Revisions) == 0
	revisions := append(outboxObject.Revisions, map[string]any{
		"ap_object": oldObject,
		"source":    oldSource,
		"updated":   oldUpdated,
	})

	updated := datetime.Now().Truncate(time.Second).Format("2006-01-02T15:04:05Z")
	content, tags, _, err := Markdownify(ctx, dbSession, source, true, true)
	if err != nil {
		return "", fmt.Errorf("render the new source of %s: %w", apID, err)
	}

	to, ok := oldObject["to"]
	if !ok {
		return "", fmt.Errorf("update %s: the object has no to", apID)
	}
	cc, ok := oldObject["cc"]
	if !ok {
		return "", fmt.Errorf("update %s: the object has no cc", apID)
	}
	published, ok := oldObject["published"]
	if !ok {
		return "", fmt.Errorf("update %s: the object has no published", apID)
	}
	objectURL, err := outboxObject.URL()
	if err != nil {
		return "", fmt.Errorf("read the URL of %s: %w", apID, err)
	}
	// A RawObject holds JSON values, not pointers.
	var apContext, summary, inReplyTo any
	if outboxObject.APContextColumn != nil {
		apContext = *outboxObject.APContextColumn
	}
	oldSummary, err := outboxObject.Summary()
	if err != nil {
		return "", fmt.Errorf("read the summary of %s: %w", apID, err)
	}
	if oldSummary != nil {
		summary = *oldSummary
	}
	oldInReplyTo, err := outboxObject.InReplyTo()
	if err != nil {
		return "", fmt.Errorf("read the inReplyTo of the updated object %s: %w", apID, err)
	}
	if oldInReplyTo != nil {
		inReplyTo = *oldInReplyTo
	}
	sensitive, err := outboxObject.Sensitive()
	if err != nil {
		return "", fmt.Errorf("read the sensitive flag of %s: %w", apID, err)
	}
	attachment, ok := oldObject["attachment"]
	if !ok {
		return "", fmt.Errorf("update %s: the object has no attachment", apID)
	}
	objectTags := []any{}
	for _, tag := range tags {
		objectTags = append(objectTags, tag)
	}
	note := RawObject{
		"@context":     ASExtendedCtx,
		"type":         outboxObject.APTypeColumn,
		"id":           outboxObject.APIDColumn,
		"attributedTo": config.ID,
		"content":      content,
		"to":           to,
		"cc":           cc,
		"published":    published,
		"context":      apContext,
		"conversation": apContext,
		"url":          objectURL,
		"tag":          objectTags,
		"summary":      summary,
		"inReplyTo":    inReplyTo,
		"sensitive":    sensitive,
		"attachment":   attachment,
		"updated":      updated,
	}

	outboxObject.ObjectData = ObjectData(note)
	outboxObject.Source = &source
	outboxObject.Revisions = revisions
	columns := []string{"ap_object", "source"}
	if storeRevisions {
		columns = append(columns, "revisions")
	}
	if err := dbSession.Update(ctx, outboxObject, columns...); err != nil {
		return "", fmt.Errorf("store the new version of %s: %w", apID, err)
	}

	recipients, err := computeRecipients(ctx, dbSession, note)
	if err != nil {
		return "", fmt.Errorf("compute the recipients of the Update of %s: %w", apID, err)
	}
	for _, rcp := range slices.Sorted(maps.Keys(recipients)) {
		if _, err := NewOutgoingActivity(ctx, dbSession, rcp, NewOutgoingActivityOptions{
			OutboxObjectID: &outboxObject.ID,
		}); err != nil {
			return "", fmt.Errorf("queue the Update for %s: %w", rcp, err)
		}
	}

	// If the note is public, check if we need to send any webmentions
	if outboxObject.VisibilityColumn == VisibilityPublic {
		externalURLs, err := ExternalURLs(ctx, dbSession, outboxObject)
		if err != nil {
			return "", fmt.Errorf("find the links of the updated object %s: %w", apID, err)
		}
		possibleTargets := slices.Sorted(maps.Keys(externalURLs))
		slog.InfoContext(ctx, fmt.Sprintf("webmentions possible targert %q", possibleTargets))
		for _, target := range possibleTargets {
			webmentionEndpoint, err := webmention.DiscoverWebmentionEndpoint(ctx, target)
			if err != nil {
				return "", fmt.Errorf("find the Webmention endpoint of a link of %s: %w", apID, err)
			}
			slog.InfoContext(ctx, fmt.Sprintf("target=%q webmention_endpoint=%q", target, webmentionEndpoint))
			if webmentionEndpoint == "" {
				continue
			}
			if _, err := NewOutgoingActivity(ctx, dbSession, webmentionEndpoint, NewOutgoingActivityOptions{
				OutboxObjectID:   &outboxObject.ID,
				WebmentionTarget: &target,
			}); err != nil {
				return "", fmt.Errorf("queue the Webmention of the update for %s: %w", target, err)
			}
		}
	}

	if err := dbSession.Commit(ctx); err != nil {
		return "", fmt.Errorf("commit the update of %s: %w", apID, err)
	}
	return outboxObject.PublicID, nil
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
			continue
		}

		// Assume it's a collection of actors
		rawActors, err := ParseCollection(ctx, "", rawObject, 0, 0)
		if err != nil {
			return nil, fmt.Errorf("parse the recipient collection %s: %w", r, err)
		}
		for _, rawActor := range rawActors {
			actorObject, ok := AsObject(rawActor)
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
	// PERF(port): load the inbox object and its actor in the query of the notification, as
	// the joinedload of the original does.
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

	if err := loadInboxObjectRelations(ctx, dbSession, inboxObject); err != nil {
		return nil, fmt.Errorf("load the relations of the inbox object %s: %w", apID, err)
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

	if err := loadInboxObjectRelations(ctx, dbSession, deleteObject); err != nil {
		return nil, fmt.Errorf("load the relations of the Delete of %s: %w", activityObjectAPID, err)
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
	// PERF(port): load the related objects in the query of the outbox object, as the
	// joinedload of the original does.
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
	// PERF(port): load the outbox object in the query of the Webmention, as the joinedload
	// of the original does.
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

// handleDeleteActivity applies the Delete deleteActivity of fromActor to an inbox object
// or to an actor. It ignores a Delete of an unknown object, and a Delete of another
// actor's object. It does not commit.
//
// relatesToInboxObject is the inbox object that the Delete names, or nil.
// forwardedByActor is the actor that forwarded the Delete, or nil. It returns the errors
// of the fetch of the actor, except ObjectNotFoundError, and those of the database.
func handleDeleteActivity(
	ctx context.Context, dbSession *database.Session, fromActor *Actor,
	deleteActivity *InboxObject, relatesToInboxObject *InboxObject,
	forwardedByActor *Actor,
) error {
	var apObjectToDelete interface{ IsFromDB() bool }
	if relatesToInboxObject != nil {
		apObjectToDelete = relatesToInboxObject
	} else if id := deleteActivity.ActivityObjectAPIDColumn; id != nil && *id != "" {
		// If it's not a Delete for an inbox object, it may be related to
		// an actor
		actor, err := FetchActor(ctx, dbSession, *id, false)
		var notFound *ObjectNotFoundError
		switch {
		case errors.As(err, &notFound):
		case err != nil:
			return fmt.Errorf("fetch the deleted actor %s: %w", *id, err)
		default:
			apObjectToDelete = actor
		}
	}

	if apObjectToDelete == nil || !apObjectToDelete.IsFromDB() {
		objectID := "None"
		if id := deleteActivity.ActivityObjectAPIDColumn; id != nil {
			objectID = *id
		}
		slog.InfoContext(ctx, "Received Delete for an unknown object "+objectID)
		return nil
	}

	switch objectToDelete := apObjectToDelete.(type) {
	case *InboxObject:
		if fromActor.APID() != objectToDelete.ActorRelation.APID() {
			slog.WarnContext(ctx, fmt.Sprintf(
				"Actor mismatch between the activity and the object: %s/%s",
				fromActor.APID(), objectToDelete.ActorRelation.APID()))
			return nil
		}

		slog.InfoContext(ctx, fmt.Sprintf("Deleting %s/%s",
			objectToDelete.APTypeColumn, objectToDelete.APIDColumn))
		err := RevertSideEffectForDeletedObject(
			ctx, dbSession, deleteActivity, objectToDelete, forwardedByActor)
		if err != nil {
			return fmt.Errorf("revert the deleted object %s: %w", objectToDelete.APIDColumn, err)
		}
		objectToDelete.IsDeleted = true
		if err := dbSession.Update(ctx, objectToDelete, "is_deleted"); err != nil {
			return fmt.Errorf("delete the object %s: %w", objectToDelete.APIDColumn, err)
		}
	case *Actor:
		if fromActor.APID() != objectToDelete.APID() {
			slog.WarnContext(ctx, fmt.Sprintf(
				"Actor mismatch between the activity and the object: %s/%s",
				fromActor.APID(), objectToDelete.APID()))
			return nil
		}

		slog.InfoContext(ctx, "Deleting actor "+objectToDelete.APID())
		follower := &Follower{}
		err := dbSession.QueryRow(ctx, []any{&follower.ID},
			"SELECT follower.id FROM follower WHERE follower.ap_actor_id = ?",
			objectToDelete.APID())
		switch {
		case errors.Is(err, sql.ErrNoRows):
		case err != nil:
			return fmt.Errorf("look up the follower %s: %w", objectToDelete.APID(), err)
		default:
			slog.InfoContext(ctx, "Removing actor from follower")
			_, err := dbSession.Exec(ctx, "DELETE FROM follower WHERE id = ?", follower.ID)
			if err != nil {
				return fmt.Errorf("delete the deleted actor %s from the followers: %w",
					objectToDelete.APID(), err)
			}

			// Also mark Follow activities for this actor as deleted
			rows, err := dbSession.Query(ctx,
				`SELECT outbox.id, outbox.ap_id FROM outbox WHERE outbox.ap_type = ?
					AND outbox.relates_to_actor_id = ? AND outbox.is_deleted IS 0`,
				"Follow", objectToDelete.ID)
			if err != nil {
				return fmt.Errorf("query the Follow activities of %s: %w",
					objectToDelete.APID(), err)
			}
			defer rows.Close()
			followActivities := []*OutboxObject{}
			for rows.Next() {
				followActivity := &OutboxObject{}
				if err := rows.Scan(&followActivity.ID, &followActivity.APIDColumn); err != nil {
					return fmt.Errorf("scan a Follow activity: %w", err)
				}
				followActivities = append(followActivities, followActivity)
			}
			if err := rows.Err(); err != nil {
				return fmt.Errorf("read the Follow activities: %w", err)
			}
			if err := rows.Close(); err != nil {
				return fmt.Errorf("close the query of the Follow activities: %w", err)
			}
			for _, followActivity := range followActivities {
				slog.InfoContext(ctx, fmt.Sprintf("Marking Follow activity %s as deleted",
					followActivity.APIDColumn))
				followActivity.IsDeleted = true
				if err := dbSession.Update(ctx, followActivity, "is_deleted"); err != nil {
					return fmt.Errorf("delete the Follow activity %s: %w",
						followActivity.APIDColumn, err)
				}
			}
		}

		following := &Following{}
		err = dbSession.QueryRow(ctx, []any{&following.ID},
			"SELECT following.id FROM following WHERE following.ap_actor_id = ?",
			objectToDelete.APID())
		switch {
		case errors.Is(err, sql.ErrNoRows):
		case err != nil:
			return fmt.Errorf("look up the followed actor %s: %w", objectToDelete.APID(), err)
		default:
			slog.InfoContext(ctx, "Removing actor from following")
			_, err := dbSession.Exec(ctx, "DELETE FROM following WHERE id = ?", following.ID)
			if err != nil {
				return fmt.Errorf("delete the followed actor %s: %w", objectToDelete.APID(), err)
			}
		}

		// Mark the actor as deleted
		objectToDelete.IsDeleted = true
		if err := dbSession.Update(ctx, objectToDelete, "is_deleted"); err != nil {
			return fmt.Errorf("delete the actor %s: %w", objectToDelete.APID(), err)
		}

		inboxObjects, err := scanInboxObjects(dbSession.Query(ctx,
			selectInboxObject+"WHERE inbox.actor_id = ? AND inbox.is_deleted IS 0",
			objectToDelete.ID))
		if err != nil {
			return fmt.Errorf("query the objects of %s: %w", objectToDelete.APID(), err)
		}
		slog.InfoContext(ctx, fmt.Sprintf("Deleting %d objects", len(inboxObjects)))
		for _, inboxObject := range inboxObjects {
			err := RevertSideEffectForDeletedObject(
				ctx, dbSession, deleteActivity, inboxObject, nil)
			if err != nil {
				return fmt.Errorf("revert the object %s of a deleted actor: %w",
					inboxObject.APIDColumn, err)
			}
			inboxObject.IsDeleted = true
			if err := dbSession.Update(ctx, inboxObject, "is_deleted"); err != nil {
				return fmt.Errorf("delete the object %s of a deleted actor: %w",
					inboxObject.APIDColumn, err)
			}
		}
	default:
		return fmt.Errorf("Should never happen: delete an object of the type %T", objectToDelete)
	}

	return nil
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

// RevertSideEffectForDeletedObject undoes what the inbox object deletedAPObject did,
// before the caller marks it as deleted: it removes its notifications, updates the counts
// of the object that it replies to, likes or shares, and marks the outbox activities about
// it as deleted. It does not commit, and does not mark deletedAPObject.
//
// deleteActivity is the Delete that removes the object, or nil. When the object is a reply
// to a local object, and deleteActivity names it and has an LD signature, it forwards
// deleteActivity to the followers, except the actor of the Delete and forwardedByActor,
// which can be nil. It returns an error when a follower has no usable inbox, when the
// object is not usable, and the errors of the database. It is
// _revert_side_effect_for_deleted_object of the original.
func RevertSideEffectForDeletedObject(
	ctx context.Context, dbSession *database.Session, deleteActivity *InboxObject,
	deletedAPObject *InboxObject, forwardedByActor *Actor,
) error {
	isDeleteNeedsToBeForwarded := false
	apID := deletedAPObject.APIDColumn

	// Delete related notifications
	notifDeletionResult, err := dbSession.Exec(ctx,
		"DELETE FROM notifications WHERE notifications.inbox_object_id = ?",
		deletedAPObject.ID)
	if err != nil {
		return fmt.Errorf("delete the notifications of %s: %w", apID, err)
	}
	deletedCount, err := notifDeletionResult.RowsAffected()
	if err != nil {
		return fmt.Errorf("count the deleted notifications of %s: %w", apID, err)
	}
	slog.InfoContext(ctx, fmt.Sprintf("Deleted %d notifications", deletedCount))

	// Decrement/refresh the replies counter if needed
	if deletedAPObject.APObject().Truthy("inReplyTo") {
		inReplyTo, err := deletedAPObject.InReplyTo()
		if err != nil {
			return fmt.Errorf("read the replied object of %s: %w", apID, err)
		}
		repliedObject, err := GetAnyboxObjectByAPID(ctx, dbSession, *inReplyTo)
		if err != nil {
			return fmt.Errorf("get the replied object of %s: %w", apID, err)
		}
		switch replied := repliedObject.(type) {
		case *OutboxObject:
			// It's a local reply that was likely forwarded, the Delete
			// also needs to be forwarded
			isDeleteNeedsToBeForwarded = true

			newRepliesCount, err := GetOutboxRepliesCount(ctx, dbSession, replied)
			if err != nil {
				return fmt.Errorf("count the replies of the local object of %s: %w", apID, err)
			}

			_, err = dbSession.Exec(ctx, "UPDATE outbox SET replies_count = ? WHERE id = ?",
				newRepliesCount-1, replied.ID)
			if err != nil {
				return fmt.Errorf("update the replies count of the local object of %s: %w",
					apID, err)
			}
		case *InboxObject:
			newRepliesCount, err := getRepliesCount(ctx, dbSession, replied.APIDColumn)
			if err != nil {
				return fmt.Errorf("count the replies of the remote object of %s: %w", apID, err)
			}

			_, err = dbSession.Exec(ctx, "UPDATE inbox SET replies_count = ? WHERE id = ?",
				newRepliesCount-1, replied.ID)
			if err != nil {
				return fmt.Errorf("update the replies count of the remote object of %s: %w",
					apID, err)
			}
		}
	}

	activityObject := deletedAPObject.ActivityObjectAPIDColumn
	if deletedAPObject.APTypeColumn == "Like" && activityObject != nil && *activityObject != "" {
		relatedObject, err := GetOutboxObjectByAPID(ctx, dbSession, *activityObject)
		if err != nil {
			return fmt.Errorf("get the liked object of %s: %w", apID, err)
		}
		if relatedObject != nil && relatedObject.IsFromOutbox() {
			likesCount, err := GetOutboxLikesCount(ctx, dbSession, relatedObject)
			if err != nil {
				return fmt.Errorf("count the likes for %s: %w", apID, err)
			}
			_, err = dbSession.Exec(ctx, "UPDATE outbox SET likes_count = ? WHERE id = ?",
				likesCount-1, relatedObject.ID)
			if err != nil {
				return fmt.Errorf("update the likes count for %s: %w", apID, err)
			}
		}
	} else if deletedAPObject.APTypeColumn == "Announce" &&
		activityObject != nil && *activityObject != "" {
		relatedObject, err := GetOutboxObjectByAPID(ctx, dbSession, *activityObject)
		if err != nil {
			return fmt.Errorf("get the shared object of %s: %w", apID, err)
		}
		if relatedObject != nil && relatedObject.IsFromOutbox() {
			announcesCount, err := GetOutboxAnnouncesCount(ctx, dbSession, relatedObject)
			if err != nil {
				return fmt.Errorf("count the shares for %s: %w", apID, err)
			}
			_, err = dbSession.Exec(ctx, "UPDATE outbox SET announces_count = ? WHERE id = ?",
				announcesCount-1, relatedObject.ID)
			if err != nil {
				return fmt.Errorf("update the shares count for %s: %w", apID, err)
			}
		}
	}

	// Delete any Like/Announce
	_, err = dbSession.Exec(ctx,
		"UPDATE outbox SET is_deleted = ? WHERE outbox.activity_object_ap_id = ?", true, apID)
	if err != nil {
		return fmt.Errorf("delete the activities about %s: %w", apID, err)
	}

	// If it's a local replies, it was forwarded, so we also need to forward
	// the Delete activity if possible
	if deleteActivity != nil &&
		deleteActivity.ActivityObjectAPIDColumn != nil &&
		*deleteActivity.ActivityObjectAPIDColumn == apID &&
		deleteActivity.HasLDSignature() &&
		isDeleteNeedsToBeForwarded {
		slog.InfoContext(ctx, "Forwarding Delete activity as it's a local reply")

		// Don't forward to the forwarding actor and the original Delete actor
		skipActors := []*Actor{deleteActivity.ActorRelation}
		if forwardedByActor != nil {
			skipActors = append(skipActors, forwardedByActor)
		}
		recipients, err := getFollowersRecipients(ctx, dbSession, skipActors)
		if err != nil {
			return fmt.Errorf("compute the followers to forward the Delete of %s: %w", apID, err)
		}
		for _, rcp := range slices.Sorted(maps.Keys(recipients)) {
			_, err := NewOutgoingActivity(ctx, dbSession, rcp, NewOutgoingActivityOptions{
				InboxObjectID: &deleteActivity.ID,
			})
			if err != nil {
				return fmt.Errorf("forward the Delete of %s to %s: %w", apID, rcp, err)
			}
		}
	}
	return nil
}

// handleFollowFollowActivity handles the Follow followActivity of fromActor. It deletes a
// Follow of another actor than the local one. When followers need an approval, it adds a
// notification, else it accepts the Follow. It does not commit.
//
// It returns the errors of sendAccept and of the database.
func handleFollowFollowActivity(
	ctx context.Context, dbSession *database.Session, fromActor *Actor,
	followActivity *InboxObject,
) error {
	target := followActivity.ActivityObjectAPIDColumn
	if target == nil || *target != LocalActor.APID() {
		targetID := "None"
		if target != nil {
			targetID = *target
		}
		slog.WarnContext(ctx, "Dropping Follow activity for "+targetID)
		_, err := dbSession.Exec(ctx, "DELETE FROM inbox WHERE id = ?", followActivity.ID)
		if err != nil {
			return fmt.Errorf("delete the Follow %s: %w", followActivity.APIDColumn, err)
		}
		return nil
	}

	if config.ManuallyApprovesFollowers {
		notif := &Notification{
			NotificationType: new(NotificationTypePendingIncomingFollower),
			ActorID:          &fromActor.ID,
			InboxObjectID:    &followActivity.ID,
		}
		if err := dbSession.Insert(ctx, notif); err != nil {
			return fmt.Errorf("add the notification of a follow request: %w", err)
		}
		return nil
	}

	if err := sendAccept(ctx, dbSession, fromActor, followActivity); err != nil {
		return fmt.Errorf("accept the Follow %s: %w", followActivity.APIDColumn, err)
	}
	return nil
}

// getIncomingFollowFromNotificationID returns the notification with the ID
// notificationID and its inbox object, which is a Follow.
//
// It returns an error when there is no such notification, when it has no inbox object or
// the object is not a Follow, and the errors of the database.
func getIncomingFollowFromNotificationID(
	ctx context.Context, dbSession *database.Session, notificationID int64,
) (*Notification, *InboxObject, error) {
	notif, err := GetNotificationByID(ctx, dbSession, notificationID)
	if err != nil {
		return nil, nil, fmt.Errorf("get the notification of the follow request: %w", err)
	}
	// BUG(port): accept or reject with an unknown notificationID gives a 500.
	if notif == nil {
		return nil, nil, fmt.Errorf("Notification notification_id=%d not found", notificationID)
	}

	// BUG(port): accept or reject with the ID of a notification that has no inbox object
	// gives a 500.
	if notif.InboxObject == nil {
		return nil, nil, fmt.Errorf("Should never happen: the notification %d has no inbox object",
			notificationID)
	}

	// BUG(port): the message is always "Unexpected ap_type=True", and a notification of
	// another activity than a Follow gives a 500.
	if notif.InboxObject.APTypeColumn != "Follow" {
		return nil, nil, errors.New("Unexpected ap_type=True")
	}

	return notif, notif.InboxObject, nil
}

// SendAccept accepts the follow request of the notification with the ID notificationID,
// marks the notification as accepted, and commits.
//
// It returns the errors of getIncomingFollowFromNotificationID, of sendAccept and of the
// database.
func SendAccept(
	ctx context.Context, dbSession *database.Session, notificationID int64,
) error {
	notif, incomingFollowRequest, err := getIncomingFollowFromNotificationID(
		ctx, dbSession, notificationID)
	if err != nil {
		return fmt.Errorf("get the follow request to accept: %w", err)
	}

	err = sendAccept(ctx, dbSession, incomingFollowRequest.ActorRelation, incomingFollowRequest)
	if err != nil {
		return fmt.Errorf("accept the follow request %d: %w", notificationID, err)
	}
	notif.IsAccepted = new(true)
	if err := dbSession.Update(ctx, notif, "is_accepted"); err != nil {
		return fmt.Errorf("mark the notification %d as accepted: %w", notificationID, err)
	}

	if err := dbSession.Commit(ctx); err != nil {
		return fmt.Errorf("commit the accept of the follow request: %w", err)
	}
	return nil
}

// sendAccept adds fromActor as a follower, queues an Accept of the Follow inboxObject, and
// adds a notification. It does not commit: the caller does.
//
// It returns an error when fromActor has no usable inbox, and the errors of the database.
// When fromActor already is a follower, the session stays in its failed state, and the
// next statement returns an error, as in the original.
func sendAccept(
	ctx context.Context, dbSession *database.Session, fromActor *Actor,
	inboxObject *InboxObject,
) error {
	follower := &Follower{
		ActorID:       fromActor.ID,
		InboxObjectID: inboxObject.ID,
		APActorID:     fromActor.APID(),
	}
	// TODO update the existing followe
	// BUG(port): ignoring the error does not recover. The session stays in its failed
	// state, so a second Follow from a follower fails.
	if err := dbSession.Insert(ctx, follower); err != nil {
		var sqliteErr *sqlite.Error
		if !errors.As(err, &sqliteErr) || sqliteErr.Code()&0xff != sqlite3.SQLITE_CONSTRAINT {
			return fmt.Errorf("add the follower %s: %w", fromActor.APID(), err)
		}
	}

	// Reply with an Accept
	replyID := AllocateOutboxID()
	reply := RawObject{
		"@context": ASCtx,
		"id":       OutboxObjectID(replyID),
		"type":     "Accept",
		"actor":    config.ID,
		"object":   inboxObject.APIDColumn,
	}
	outboxActivity, err := SaveOutboxObject(ctx, dbSession, replyID, reply,
		SaveOutboxObjectOptions{RelatesToInboxObjectID: &inboxObject.ID})
	if err != nil {
		return fmt.Errorf("save the Accept of %s: %w", inboxObject.APIDColumn, err)
	}
	if outboxActivity.ID == 0 {
		return fmt.Errorf("Should never happen: the Accept of %s has no ID", inboxObject.APIDColumn)
	}
	inboxURL, err := fromActor.InboxURL()
	if err != nil {
		return fmt.Errorf("read the inbox to send the Accept to: %w", err)
	}
	_, err = NewOutgoingActivity(ctx, dbSession, inboxURL,
		NewOutgoingActivityOptions{OutboxObjectID: &outboxActivity.ID})
	if err != nil {
		return fmt.Errorf("queue the Accept of %s: %w", inboxObject.APIDColumn, err)
	}

	if IsNotificationEnabled(NotificationTypeNewFollower) {
		notif := &Notification{
			NotificationType: new(NotificationTypeNewFollower),
			ActorID:          &fromActor.ID,
		}
		if err := dbSession.Insert(ctx, notif); err != nil {
			return fmt.Errorf("add the notification of the Accept: %w", err)
		}
	}
	return nil
}

// SendReject rejects the follow request of the notification with the ID notificationID,
// marks the notification as rejected, and commits.
//
// It returns the errors of getIncomingFollowFromNotificationID, of sendReject and of the
// database.
func SendReject(
	ctx context.Context, dbSession *database.Session, notificationID int64,
) error {
	notif, incomingFollowRequest, err := getIncomingFollowFromNotificationID(
		ctx, dbSession, notificationID)
	if err != nil {
		return fmt.Errorf("get the follow request to reject: %w", err)
	}

	err = sendReject(ctx, dbSession, incomingFollowRequest.ActorRelation, incomingFollowRequest)
	if err != nil {
		return fmt.Errorf("reject the follow request %d: %w", notificationID, err)
	}
	notif.IsRejected = new(true)
	if err := dbSession.Update(ctx, notif, "is_rejected"); err != nil {
		return fmt.Errorf("mark the notification %d as rejected: %w", notificationID, err)
	}

	if err := dbSession.Commit(ctx); err != nil {
		return fmt.Errorf("commit the reject of the follow request: %w", err)
	}
	return nil
}

// sendReject queues a Reject of the Follow inboxObject for fromActor, and adds a
// notification. It does not commit: the caller does.
//
// It returns an error when fromActor has no usable inbox, and the errors of the database.
func sendReject(
	ctx context.Context, dbSession *database.Session, fromActor *Actor,
	inboxObject *InboxObject,
) error {
	// Reply with a Reject
	replyID := AllocateOutboxID()
	reply := RawObject{
		"@context": ASCtx,
		"id":       OutboxObjectID(replyID),
		"type":     "Reject",
		"actor":    config.ID,
		"object":   inboxObject.APIDColumn,
	}
	outboxActivity, err := SaveOutboxObject(ctx, dbSession, replyID, reply,
		SaveOutboxObjectOptions{RelatesToInboxObjectID: &inboxObject.ID})
	if err != nil {
		return fmt.Errorf("save the Reject of %s: %w", inboxObject.APIDColumn, err)
	}
	if outboxActivity.ID == 0 {
		return fmt.Errorf("Should never happen: the Reject of %s has no ID", inboxObject.APIDColumn)
	}
	inboxURL, err := fromActor.InboxURL()
	if err != nil {
		return fmt.Errorf("read the inbox to send the Reject to: %w", err)
	}
	_, err = NewOutgoingActivity(ctx, dbSession, inboxURL,
		NewOutgoingActivityOptions{OutboxObjectID: &outboxActivity.ID})
	if err != nil {
		return fmt.Errorf("queue the Reject of %s: %w", inboxObject.APIDColumn, err)
	}

	if IsNotificationEnabled(NotificationTypeRejectedFollower) {
		notif := &Notification{
			NotificationType: new(NotificationTypeRejectedFollower),
			ActorID:          &fromActor.ID,
		}
		if err := dbSession.Insert(ctx, notif); err != nil {
			return fmt.Errorf("add the notification of the Reject: %w", err)
		}
	}
	return nil
}

// handleUndoActivity applies the Undo undoActivity of fromActor to apActivityToUndo, a
// Follow, Like, Announce or Block of the inbox. It ignores an Undo of another actor's
// activity, and only logs an activity of another type. It does not commit.
//
// It returns an error when a Like or an Announce has no object, and the errors of the
// database.
func handleUndoActivity(
	ctx context.Context, dbSession *database.Session, fromActor *Actor,
	undoActivity *InboxObject, apActivityToUndo *InboxObject,
) error {
	if fromActor.APID() != apActivityToUndo.ActorRelation.APID() {
		slog.WarnContext(ctx, fmt.Sprintf(
			"Actor mismatch between the activity and the object: %s/%s",
			fromActor.APID(), apActivityToUndo.ActorRelation.APID()))
		return nil
	}

	apActivityToUndo.UndoneByInboxObjectID = &undoActivity.ID
	apActivityToUndo.IsDeleted = true
	// BUG(port): the recounts below already leave out the undone activity, so the count
	// ends one too low: likes_count is -1 after an Undo of the only Like (judge:
	// like__and_undo).
	err := dbSession.Update(ctx, apActivityToUndo, "undone_by_inbox_object_id", "is_deleted")
	if err != nil {
		return fmt.Errorf("mark the inbox activity %s as undone: %w", apActivityToUndo.APIDColumn, err)
	}

	switch apActivityToUndo.APTypeColumn {
	case "Follow":
		slog.InfoContext(ctx, "Undo follow from "+fromActor.APID())
		_, err := dbSession.Exec(ctx,
			"DELETE FROM follower WHERE follower.inbox_object_id = ?", apActivityToUndo.ID)
		if err != nil {
			return fmt.Errorf("remove the follower %s: %w", fromActor.APID(), err)
		}
		if IsNotificationEnabled(NotificationTypeUnfollow) {
			notif := &Notification{
				NotificationType: new(NotificationTypeUnfollow),
				ActorID:          &fromActor.ID,
			}
			if err := dbSession.Insert(ctx, notif); err != nil {
				return fmt.Errorf("add the notification of an unfollow: %w", err)
			}
		}

	case "Like":
		likedID := apActivityToUndo.ActivityObjectAPIDColumn
		if likedID == nil || *likedID == "" {
			return errors.New("Like without object")
		}
		likedObj, err := GetOutboxObjectByAPID(ctx, dbSession, *likedID)
		if err != nil {
			return fmt.Errorf("get the unliked object: %w", err)
		}
		if likedObj == nil {
			slog.WarnContext(ctx, "Cannot find liked object: "+*likedID)
			return nil
		}

		likesCount, err := GetOutboxLikesCount(ctx, dbSession, likedObj)
		if err != nil {
			return fmt.Errorf("count the likes after an Undo: %w", err)
		}
		likedObj.LikesCount = likesCount - 1
		if err := dbSession.Update(ctx, likedObj, "likes_count"); err != nil {
			return fmt.Errorf("update the likes count of %s after the Undo of a Like: %w", *likedID, err)
		}
		if IsNotificationEnabled(NotificationTypeUndoLike) {
			notif := &Notification{
				NotificationType: new(NotificationTypeUndoLike),
				ActorID:          &fromActor.ID,
				OutboxObjectID:   &likedObj.ID,
				InboxObjectID:    &apActivityToUndo.ID,
			}
			if err := dbSession.Insert(ctx, notif); err != nil {
				return fmt.Errorf("add the notification of an undone like: %w", err)
			}
		}

	case "Announce":
		announcedID := apActivityToUndo.ActivityObjectAPIDColumn
		if announcedID == nil || *announcedID == "" {
			return errors.New("Announce witout object")
		}
		announcedObjAPID := *announcedID
		slog.InfoContext(ctx, fmt.Sprintf("Undo for announce %s/%s",
			apActivityToUndo.APIDColumn, announcedObjAPID))
		if strings.HasPrefix(announcedObjAPID, config.BaseURL) {
			announcedObjFromOutbox, err := GetOutboxObjectByAPID(ctx, dbSession, announcedObjAPID)
			if err != nil {
				return fmt.Errorf("get the unshared object: %w", err)
			}
			if announcedObjFromOutbox != nil {
				slog.InfoContext(ctx, "Found in the oubox")
				_, err := dbSession.Exec(ctx,
					"UPDATE outbox SET announces_count = announces_count - 1 WHERE id = ?",
					announcedObjFromOutbox.ID)
				if err != nil {
					return fmt.Errorf("update the shares count of %s: %w", announcedObjAPID, err)
				}
				if IsNotificationEnabled(NotificationTypeUndoAnnounce) {
					notif := &Notification{
						NotificationType: new(NotificationTypeUndoAnnounce),
						ActorID:          &fromActor.ID,
						OutboxObjectID:   &announcedObjFromOutbox.ID,
						InboxObjectID:    &apActivityToUndo.ID,
					}
					if err := dbSession.Insert(ctx, notif); err != nil {
						return fmt.Errorf("add the notification of an undone share: %w", err)
					}
				}
			}
		}
	case "Block":
		if IsNotificationEnabled(NotificationTypeUnblocked) {
			notif := &Notification{
				NotificationType: new(NotificationTypeUnblocked),
				ActorID:          &fromActor.ID,
				InboxObjectID:    &apActivityToUndo.ID,
			}
			if err := dbSession.Insert(ctx, notif); err != nil {
				return fmt.Errorf("add the notification of an unblock: %w", err)
			}
		}
	default:
		slog.WarnContext(ctx, fmt.Sprintf("Don't know how to undo %s activity",
			apActivityToUndo.APTypeColumn))
	}

	// commit will be perfomed in save_to_inbox
	return nil
}

// handleMoveActivity handles the Move moveActivity of fromActor. When the local actor
// follows fromActor, and the new account names the old one, it undoes the Follow, follows
// the new account and adds a notification. It does not commit.
//
// It returns an error when the activity or the new actor is not usable or cannot be
// fetched, and the errors of the database.
func handleMoveActivity(
	ctx context.Context, dbSession *database.Session, fromActor *Actor,
	moveActivity *InboxObject,
) error {
	slog.InfoContext(ctx, "Processing Move activity")

	// Ensure the object matches the actor
	oldActorID, err := GetObjectID(moveActivity.APObject())
	if err != nil {
		return fmt.Errorf("get the old actor of the Move: %w", err)
	}
	if oldActorID != fromActor.APID() {
		slog.WarnContext(ctx, fmt.Sprintf("Object does not match the actor: %s/%s",
			oldActorID, fromActor.APID()))
		return nil
	}

	// Fetch the target account
	if !moveActivity.APObject().Truthy("target") {
		slog.WarnContext(ctx, "Missing target")
		return nil
	}

	newActorID, err := GetID(moveActivity.APObject()["target"])
	if err != nil {
		return fmt.Errorf("get the new actor of the Move: %w", err)
	}
	newActor, err := FetchActor(ctx, dbSession, newActorID, true)
	if err != nil {
		return fmt.Errorf("fetch the new actor %s: %w", newActorID, err)
	}

	slog.InfoContext(ctx, fmt.Sprintf("Moving %s to %s", oldActorID, newActorID))

	// Ensure the target account references the old account
	aks, ok := newActor.APActor()["alsoKnownAs"]
	if !ok {
		aks = []any{}
	}
	var referencesOld bool
	switch aliases := aks.(type) {
	case []any:
		referencesOld = slices.Contains(aliases, any(oldActorID))
	case string:
		// BUG(port): for a single alias, the original tests for a substring.
		referencesOld = strings.Contains(aliases, oldActorID)
	default:
		object, isObject := AsObject(aks)
		if !isObject {
			return fmt.Errorf("read the alsoKnownAs of %s: %v is not a list", newActorID, aks)
		}
		_, referencesOld = object[oldActorID]
	}
	if !referencesOld {
		slog.WarnContext(ctx, fmt.Sprintf(
			"New account does not have have an alias for the old account: %v", aks))
		return nil
	}

	// Unfollow the old account
	var followAPID string
	err = dbSession.QueryRow(ctx, []any{&followAPID},
		`SELECT outbox.ap_id FROM following
			JOIN outbox ON outbox.id = following.outbox_object_id
			WHERE following.ap_actor_id = ?`, oldActorID)
	if errors.Is(err, sql.ErrNoRows) {
		slog.WarnContext(ctx, "Not following the Move actor")
		return nil
	}
	if err != nil {
		return fmt.Errorf("look up the Follow of %s: %w", oldActorID, err)
	}

	if err := sendUndo(ctx, dbSession, followAPID); err != nil {
		return fmt.Errorf("unfollow the moved actor %s: %w", oldActorID, err)
	}

	// Follow the new one
	var followingID int64
	err = dbSession.QueryRow(ctx, []any{&followingID},
		"SELECT following.id FROM following WHERE following.ap_actor_id = ?", newActorID)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		if err := SendFollowNoCommit(ctx, dbSession, newActorID); err != nil {
			return fmt.Errorf("follow the new account %s of the moved actor: %w", newActorID, err)
		}
	case err != nil:
		return fmt.Errorf("look up whether %s is followed: %w", newActorID, err)
	default:
		slog.InfoContext(ctx, "Already following target "+newActorID)
	}

	if IsNotificationEnabled(NotificationTypeMove) {
		notif := &Notification{
			NotificationType: new(NotificationTypeMove),
			ActorID:          &newActor.ID,
			InboxObjectID:    &moveActivity.ID,
		}
		if err := dbSession.Insert(ctx, notif); err != nil {
			return fmt.Errorf("add the notification of a Move: %w", err)
		}
	}
	return nil
}

// handleUpdateActivity applies the Update updateActivity of fromActor to the actor
// itself, or to a Question, Note, Article, Page or Video of the inbox. It only logs an
// unknown object, an object of another actor or another type. It does not commit.
//
// It returns an error when the object cannot be fetched or is not usable, when an actor
// object does not match fromActor, and the errors of the database.
func handleUpdateActivity(
	ctx context.Context, dbSession *database.Session, fromActor *Actor,
	updateActivity *InboxObject,
) error {
	slog.InfoContext(ctx, "Processing Update activity")
	wrappedObject, err := GetObject(ctx, updateActivity.APObject())
	if err != nil {
		return fmt.Errorf("get the object of the Update: %w", err)
	}
	rawType, ok := wrappedObject["type"]
	if !ok {
		return fmt.Errorf("No type in the object of the Update %v", wrappedObject)
	}
	// A type that is not a string is in neither list of the original.
	apType, _ := rawType.(string)
	switch {
	case slices.Contains(ActorTypes, apType):
		slog.InfoContext(ctx, "Updating actor")

		updatedActor, err := NewRemoteActor(ctx, wrappedObject, nil)
		if err != nil {
			return fmt.Errorf("make the updated actor: %w", err)
		}
		if fromActor.APID() != updatedActor.APID() ||
			!slices.Contains(ActorTypes, fromActor.APType()) ||
			!slices.Contains(ActorTypes, updatedActor.APType()) ||
			fromActor.Handle() != updatedActor.Handle() {
			return fmt.Errorf("Invalid Update activity %v/%v",
				fromActor.APActor(), updatedActor.APActor())
		}

		// Update the actor
		if err := UpdateActorIfNeeded(ctx, dbSession, fromActor, updatedActor); err != nil {
			return fmt.Errorf("update the actor %s from the Update: %w", fromActor.APID(), err)
		}
	case slices.Contains([]string{"Question", "Note", "Article", "Page", "Video"}, apType):
		slog.InfoContext(ctx, "Updating "+apType)
		rawID, ok := wrappedObject["id"]
		if !ok {
			return fmt.Errorf("No id in the object of the Update %v", wrappedObject)
		}
		id, isString := rawID.(string)
		if !isString {
			return fmt.Errorf("the id %v of the object of the Update is not a string", rawID)
		}
		existingObject, err := GetInboxObjectByAPID(ctx, dbSession, id)
		if err != nil {
			return fmt.Errorf("get the object to update %s: %w", id, err)
		}
		switch {
		case existingObject == nil:
			slog.InfoContext(ctx, apType+" not found in the inbox")
		case existingObject.ActorRelation.APID() != fromActor.APID():
			slog.WarnContext(ctx, fmt.Sprintf(
				"Update actor does not match the %s actor %s/%s",
				apType, fromActor.APID(), existingObject.ActorRelation.APID()))
		default:
			// Everything looks correct, update the object in the inbox
			slog.InfoContext(ctx, "Updating "+existingObject.APIDColumn)
			existingObject.ObjectData = ObjectData(wrappedObject)
			existingObject.UpdatedAt = datetime.Now()
			err := dbSession.Update(ctx, existingObject, "ap_object", "updated_at")
			if err != nil {
				return fmt.Errorf("update the object %s: %w", existingObject.APIDColumn, err)
			}
		}
	default:
		// TODO(ts): support updating objects
		slog.InfoContext(ctx, fmt.Sprintf("Cannot update %v", rawType))
	}
	return nil
}

// handleCreateActivity saves the object of the Create createActivity of fromActor. It
// deletes a Create of a CacheFile, and marks a Create as deleted when a Delete of its
// object came first. It does not commit.
//
// forwardedByActor is the actor that forwarded the activity, or nil.
// relatesToInboxObject is the object of the activity when the inbox already has it, or
// nil; then the function does nothing more. It returns an error when the object is not
// usable or has another actor than the activity, and the errors of the fetches and of the
// database.
func handleCreateActivity(
	ctx context.Context, dbSession *database.Session, fromActor *Actor,
	createActivity *InboxObject, forwardedByActor *Actor,
	relatesToInboxObject *InboxObject,
) error {
	slog.InfoContext(ctx, "Processing Create activity")

	// Some PeerTube activities make no sense to process
	activityObject, err := GetObject(ctx, createActivity.APObject())
	if err != nil {
		return fmt.Errorf("get the object of the Create activity: %w", err)
	}
	apObjectType, err := ObjectData(activityObject).APType()
	if err != nil {
		return fmt.Errorf("read the type of the created object: %w", err)
	}
	if apObjectType == "CacheFile" {
		slog.InfoContext(ctx, fmt.Sprintf("Dropping Create activity for %s object", apObjectType))
		if _, err := dbSession.Exec(ctx, "DELETE FROM inbox WHERE id = ?", createActivity.ID); err != nil {
			return fmt.Errorf("delete the Create activity of a CacheFile: %w", err)
		}
		return nil
	}

	if relatesToInboxObject != nil {
		slog.WarnContext(ctx, relatesToInboxObject.APIDColumn+" is already in the inbox")
		return nil
	}

	wrappedObject, err := UnwrapActivity(createActivity.APObject())
	if err != nil {
		return fmt.Errorf("unwrap the Create activity: %w", err)
	}
	wrappedActorID, err := GetActorID(wrappedObject)
	if err != nil {
		return fmt.Errorf("get the actor ID of the wrapped object: %w", err)
	}
	if createActivity.Actor().APID() != wrappedActorID {
		return errors.New("Object actor does not match activity")
	}

	ro, err := NewRemoteObject(wrappedObject, fromActor)
	if err != nil {
		return fmt.Errorf("make the created object: %w", err)
	}

	// Check if we already received a delete for this object (happens often
	// with forwarded replies)
	roAPID, err := ro.APID()
	if err != nil {
		return fmt.Errorf("read the ID of the created object: %w", err)
	}
	deleteObject, err := GetInboxDeleteForActivityObjectAPID(ctx, dbSession, roAPID)
	if err != nil {
		return fmt.Errorf("look for an earlier Delete of the created object %s: %w", roAPID, err)
	}
	if deleteObject != nil {
		if deleteObject.Actor().APID() != fromActor.APID() {
			slog.WarnContext(ctx, fmt.Sprintf("Got a Delete for %s from %s??", roAPID, deleteObject.Actor().APID()))
			return nil
		}
		slog.InfoContext(ctx, "Already received a Delete for this object, deleting activity")
		createActivity.IsDeleted = true
		if err := dbSession.Update(ctx, createActivity, "is_deleted"); err != nil {
			return fmt.Errorf("mark the Create activity of %s as deleted: %w", roAPID, err)
		}
		return nil
	}

	if err := processNoteObject(ctx, dbSession, createActivity, fromActor, ro, forwardedByActor); err != nil {
		return fmt.Errorf("process the created object %s: %w", roAPID, err)
	}
	return nil
}

// handleReadActivity fetches the object of the Read readActivity, which Honk uses to send
// replies, and saves it when the inbox does not have it and its actor is not blocked.
// fromActor is the actor of the activity. It does not commit.
//
// It returns an error when the object or its actor cannot be fetched or used, and the
// errors of the database.
func handleReadActivity(
	ctx context.Context, dbSession *database.Session, fromActor *Actor,
	readActivity *InboxObject,
) error {
	slog.InfoContext(ctx, "Processing Read activity")

	// Honk uses Read activity to propagate replies, fetch the read object
	// from the remote server
	objectID, err := GetObjectID(readActivity.APObject())
	if err != nil {
		return fmt.Errorf("get the ID of the read object: %w", err)
	}
	wrappedObject, err := Fetch(ctx, objectID, nil, false)
	if err != nil {
		return fmt.Errorf("fetch the read object %s: %w", objectID, err)
	}

	wrappedActorID, err := GetActorID(wrappedObject)
	if err != nil {
		return fmt.Errorf("get the actor ID of the read object %s: %w", objectID, err)
	}
	wrappedObjectActor, err := FetchActor(ctx, dbSession, wrappedActorID, true)
	if err != nil {
		return fmt.Errorf("fetch the actor of the read object %s: %w", objectID, err)
	}
	if wrappedObjectActor.IsBlocked {
		return nil
	}
	ro, err := NewRemoteObject(wrappedObject, wrappedObjectActor)
	if err != nil {
		return fmt.Errorf("make the read object %s: %w", objectID, err)
	}

	// Check if we already know about this object
	roAPID, err := ro.APID()
	if err != nil {
		return fmt.Errorf("read the ID of the read object %s: %w", objectID, err)
	}
	knownObject, err := GetInboxObjectByAPID(ctx, dbSession, roAPID)
	if err != nil {
		return fmt.Errorf("look up the read object %s: %w", roAPID, err)
	}
	if knownObject != nil {
		slog.InfoContext(ctx, roAPID+" is already in the inbox, skipping processing")
		return nil
	}

	// Then process it likes it's coming from a forwarded activity
	if err := processNoteObject(ctx, dbSession, readActivity, wrappedObjectActor, ro, nil); err != nil {
		return fmt.Errorf("process the read object %s: %w", roAPID, err)
	}
	return nil
}

// processNoteObject saves the object ro to the inbox, links parentActivity to it, updates
// the reply count of the object that it replies to, counts a poll answer, forwards a reply
// to a local object to the followers, and adds a notification of a mention. It does not
// commit.
//
// parentActivity is the Create or Read activity that brought ro; the function returns an
// error for another type. fromActor is the actor of parentActivity. forwardedByActor is the actor that
// forwarded it, or nil. It returns an error when ro is not usable, and the errors of the
// fetches and of the database.
func processNoteObject(
	ctx context.Context, dbSession *database.Session, parentActivity *InboxObject,
	fromActor *Actor, ro *RemoteObject, forwardedByActor *Actor,
) error {
	if parentActivity.APTypeColumn != "Create" && parentActivity.APTypeColumn != "Read" {
		return fmt.Errorf("Unexpected parent activity %s", parentActivity.APIDColumn)
	}

	apPublishedAt := datetime.Now()
	if value, ok := ro.APObject()["published"]; ok {
		published, ok := value.(string)
		if !ok {
			return fmt.Errorf("read the published time of the note: %v is not a string", value)
		}
		t, err := datetime.ParseIsoformat(published)
		if err != nil {
			return fmt.Errorf("parse the published time of the note: %w", err)
		}
		apPublishedAt = t
	}

	following, err := GetFollowing(ctx, dbSession)
	if err != nil {
		return fmt.Errorf("load the following collection for a note: %w", err)
	}

	isFromFollowing := slices.ContainsFunc(following, func(f *Following) bool {
		return f.APActorID == ro.Actor().APID()
	})
	roInReplyTo, err := ro.InReplyTo()
	if err != nil {
		return fmt.Errorf("read the inReplyTo of the note: %w", err)
	}
	isReply := roInReplyTo != nil && *roInReplyTo != ""
	isLocalReply, err := ro.IsLocalReply()
	if err != nil {
		return fmt.Errorf("test whether the note is a local reply: %w", err)
	}
	isMention := false
	hashtags := []string{}
	for _, tag := range ro.Tags() {
		localActorURL, err := LocalActor.URL()
		if err != nil {
			return fmt.Errorf("read the URL of the local actor to find a mention in the note: %w", err)
		}
		if tag["name"] == LocalActor.Handle() || tag["href"] == localActorURL {
			isMention = true
		}
		if tag["type"] == "Hashtag" && tag.Truthy("name") {
			tagName, ok := tag["name"].(string)
			if !ok {
				return fmt.Errorf("read a hashtag of the note: name %v is not a string", tag["name"])
			}
			hashtags = append(hashtags, tagName)
		}
	}

	objectInfo := ObjectInfo{
		IsReply:         isReply,
		IsLocalReply:    isLocalReply,
		IsMention:       isMention,
		IsFromFollowing: isFromFollowing,
		Hashtags:        hashtags,
		ActorHandle:     ro.Actor().Handle(),
		RemoteObject:    ro,
	}

	roAPID, err := ro.APID()
	if err != nil {
		return fmt.Errorf("read the ID of the note: %w", err)
	}
	roURL, err := url.Parse(roAPID)
	if err != nil {
		return fmt.Errorf("parse the ID %s of the note: %w", roAPID, err)
	}
	server := text.PyLower(roURL.Hostname())
	if server == "" {
		// The column server is NOT NULL, so the insert of the original fails.
		return fmt.Errorf("read the server of the note: the ID %s has no host", roAPID)
	}
	roAPType, err := ro.APType()
	if err != nil {
		return fmt.Errorf("read the type of the note %s: %w", roAPID, err)
	}
	roAPContext, err := ro.APContext()
	if err != nil {
		return fmt.Errorf("read the context of the note %s: %w", roAPID, err)
	}
	conversation, err := FetchConversationRoot(ctx, dbSession, ro, false, 0)
	if err != nil {
		return fmt.Errorf("find the conversation of the note %s: %w", roAPID, err)
	}
	activityObjectAPID, err := ro.ActivityObjectAPID()
	if err != nil {
		return fmt.Errorf("read the object ID of the note %s: %w", roAPID, err)
	}
	ogMeta, err := OGMetaFromNote(ctx, dbSession, ro)
	if err != nil {
		return fmt.Errorf("get the OG meta of the note %s: %w", roAPID, err)
	}
	// Hide replies from the stream
	isHiddenFromStream := !DefaultStreamVisibilityCallback(objectInfo)
	// We may already have some replies in DB
	repliesCount, err := getRepliesCount(ctx, dbSession, roAPID)
	if err != nil {
		return fmt.Errorf("count the replies to the note %s: %w", roAPID, err)
	}

	inboxObject := &InboxObject{
		Server:                   server,
		ActorID:                  fromActor.ID,
		APActorIDColumn:          fromActor.APID(),
		APTypeColumn:             roAPType,
		APIDColumn:               roAPID,
		APContextColumn:          roAPContext,
		Conversation:             &conversation,
		APPublishedAtColumn:      apPublishedAt,
		ObjectData:               ObjectData(ro.APObject()),
		VisibilityColumn:         ro.Visibility(),
		RelatesToInboxObjectID:   &parentActivity.ID,
		RelatesToOutboxObjectID:  nil,
		ActivityObjectAPIDColumn: activityObjectAPID,
		OGMetaColumn:             ogMeta,
		IsHiddenFromStream:       isHiddenFromStream,
		RepliesCount:             repliesCount,
	}

	if err := dbSession.Insert(ctx, inboxObject); err != nil {
		return fmt.Errorf("insert the note %s: %w", roAPID, err)
	}
	inboxObject, err = GetInboxObjectByAPID(ctx, dbSession, roAPID)
	if err != nil {
		return fmt.Errorf("refresh the note %s: %w", roAPID, err)
	}
	if inboxObject == nil {
		return fmt.Errorf("the inserted note %s is missing", roAPID)
	}

	parentActivity.RelatesToInboxObjectID = &inboxObject.ID
	if err := dbSession.Update(ctx, parentActivity, "relates_to_inbox_object_id"); err != nil {
		return fmt.Errorf("link the parent activity to the note %s: %w", roAPID, err)
	}

	inReplyTo, err := inboxObject.InReplyTo()
	if err != nil {
		return fmt.Errorf("read the inReplyTo of the saved note %s: %w", roAPID, err)
	}
	if inReplyTo != nil && *inReplyTo != "" {
		repliedObject, err := GetAnyboxObjectByAPID(ctx, dbSession, *inReplyTo)
		if err != nil {
			return fmt.Errorf("look up the object %s that the note replies to: %w", *inReplyTo, err)
		}
		// repliedAPType stays "" when there is no replied object. The models read the type
		// from a column, so they return no error.
		repliedAPType := ""
		if repliedObject != nil {
			repliedAPType, _ = repliedObject.APType()
			if repliedObject.IsFromOutbox() {
				outboxObject := repliedObject.(*OutboxObject)
				if repliedAPType == "Question" && inboxObject.APObject().Truthy("name") {
					if err := handleVoteAnswer(ctx, dbSession, inboxObject, outboxObject); err != nil {
						return fmt.Errorf("handle the poll answer %s: %w", roAPID, err)
					}
				} else {
					newRepliesCount, err := GetOutboxRepliesCount(ctx, dbSession, outboxObject)
					if err != nil {
						return fmt.Errorf("count the replies to the local object %s: %w", *inReplyTo, err)
					}

					if _, err := dbSession.Exec(ctx,
						"UPDATE outbox SET replies_count = ? WHERE id = ?",
						newRepliesCount, outboxObject.ID,
					); err != nil {
						return fmt.Errorf("update the replies count of the local object %s after the incoming reply: %w",
							*inReplyTo, err)
					}
				}
			} else {
				repliedInboxObject := repliedObject.(*InboxObject)
				newRepliesCount, err := getRepliesCount(ctx, dbSession, repliedInboxObject.APIDColumn)
				if err != nil {
					return fmt.Errorf("count the replies to the remote object %s: %w", *inReplyTo, err)
				}

				if _, err := dbSession.Exec(ctx,
					"UPDATE inbox SET replies_count = ? WHERE id = ?",
					newRepliesCount, repliedInboxObject.ID,
				); err != nil {
					return fmt.Errorf("update the replies count of the remote object %s after the incoming reply: %w",
						*inReplyTo, err)
				}
			}
		}

		// This object is a reply of a local object, we may need to forward it
		// to our followers (we can only forward JSON-LD signed activities)
		if parentActivity.APTypeColumn == "Create" &&
			repliedObject != nil &&
			repliedObject.IsFromOutbox() &&
			repliedAPType != "Question" &&
			parentActivity.HasLDSignature() {
			slog.InfoContext(ctx, "Forwarding Create activity as it's a local reply")
			skipActors := []*Actor{parentActivity.ActorRelation}
			if forwardedByActor != nil {
				skipActors = append(skipActors, forwardedByActor)
			}
			recipients, err := getFollowersRecipients(ctx, dbSession, skipActors)
			if err != nil {
				return fmt.Errorf("find the followers to forward the reply %s to: %w", roAPID, err)
			}
			for _, rcp := range slices.Sorted(maps.Keys(recipients)) {
				if _, err := NewOutgoingActivity(ctx, dbSession, rcp, NewOutgoingActivityOptions{
					InboxObjectID: &parentActivity.ID,
				}); err != nil {
					return fmt.Errorf("queue the forward of the reply %s to %s: %w", roAPID, rcp, err)
				}
			}
		}
	}

	if isMention && IsNotificationEnabled(NotificationTypeMention) {
		notificationType := NotificationTypeMention
		notif := &Notification{
			NotificationType: &notificationType,
			ActorID:          &fromActor.ID,
			InboxObjectID:    &inboxObject.ID,
		}
		if err := dbSession.Insert(ctx, notif); err != nil {
			return fmt.Errorf("insert the mention notification of %s: %w", roAPID, err)
		}
	}
	return nil
}

// handleVoteAnswer counts answer as a vote on the local poll question, updates the
// numbers of the poll, and queues an Update of it. It only logs a vote on an ended poll
// and an unknown answer. It does not commit.
//
// It returns an error when the poll has no items or the answer is not usable, and the
// errors of the recipients and of the database.
func handleVoteAnswer(
	ctx context.Context, dbSession *database.Session, answer *InboxObject,
	question *OutboxObject,
) error {
	slog.InfoContext(ctx, fmt.Sprintf("Processing poll answer for %s: %s", question.APIDColumn, answer.APIDColumn))

	isPollEnded, err := question.IsPollEnded()
	if err != nil {
		return fmt.Errorf("test whether the poll %s ended: %w", question.APIDColumn, err)
	}
	if isPollEnded {
		slog.WarnContext(ctx, "Poll is ended, discarding answer")
		return nil
	}

	pollItems, err := question.PollItems()
	if err != nil {
		return fmt.Errorf("read the items of the poll %s: %w", question.APIDColumn, err)
	}
	if len(pollItems) == 0 {
		return fmt.Errorf("Should never happen: the poll %s has no items", question.APIDColumn)
	}

	answerName, ok := answer.APObject()["name"].(string)
	if !ok {
		return fmt.Errorf("read the name of the poll answer %s: %v is not a string",
			answer.APIDColumn, answer.APObject()["name"])
	}
	itemNames := []string{}
	for _, item := range pollItems {
		name, ok := item["name"].(string)
		if !ok {
			return fmt.Errorf("read an item of the poll %s: name %v is not a string",
				question.APIDColumn, item["name"])
		}
		itemNames = append(itemNames, name)
	}
	if !slices.Contains(itemNames, answerName) {
		slog.WarnContext(ctx, fmt.Sprintf("Invalid answer answer_name=%q", answerName))
		return nil
	}

	answer.IsTransient = true
	if err := dbSession.Update(ctx, answer, "is_transient"); err != nil {
		return fmt.Errorf("mark the poll answer %s as transient: %w", answer.APIDColumn, err)
	}
	pollType := PollTypeAnyOf
	if question.IsOneOfPoll() {
		pollType = PollTypeOneOf
	}
	pollAnswer := &PollAnswer{
		OutboxObjectID: question.ID,
		PollType:       pollType,
		InboxObjectID:  answer.ID,
		ActorID:        answer.ActorID,
		Name:           answerName,
	}
	if err := dbSession.Insert(ctx, pollAnswer); err != nil {
		return fmt.Errorf("insert the poll answer %s: %w", answer.APIDColumn, err)
	}

	var votersCount int64
	if err := dbSession.QueryRow(ctx, []any{&votersCount},
		"SELECT count(DISTINCT actor_id) FROM poll_answer WHERE outbox_object_id = ?",
		question.ID,
	); err != nil {
		return fmt.Errorf("count the voters of the poll %s: %w", question.APIDColumn, err)
	}

	allAnswers, err := dbSession.Query(ctx,
		"SELECT count(name), name FROM poll_answer WHERE outbox_object_id = ? GROUP BY name",
		question.ID)
	if err != nil {
		return fmt.Errorf("query the answers of the poll %s: %w", question.APIDColumn, err)
	}
	defer allAnswers.Close()
	allAnswersCount := map[string]int64{}
	for allAnswers.Next() {
		var answerCount int64
		var name string
		if err := allAnswers.Scan(&answerCount, &name); err != nil {
			return fmt.Errorf("scan an answer count of the poll %s: %w", question.APIDColumn, err)
		}
		allAnswersCount[name] = answerCount
	}
	if err := allAnswers.Err(); err != nil {
		return fmt.Errorf("read the answer counts of the poll %s: %w", question.APIDColumn, err)
	}
	if err := allAnswers.Close(); err != nil {
		return fmt.Errorf("close the query of the answers of the poll %s: %w", question.APIDColumn, err)
	}

	slog.InfoContext(ctx, fmt.Sprintf("voters_count=%d", votersCount))
	slog.InfoContext(ctx, fmt.Sprintf("all_answers_count=%v", allAnswersCount))

	questionAPObject := maps.Clone(question.APObject())
	questionAPObject["votersCount"] = float64(votersCount)
	itemsKey := "anyOf"
	if question.IsOneOfPoll() {
		itemsKey = "oneOf"
	}
	items := []any{}
	for _, name := range itemNames {
		items = append(items, RawObject{
			"type": "Note",
			"name": name,
			"replies": RawObject{
				"type":       "Collection",
				"totalItems": float64(allAnswersCount[name]),
			},
		})
	}
	questionAPObject[itemsKey] = items
	updated := datetime.Now().Truncate(time.Second).Format("2006-01-02T15:04:05Z")
	questionAPObject["updated"] = updated
	question.ObjectData = ObjectData(questionAPObject)

	slog.InfoContext(ctx, fmt.Sprintf("Updated question: %v", question.APObject()))

	if err := dbSession.Update(ctx, question, "ap_object"); err != nil {
		return fmt.Errorf("update the poll %s: %w", question.APIDColumn, err)
	}

	// Finally send an update
	recipients, err := computeRecipients(ctx, dbSession, question.APObject())
	if err != nil {
		return fmt.Errorf("compute the recipients of the poll %s: %w", question.APIDColumn, err)
	}
	for _, rcp := range slices.Sorted(maps.Keys(recipients)) {
		if _, err := NewOutgoingActivity(ctx, dbSession, rcp, NewOutgoingActivityOptions{
			OutboxObjectID: &question.ID,
		}); err != nil {
			return fmt.Errorf("queue the update of the poll %s to %s: %w", question.APIDColumn, rcp, err)
		}
	}
	return nil
}

// handleAnnounceActivity handles the Announce announceActivity of actor.
//
// relatesToOutboxObject is the shared local object, or nil. Then the function counts the
// share and adds a notification. relatesToInboxObject is the shared object when the inbox
// has it, or nil; then the function only decides whether the stream shows the share. When
// both are nil, it fetches and saves the object. It does not commit.
//
// It returns an error when the activity names no object, when the object or its actor
// cannot be fetched or used, and the errors of the database.
func handleAnnounceActivity(
	ctx context.Context, dbSession *database.Session, actor *Actor,
	announceActivity *InboxObject, relatesToOutboxObject *OutboxObject,
	relatesToInboxObject *InboxObject,
) error {
	if relatesToOutboxObject != nil {
		// This is an announce for a local object
		if _, err := dbSession.Exec(ctx,
			"UPDATE outbox SET announces_count = announces_count + 1 WHERE id = ?",
			relatesToOutboxObject.ID,
		); err != nil {
			return fmt.Errorf("count the share of %s: %w", relatesToOutboxObject.APIDColumn, err)
		}

		if IsNotificationEnabled(NotificationTypeAnnounce) {
			notificationType := NotificationTypeAnnounce
			notif := &Notification{
				NotificationType: &notificationType,
				ActorID:          &actor.ID,
				OutboxObjectID:   &relatesToOutboxObject.ID,
				InboxObjectID:    &announceActivity.ID,
			}
			if err := dbSession.Insert(ctx, notif); err != nil {
				return fmt.Errorf("insert the share notification of %s: %w", relatesToOutboxObject.APIDColumn, err)
			}
		}
		return nil
	}

	// Only show the announce in the stream if it comes from an actor
	// in the following collection
	followings, err := GetFollowing(ctx, dbSession)
	if err != nil {
		return fmt.Errorf("load the following collection for a share: %w", err)
	}
	isFromFollowing := slices.ContainsFunc(followings, func(f *Following) bool {
		return f.APActorID == announceActivity.Actor().APID()
	})

	// This is announce for a maybe unknown object
	if relatesToInboxObject != nil {
		// We already know about this object, show the announce in the
		// stream if it's not already there, from an followed actor
		// and if we haven't seen it recently
		skipDelta := time.Hour
		deltaFromOriginal := datetime.Now().Sub(datetime.AsUTC(relatesToInboxObject.APPublishedAtColumn))
		var dupCount int64
		isRecent := !relatesToInboxObject.IsHiddenFromStream && deltaFromOriginal < skipDelta
		if !isRecent {
			if err := dbSession.QueryRow(ctx, []any{&dupCount},
				`SELECT count(id) FROM inbox WHERE ap_type = 'Announce' AND ap_published_at > ?
					AND relates_to_inbox_object_id = ? AND is_hidden_from_stream IS 0`,
				datetime.Now().Add(-skipDelta), relatesToInboxObject.ID,
			); err != nil {
				return fmt.Errorf("count the recent shares of %s: %w", relatesToInboxObject.APIDColumn, err)
			}
		}
		if isRecent || dupCount > 0 {
			slog.InfoContext(ctx, fmt.Sprintf("Deduping Announce delta_from_original=%v/dup_count=%d",
				deltaFromOriginal, dupCount))
			announceActivity.IsHiddenFromStream = true
		} else {
			announceActivity.IsHiddenFromStream = !isFromFollowing
		}
		if err := dbSession.Update(ctx, announceActivity, "is_hidden_from_stream"); err != nil {
			return fmt.Errorf("show or hide the share of %s: %w", relatesToInboxObject.APIDColumn, err)
		}
		return nil
	}

	// Save it as an inbox object
	if announceActivity.ActivityObjectAPIDColumn == nil || *announceActivity.ActivityObjectAPIDColumn == "" {
		return fmt.Errorf("Should never happen: the inbox Announce %s has no object",
			announceActivity.APIDColumn)
	}
	announcedID := *announceActivity.ActivityObjectAPIDColumn
	announcedRawObject, err := Fetch(ctx, announcedID, nil, false)
	if err != nil {
		return fmt.Errorf("fetch the shared object %s: %w", announcedID, err)
	}

	// Some software return objects wrapped in a Create activity (like
	// python-federation)
	announcedType, err := ObjectData(announcedRawObject).APType()
	if err != nil {
		return fmt.Errorf("read the type of the shared object %s: %w", announcedID, err)
	}
	if announcedType == "Create" {
		announcedRawObject, err = GetObject(ctx, announcedRawObject)
		if err != nil {
			return fmt.Errorf("get the object of the shared Create %s: %w", announcedID, err)
		}
	}

	announcedActorID, err := GetActorID(announcedRawObject)
	if err != nil {
		return fmt.Errorf("get the actor ID of the shared object %s: %w", announcedID, err)
	}
	announcedActor, err := FetchActor(ctx, dbSession, announcedActorID, true)
	if err != nil {
		return fmt.Errorf("fetch the actor of the shared object %s: %w", announcedID, err)
	}
	if announcedActor.IsBlocked {
		return nil
	}
	announcedObject, err := NewRemoteObject(announcedRawObject, announcedActor)
	if err != nil {
		return fmt.Errorf("make the shared object %s: %w", announcedID, err)
	}
	apID, err := announcedObject.APID()
	if err != nil {
		return fmt.Errorf("read the ID of the shared object %s: %w", announcedID, err)
	}
	apURL, err := url.Parse(apID)
	if err != nil {
		return fmt.Errorf("parse the ID %s of the shared object: %w", apID, err)
	}
	server := text.PyLower(apURL.Hostname())
	if server == "" {
		// The column server is NOT NULL, so the insert of the original fails.
		return fmt.Errorf("read the server of the shared object: the ID %s has no host", apID)
	}
	apType, err := announcedObject.APType()
	if err != nil {
		return fmt.Errorf("read the type of the object %s to save: %w", apID, err)
	}
	apContext, err := announcedObject.APContext()
	if err != nil {
		return fmt.Errorf("read the context of the shared object %s: %w", apID, err)
	}
	apPublishedAt, ok, err := announcedObject.APPublishedAt()
	if err != nil {
		return fmt.Errorf("read the published time of the shared object %s: %w", apID, err)
	}
	if !ok {
		// BUG(port): the column ap_published_at is NOT NULL, so a share of an object with
		// no "published" and no "created" fails.
		return fmt.Errorf("the shared object %s has no published time", apID)
	}
	ogMeta, err := OGMetaFromNote(ctx, dbSession, announcedObject)
	if err != nil {
		return fmt.Errorf("get the OG meta of the shared object %s: %w", apID, err)
	}
	announcedInboxObject := &InboxObject{
		Server:              server,
		ActorID:             announcedActor.ID,
		APActorIDColumn:     announcedActor.APID(),
		APTypeColumn:        apType,
		APIDColumn:          apID,
		APContextColumn:     apContext,
		APPublishedAtColumn: apPublishedAt,
		ObjectData:          ObjectData(announcedObject.APObject()),
		VisibilityColumn:    announcedObject.Visibility(),
		OGMetaColumn:        ogMeta,
		IsHiddenFromStream:  true,
	}
	if err := dbSession.Insert(ctx, announcedInboxObject); err != nil {
		return fmt.Errorf("insert the shared object %s: %w", apID, err)
	}
	announceActivity.RelatesToInboxObjectID = &announcedInboxObject.ID
	announceActivity.IsHiddenFromStream = !isFromFollowing || actor.AreAnnouncesHiddenFromStream
	if err := dbSession.Update(ctx, announceActivity,
		"relates_to_inbox_object_id", "is_hidden_from_stream",
	); err != nil {
		return fmt.Errorf("link the Announce to the shared object %s: %w", apID, err)
	}
	return nil
}

// handleLikeActivity handles the Like likeActivity of actor. relatesToOutboxObject is the
// liked local object, or nil; then the function deletes the Like. Else it updates the
// likes count and adds a notification. relatesToInboxObject is not used. It does not
// commit. It returns the errors of the database.
func handleLikeActivity(
	ctx context.Context, dbSession *database.Session, actor *Actor,
	likeActivity *InboxObject, relatesToOutboxObject *OutboxObject,
	relatesToInboxObject *InboxObject,
) error {
	if relatesToOutboxObject == nil {
		activityObjectAPID := "None"
		if likeActivity.ActivityObjectAPIDColumn != nil {
			activityObjectAPID = *likeActivity.ActivityObjectAPIDColumn
		}
		slog.InfoContext(ctx, "Received a like for an unknown activity: "+
			activityObjectAPID+", deleting the activity")
		if _, err := dbSession.Exec(ctx, "DELETE FROM inbox WHERE id = ?", likeActivity.ID); err != nil {
			return fmt.Errorf("delete the Like %s: %w", likeActivity.APIDColumn, err)
		}
		return nil
	}

	likesCount, err := GetOutboxLikesCount(ctx, dbSession, relatesToOutboxObject)
	if err != nil {
		return fmt.Errorf("count the likes of %s: %w", relatesToOutboxObject.APIDColumn, err)
	}
	relatesToOutboxObject.LikesCount = likesCount
	if err := dbSession.Update(ctx, relatesToOutboxObject, "likes_count"); err != nil {
		return fmt.Errorf("update the likes count of %s: %w", relatesToOutboxObject.APIDColumn, err)
	}

	if IsNotificationEnabled(NotificationTypeLike) {
		notificationType := NotificationTypeLike
		notif := &Notification{
			NotificationType: &notificationType,
			ActorID:          &actor.ID,
			OutboxObjectID:   &relatesToOutboxObject.ID,
			InboxObjectID:    &likeActivity.ID,
		}
		if err := dbSession.Insert(ctx, notif); err != nil {
			return fmt.Errorf("insert the like notification of %s: %w", relatesToOutboxObject.APIDColumn, err)
		}
	}
	return nil
}

// handleBlockActivity handles the Block blockActivity of actor. It deletes a Block of
// another actor than the local one, else it adds a notification. It does not commit. It
// returns the errors of the database.
func handleBlockActivity(
	ctx context.Context, dbSession *database.Session, actor *Actor,
	blockActivity *InboxObject,
) error {
	activityObjectAPID := blockActivity.ActivityObjectAPIDColumn
	if activityObjectAPID == nil || *activityObjectAPID != LocalActor.APID() {
		loggedID := "None"
		if activityObjectAPID != nil {
			loggedID = fmt.Sprintf("%q", *activityObjectAPID)
		}
		slog.WarnContext(ctx, "Received invalid Block activity block_activity.activity_object_ap_id="+loggedID)
		if _, err := dbSession.Exec(ctx, "DELETE FROM inbox WHERE id = ?", blockActivity.ID); err != nil {
			return fmt.Errorf("delete the invalid Block %s: %w", blockActivity.APIDColumn, err)
		}
		return nil
	}

	// Create a notification
	if IsNotificationEnabled(NotificationTypeBlocked) {
		notificationType := NotificationTypeBlocked
		notif := &Notification{
			NotificationType: &notificationType,
			ActorID:          &actor.ID,
			InboxObjectID:    &blockActivity.ID,
		}
		if err := dbSession.Insert(ctx, notif); err != nil {
			return fmt.Errorf("insert the notification of the Block %s: %w", blockActivity.APIDColumn, err)
		}
	}
	return nil
}

// processTransientObject logs and drops rawObject, an activity of fromActor that has no
// ID. It returns an error when rawObject has no "type".
func processTransientObject(
	ctx context.Context, dbSession *database.Session, rawObject RawObject,
	fromActor *Actor,
) error {
	// TODO: track featured/pinned objects for actors
	apType, ok := rawObject["type"]
	if !ok {
		return fmt.Errorf("no type in the transient object %v", rawObject)
	}
	if apType == "Add" || apType == "Remove" {
		slog.InfoContext(ctx, fmt.Sprintf("Dropping unsupported %v object", apType))
	} else {
		// FIXME(ts): handle transient create
		slog.WarnContext(ctx, fmt.Sprintf("Received unknown %v object", apType))
	}

	return nil
}

// SaveToInbox handles the activity rawObject that the actor with the ID sentByAPActorID
// delivered: it saves it, applies it and commits. rawObject can also be the actor object
// of the sender, which updates the saved actor.
//
// It returns nil without a commit for an activity that it drops: from an actor that cannot
// be fetched, is blocked or is on a blocked server, a transient activity, or a duplicate.
// An activity that another actor forwarded needs a valid LD signature, or the function
// uses the object that it fetches from the ID of the activity.
//
// It returns an error when rawObject is not usable, when that fetch fails, the errors of
// the handlers and of the database, and the error of ctx when ctx is done.
func SaveToInbox(
	ctx context.Context, dbSession *database.Session, rawObject RawObject,
	sentByAPActorID string,
) error {
	// Each early return of a dropped activity gives ctx.Err(), which is nil unless the time
	// limit of the worker expired.

	// Special case for server sending the actor as a payload (like python-federation)
	payloadType, err := ObjectData(rawObject).APType()
	if err != nil {
		return fmt.Errorf("read the type of the incoming payload: %w", err)
	}
	if slices.Contains(ActorTypes, payloadType) {
		payloadID, err := GetID(rawObject)
		if err != nil {
			return fmt.Errorf("get the ID of the actor payload: %w", err)
		}
		if payloadID != sentByAPActorID {
			slog.WarnContext(ctx, fmt.Sprintf("Reveived an actor payload %v from %s", rawObject, sentByAPActorID))
			return ctx.Err()
		}
		updatedActor, err := NewRemoteActor(ctx, rawObject, nil)
		if err != nil {
			return fmt.Errorf("make the actor of the payload %s: %w", payloadID, err)
		}

		actor, err := FetchActor(ctx, dbSession, sentByAPActorID, true)
		var notFound *ObjectNotFoundError
		if errors.As(err, &notFound) {
			slog.WarnContext(ctx, "Actor not found")
			return ctx.Err()
		}
		if err != nil {
			return fmt.Errorf("fetch the actor %s to update: %w", sentByAPActorID, err)
		}

		// Update the actor
		actor.ActorObject = updatedActor.ActorObject
		if err := dbSession.Update(ctx, actor, "ap_actor"); err != nil {
			return fmt.Errorf("update the actor %s that sent the activity: %w", sentByAPActorID, err)
		}
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("stop before the commit of the actor %s: %w", sentByAPActorID, err)
		}
		if err := dbSession.Commit(ctx); err != nil {
			return fmt.Errorf("commit the update of the actor %s: %w", sentByAPActorID, err)
		}
		return nil
	}

	rawActor, ok := rawObject["actor"]
	if !ok {
		return fmt.Errorf("no actor in the activity %v", rawObject)
	}
	actorID, err := GetID(rawActor)
	if err != nil {
		return fmt.Errorf("get the actor ID of the incoming activity: %w", err)
	}
	actor, err := FetchActor(ctx, dbSession, actorID, true)
	var notFound *ObjectNotFoundError
	if errors.As(err, &notFound) {
		slog.WarnContext(ctx, "Actor not found")
		return ctx.Err()
	}
	var fetchError *FetchError
	if errors.As(err, &fetchError) {
		slog.ErrorContext(ctx, "Failed to fetch actor", "error", err)
		return ctx.Err()
	}
	if err != nil {
		return fmt.Errorf("fetch the actor %s of the incoming activity: %w", actorID, err)
	}

	if urlcheck.IsHostnameBlocked(actor.Server()) {
		slog.WarnContext(ctx, fmt.Sprintf("Server %s is blocked", actor.Server()))
		return ctx.Err()
	}

	if !rawObject.Truthy("id") {
		if err := processTransientObject(ctx, dbSession, rawObject, actor); err != nil {
			return fmt.Errorf("process a transient activity of %s: %w", actorID, err)
		}
		return ctx.Err()
	}

	// If we just blocked an actor, we want to process any undo sent as side
	// effects
	if actor.IsBlocked && payloadType != "Undo" {
		slog.WarnContext(ctx, fmt.Sprintf("Actor %s is blocked, ignoring object", actor.APID()))
		return ctx.Err()
	}

	rawObjectID, err := GetID(rawObject)
	if err != nil {
		return fmt.Errorf("get the ID of the incoming activity: %w", err)
	}
	var forwardedByActor *Actor

	// Ensure forwarded activities have a valid LD sig
	if sentByAPActorID != actor.APID() {
		slog.InfoContext(ctx, fmt.Sprintf("Processing a forwarded activity sent_by_ap_actor_id=%q/%s",
			sentByAPActorID, actor.APID()))
		forwardedByActor, err = FetchActor(ctx, dbSession, sentByAPActorID, true)
		if err != nil {
			return fmt.Errorf("fetch the forwarding actor %s: %w", sentByAPActorID, err)
		}

		isSigVerified, err := VerifySignature(ctx, dbSession, rawObject)
		if err != nil {
			if ctx.Err() != nil {
				return fmt.Errorf("verify the LD signature of %s: %w", rawObjectID, err)
			}
			slog.ErrorContext(ctx, "Failed to verify LD sig", "error", err)
			isSigVerified = false
		}

		if !isSigVerified {
			slog.WarnContext(ctx, "Failed to verify LD sig, fetching remote object "+rawObjectID)

			// Try to fetch the remote object since we failed to verify the LD sig
			rawObject, err = Fetch(ctx, rawObjectID, nil, false)
			if err != nil {
				if ctx.Err() != nil {
					return fmt.Errorf("fetch the unverified activity %s: %w", rawObjectID, err)
				}
				return fmt.Errorf("Invalid LD sig: %w", err)
			}

			// Transient activities from Mastodon like Like are not fetchable and
			// will return the actor instead
			fetchedID, ok := rawObject["id"]
			if !ok {
				return fmt.Errorf("no id in the object fetched from %s", rawObjectID)
			}
			if fetchedID != rawObjectID {
				slog.InfoContext(ctx, "Unable to fetch "+rawObjectID)
				return ctx.Err()
			}
		}
	}

	var duplicates int64
	if err := dbSession.QueryRow(ctx, []any{&duplicates},
		"SELECT count(id) FROM inbox WHERE ap_id = ?", rawObjectID,
	); err != nil {
		return fmt.Errorf("look for a duplicate of %s: %w", rawObjectID, err)
	}
	if duplicates > 0 {
		slog.InfoContext(ctx, fmt.Sprintf("Received duplicate %v activity: %s", rawObject["type"], rawObjectID))
		return ctx.Err()
	}

	apPublishedAt := datetime.Now()
	if value, ok := rawObject["published"]; ok {
		published, ok := value.(string)
		if !ok {
			return fmt.Errorf("read the published time of %s: %v is not a string", rawObjectID, value)
		}
		t, err := datetime.ParseIsoformat(published)
		if err != nil {
			return fmt.Errorf("parse the published time of %s: %w", rawObjectID, err)
		}
		apPublishedAt = t
	}

	activityRO, err := NewRemoteObject(rawObject, actor)
	if err != nil {
		return fmt.Errorf("make the incoming activity %s: %w", rawObjectID, err)
	}

	var relatesToInboxObject *InboxObject
	var relatesToOutboxObject *OutboxObject
	activityObjectAPID, err := activityRO.ActivityObjectAPID()
	if err != nil {
		return fmt.Errorf("read the object ID of %s: %w", rawObjectID, err)
	}
	if activityObjectAPID != nil && *activityObjectAPID != "" {
		if strings.HasPrefix(*activityObjectAPID, config.BaseURL) {
			relatesToOutboxObject, err = GetOutboxObjectByAPID(ctx, dbSession, *activityObjectAPID)
			if err != nil {
				return fmt.Errorf("look up the local object %s: %w", *activityObjectAPID, err)
			}
		} else {
			relatesToInboxObject, err = GetInboxObjectByAPID(ctx, dbSession, *activityObjectAPID)
			if err != nil {
				return fmt.Errorf("look up the remote object %s: %w", *activityObjectAPID, err)
			}
		}
	}

	apID, err := activityRO.APID()
	if err != nil {
		return fmt.Errorf("read the ID of the activity %s: %w", rawObjectID, err)
	}
	apURL, err := url.Parse(apID)
	if err != nil {
		return fmt.Errorf("parse the ID %s of the activity: %w", apID, err)
	}
	server := text.PyLower(apURL.Hostname())
	if server == "" {
		// The column server is NOT NULL, so the insert of the original fails.
		return fmt.Errorf("read the server of the activity: the ID %s has no host", apID)
	}
	apType, err := activityRO.APType()
	if err != nil {
		return fmt.Errorf("read the type of the activity %s: %w", apID, err)
	}
	apContext, err := activityRO.APContext()
	if err != nil {
		return fmt.Errorf("read the context of the activity %s: %w", apID, err)
	}
	var relatesToInboxObjectID, relatesToOutboxObjectID *int64
	if relatesToInboxObject != nil {
		relatesToInboxObjectID = &relatesToInboxObject.ID
	}
	if relatesToOutboxObject != nil {
		relatesToOutboxObjectID = &relatesToOutboxObject.ID
	}
	inboxObject := &InboxObject{
		Server:                   server,
		ActorID:                  actor.ID,
		APActorIDColumn:          actor.APID(),
		APTypeColumn:             apType,
		APIDColumn:               apID,
		APContextColumn:          apContext,
		APPublishedAtColumn:      apPublishedAt,
		ObjectData:               ObjectData(activityRO.APObject()),
		VisibilityColumn:         activityRO.Visibility(),
		RelatesToInboxObjectID:   relatesToInboxObjectID,
		RelatesToOutboxObjectID:  relatesToOutboxObjectID,
		ActivityObjectAPIDColumn: activityObjectAPID,
		IsHiddenFromStream:       true,
	}

	if err := dbSession.Insert(ctx, inboxObject); err != nil {
		return fmt.Errorf("insert the activity %s: %w", apID, err)
	}
	inboxObject, err = GetInboxObjectByAPID(ctx, dbSession, apID)
	if err != nil {
		return fmt.Errorf("refresh the activity %s: %w", apID, err)
	}
	if inboxObject == nil {
		return fmt.Errorf("the inserted activity %s is missing", apID)
	}
	// The handlers read the actor of the activity, which is the same object in the original.
	inboxObject.ActorRelation = actor

	switch apType {
	case "Create":
		if err := handleCreateActivity(ctx, dbSession, actor, inboxObject, forwardedByActor, relatesToInboxObject); err != nil {
			return fmt.Errorf("handle the Create %s: %w", apID, err)
		}
	case "Read":
		if err := handleReadActivity(ctx, dbSession, actor, inboxObject); err != nil {
			return fmt.Errorf("handle the Read %s: %w", apID, err)
		}
	case "Update":
		if err := handleUpdateActivity(ctx, dbSession, actor, inboxObject); err != nil {
			return fmt.Errorf("handle the Update %s: %w", apID, err)
		}
	case "Move":
		if err := handleMoveActivity(ctx, dbSession, actor, inboxObject); err != nil {
			return fmt.Errorf("handle the Move %s: %w", apID, err)
		}
	case "Delete":
		if err := handleDeleteActivity(ctx, dbSession, actor, inboxObject, relatesToInboxObject, forwardedByActor); err != nil {
			return fmt.Errorf("handle the Delete %s: %w", apID, err)
		}
	case "Follow":
		if err := handleFollowFollowActivity(ctx, dbSession, actor, inboxObject); err != nil {
			return fmt.Errorf("handle the Follow %s: %w", apID, err)
		}
	case "Undo":
		if relatesToInboxObject != nil {
			if err := handleUndoActivity(ctx, dbSession, actor, inboxObject, relatesToInboxObject); err != nil {
				return fmt.Errorf("handle the Undo %s: %w", apID, err)
			}
		} else {
			slog.InfoContext(ctx, "Received Undo for an unknown activity")
		}
	case "Accept", "Reject":
		switch {
		case relatesToOutboxObject == nil:
			loggedID := "None"
			if activityObjectAPID != nil {
				loggedID = *activityObjectAPID
			}
			slog.InfoContext(ctx, fmt.Sprintf("Received %v for an unknown activity: %s", rawObject["type"], loggedID))
		case relatesToOutboxObject.APTypeColumn == "Follow":
			notifType := NotificationTypeFollowRequestRejected
			if apType == "Accept" {
				notifType = NotificationTypeFollowRequestAccepted
			}
			if IsNotificationEnabled(notifType) {
				notif := &Notification{
					NotificationType: &notifType,
					ActorID:          &actor.ID,
					InboxObjectID:    &inboxObject.ID,
				}
				if err := dbSession.Insert(ctx, notif); err != nil {
					return fmt.Errorf("insert the notification of the answer %s: %w", apID, err)
				}
			}

			switch apType {
			case "Accept":
				following := &Following{
					ActorID:        actor.ID,
					OutboxObjectID: relatesToOutboxObject.ID,
					APActorID:      actor.APID(),
				}
				// A failed insert (the actor is already followed) is not returned here: the
				// session keeps the error, so the prefetch logs it or Commit returns it, as in
				// the original.
				_ = dbSession.Insert(ctx, following)

				// Pre-fetch the latest activities
				if err := prefetchActorOutbox(ctx, dbSession, actor); err != nil {
					if ctx.Err() != nil {
						return fmt.Errorf("prefetch the outbox of %s: %w", actor.APID(), err)
					}
					slog.ErrorContext(ctx, "Failed to prefetch outbox for "+actor.APID(), "error", err)
				}
			case "Reject":
				var followingID int64
				err := dbSession.QueryRow(ctx, []any{&followingID},
					"SELECT id FROM following WHERE ap_actor_id = ?", actor.APID())
				switch {
				case errors.Is(err, sql.ErrNoRows):
				case err != nil:
					return fmt.Errorf("look up the following of %s: %w", actor.APID(), err)
				default:
					slog.InfoContext(ctx, "Removing actor from following")
					if _, err := dbSession.Exec(ctx, "DELETE FROM following WHERE id = ?", followingID); err != nil {
						return fmt.Errorf("delete the following of %s: %w", actor.APID(), err)
					}
				}
			}
		default:
			slog.InfoContext(ctx, "Received an Accept for an unsupported activity: "+
				relatesToOutboxObject.APTypeColumn)
		}
	case "EmojiReact":
		if relatesToOutboxObject == nil {
			loggedID := "None"
			if activityObjectAPID != nil {
				loggedID = *activityObjectAPID
			}
			slog.InfoContext(ctx, "Received a reaction for an unknown activity: "+loggedID)
			if _, err := dbSession.Exec(ctx, "DELETE FROM inbox WHERE id = ?", inboxObject.ID); err != nil {
				return fmt.Errorf("delete the reaction %s: %w", apID, err)
			}
		}
		// TODO(ts): support reactions
	case "Like":
		if err := handleLikeActivity(ctx, dbSession, actor, inboxObject, relatesToOutboxObject, relatesToInboxObject); err != nil {
			return fmt.Errorf("handle the Like %s: %w", apID, err)
		}
	case "Announce":
		if err := handleAnnounceActivity(ctx, dbSession, actor, inboxObject, relatesToOutboxObject, relatesToInboxObject); err != nil {
			return fmt.Errorf("handle the Announce %s: %w", apID, err)
		}
	case "View":
		// View is used by Peertube, there's nothing useful we can do with it
		if _, err := dbSession.Exec(ctx, "DELETE FROM inbox WHERE id = ?", inboxObject.ID); err != nil {
			return fmt.Errorf("delete the View %s: %w", apID, err)
		}
	case "Block":
		if err := handleBlockActivity(ctx, dbSession, actor, inboxObject); err != nil {
			return fmt.Errorf("handle the Block %s: %w", apID, err)
		}
	default:
		slog.WarnContext(ctx, fmt.Sprintf("Received an unknown %s object", inboxObject.APTypeColumn))
	}

	if err := ctx.Err(); err != nil {
		return fmt.Errorf("stop before the commit of the activity %s: %w", apID, err)
	}
	if err := dbSession.Commit(ctx); err != nil {
		return fmt.Errorf("commit the activity %s: %w", apID, err)
	}
	return nil
}

// prefetchActorOutbox saves up to 5 of the latest objects that actor created, to fill the
// stream, and shows those that are not replies. It reads at most 20 activities of the
// outbox of actor. It does not commit: the caller does.
//
// It returns an error when the outbox or an activity cannot be fetched or used, and the
// errors of the database.
func prefetchActorOutbox(
	ctx context.Context, dbSession *database.Session, actor *Actor,
) error {
	outboxURL, err := actor.OutboxURL()
	if err != nil {
		return fmt.Errorf("read the outbox URL of %s: %w", actor.APID(), err)
	}
	outbox, err := ParseCollection(ctx, outboxURL, nil, 0, 20)
	if err != nil {
		return fmt.Errorf("read the outbox %s: %w", outboxURL, err)
	}
	saved := 0
	for _, activity := range outbox[:min(len(outbox), 20)] {
		activityID, err := GetID(activity)
		if err != nil {
			return fmt.Errorf("get the ID of an activity of %s: %w", outboxURL, err)
		}
		rawActivity, err := Fetch(ctx, activityID, nil, false)
		if err != nil {
			return fmt.Errorf("fetch the activity %s: %w", activityID, err)
		}
		activityType, err := ObjectData(rawActivity).APType()
		if err != nil {
			return fmt.Errorf("read the type of the outbox activity %s: %w", activityID, err)
		}
		if activityType == "Create" {
			obj, err := GetObject(ctx, rawActivity)
			if err != nil {
				return fmt.Errorf("get the object of the activity %s: %w", activityID, err)
			}
			objID, err := GetID(obj)
			if err != nil {
				return fmt.Errorf("get the ID of the object of %s: %w", activityID, err)
			}
			savedInboxObject, err := GetInboxObjectByAPID(ctx, dbSession, objID)
			if err != nil {
				return fmt.Errorf("look up the object %s: %w", objID, err)
			}
			if savedInboxObject == nil {
				savedInboxObject, err = SaveObjectToInbox(ctx, dbSession, obj)
				if err != nil {
					return fmt.Errorf("save the object %s: %w", objID, err)
				}
			}

			if !savedInboxObject.APObject().Truthy("inReplyTo") {
				savedInboxObject.IsHiddenFromStream = false
				if err := dbSession.Update(ctx, savedInboxObject, "is_hidden_from_stream"); err != nil {
					return fmt.Errorf("show the object %s in the stream: %w", objID, err)
				}
			}

			saved++
		}

		if saved >= 5 {
			break
		}
	}

	// commit is performed by the called
	return nil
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
		rawActor, ok := AsObject(item)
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

// PORT STATUS: confidence=medium todos=0
