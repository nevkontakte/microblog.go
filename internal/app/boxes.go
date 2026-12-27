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

// PORT STATUS: confidence=medium todos=0
