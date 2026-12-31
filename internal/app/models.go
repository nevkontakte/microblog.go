// Translated from app/models.py.
//
// These Python names have no Go equivalent: `outbox_fts` (inventory rows 543-544: no code
// reads or writes it), and the backref `OutboxObjectAttachment.outbox_object` (no code
// reads it).

package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/nevkontakte/microblog.go/internal/config"
	"github.com/nevkontakte/microblog.go/internal/database"
	"github.com/nevkontakte/microblog.go/internal/text"
	"github.com/nevkontakte/microblog.go/internal/webmention"
)

// ObjectRevision is an earlier version of an object of the outbox.
type ObjectRevision struct {
	// APObject is the ActivityPub object of this version.
	APObject RawObject `json:"ap_object"`
	// Source is the source text of this version.
	Source string `json:"source"`
	// UpdatedAt is the time of the change, in ISO 8601 format.
	UpdatedAt string `json:"updated_at"`
}

// Actor is a saved actor. It is the model Actor of the original.
type Actor struct {
	ID        int64     `db:"id"`
	CreatedAt time.Time `db:"created_at,default=now"`
	UpdatedAt time.Time `db:"updated_at,default=now"`
	// APIDColumn is the ID of the actor. APID returns it.
	APIDColumn  string `db:"ap_id"`
	ActorObject `db:"ap_actor"`
	// APTypeColumn is the type of the actor. APType returns it.
	APTypeColumn string `db:"ap_type"`
	// HandleColumn is the handle of the actor, "@user@host". The server never writes nil.
	// Handle returns it.
	HandleColumn                 *string `db:"handle"`
	IsBlocked                    bool    `db:"is_blocked"`
	IsDeleted                    bool    `db:"is_deleted"`
	AreAnnouncesHiddenFromStream bool    `db:"are_announces_hidden_from_stream"`
}

// TableName implements database.Row.
func (a *Actor) TableName() string {
	return "actor"
}

var _ BaseActor = (*Actor)(nil)

// APActor implements BaseActor.APActor.
func (a *Actor) APActor() RawObject {
	return RawObject(a.ActorObject)
}

// APID implements BaseActor.APID.
func (a *Actor) APID() string {
	return a.APIDColumn
}

// APType implements BaseActor.APType.
func (a *Actor) APType() string {
	return a.APTypeColumn
}

// Handle implements BaseActor.Handle. It panics when the handle column is NULL, which
// the server never writes. The original also fails then.
func (a *Actor) Handle() string {
	return *a.HandleColumn
}

// Server implements BaseActor.Server. It returns "" when the ID has no host or does not
// parse.
func (a *Actor) Server() string {
	u, err := url.Parse(a.APIDColumn)
	if err != nil {
		// The rulebook takes the path of a URL without a host (urlparse(u).hostname).
		return ""
	}
	return text.PyLower(u.Hostname())
}

// IsFromDB implements BaseActor.IsFromDB.
func (a *Actor) IsFromDB() bool {
	return true
}

// SelectActor reads all the columns of an actor, as select(models.Actor) in the original.
// A query adds its WHERE clause, and gives its rows to OneActorOrNil (ADR 0069).
const SelectActor = "SELECT actor.id, actor.created_at, actor.updated_at, actor.ap_id, " +
	"actor.ap_actor, actor.ap_type, actor.handle, actor.is_blocked, actor.is_deleted, " +
	"actor.are_announces_hidden_from_stream FROM actor "

// OneActorOrNil returns the actor in rows, the result of a SelectActor query, or nil when
// rows is empty. It is scalar_one_or_none of the original: it returns an error when rows
// holds more than one actor. It returns err, the error of the query, when it is not nil.
// It closes rows.
func OneActorOrNil(rows *sql.Rows, err error) (*Actor, error) {
	if err != nil {
		return nil, fmt.Errorf("query the actor: %w", err)
	}
	defer rows.Close()
	var actor *Actor
	for rows.Next() {
		if actor != nil {
			return nil, errors.New("more than one actor matches")
		}
		actor = &Actor{}
		err := rows.Scan(
			&actor.ID, database.Time(&actor.CreatedAt), database.Time(&actor.UpdatedAt),
			&actor.APIDColumn, database.JSON(&actor.ActorObject), &actor.APTypeColumn,
			&actor.HandleColumn, &actor.IsBlocked, &actor.IsDeleted,
			&actor.AreAnnouncesHiddenFromStream,
		)
		if err != nil {
			return nil, fmt.Errorf("scan the actor: %w", err)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the actor: %w", err)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("close the query of the actor: %w", err)
	}
	return actor, nil
}

// ActorByID returns the actor whose ID is id, or nil when there is none. It returns the
// errors of the query.
func ActorByID(ctx context.Context, dbSession *database.Session, id int64) (*Actor, error) {
	return OneActorOrNil(dbSession.Query(ctx, SelectActor+"WHERE actor.id = ?", id))
}

// SelectInboxObject reads all the columns of an inbox object. A query adds its WHERE
// clause, and gives its rows to ScanInboxObjects.
const SelectInboxObject = `SELECT inbox.id, inbox.created_at, inbox.updated_at,
	inbox.actor_id, inbox.server, inbox.is_hidden_from_stream, inbox.ap_actor_id,
	inbox.ap_type, inbox.ap_id, inbox.ap_context, inbox.ap_published_at, inbox.ap_object,
	inbox.activity_object_ap_id, inbox.visibility, inbox.conversation,
	inbox.has_local_mention, inbox.relates_to_inbox_object_id,
	inbox.relates_to_outbox_object_id, inbox.undone_by_inbox_object_id,
	inbox.liked_via_outbox_object_ap_id, inbox.announced_via_outbox_object_ap_id,
	inbox.voted_for_answers, inbox.is_bookmarked, inbox.is_deleted, inbox.is_transient,
	inbox.replies_count, inbox.og_meta FROM inbox
`

// ScanInboxObjects returns the inbox objects in rows, the result of a SelectInboxObject
// query, without their relations. It returns err, the error of the query, when it is not
// nil. It closes rows. When rows is empty, it returns an empty slice and no error.
func ScanInboxObjects(rows *sql.Rows, err error) ([]*InboxObject, error) {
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

// SelectOutboxObject reads all the columns of an outbox object. A query adds its WHERE
// clause, and gives its rows to ScanOutboxObjects.
const SelectOutboxObject = `SELECT outbox.id, outbox.created_at, outbox.updated_at,
	outbox.is_hidden_from_homepage, outbox.public_id, outbox.slug, outbox.ap_type,
	outbox.ap_id, outbox.ap_context, outbox.ap_object, outbox.activity_object_ap_id,
	outbox.source, outbox.revisions, outbox.ap_published_at, outbox.visibility,
	outbox.conversation, outbox.likes_count, outbox.announces_count,
	outbox.replies_count, outbox.webmentions_count, outbox.og_meta, outbox.is_pinned,
	outbox.is_transient, outbox.is_deleted, outbox.relates_to_inbox_object_id,
	outbox.relates_to_outbox_object_id, outbox.relates_to_actor_id,
	outbox.undone_by_outbox_object_id FROM outbox
`

// ScanOutboxObjects returns the outbox objects in rows, the result of a
// SelectOutboxObject query, without their relations. It returns err, the error of the
// query, when it is not nil. It closes rows. When rows is empty, it returns an empty
// slice and no error.
func ScanOutboxObjects(rows *sql.Rows, err error) ([]*OutboxObject, error) {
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

// selectOutgoingActivity reads all the columns of a delivery. A query adds its WHERE
// clause, and scans a row into outgoingActivityDest.
const selectOutgoingActivity = `SELECT outgoing_activity.id, outgoing_activity.created_at,
	outgoing_activity.recipient, outgoing_activity.outbox_object_id,
	outgoing_activity.inbox_object_id, outgoing_activity.webmention_target,
	outgoing_activity.tries, outgoing_activity.next_try, outgoing_activity.last_try,
	outgoing_activity.last_status_code, outgoing_activity.last_response,
	outgoing_activity.is_sent, outgoing_activity.is_errored, outgoing_activity.error
	FROM outgoing_activity
`

// outgoingActivityDest gives the scan destinations of a selectOutgoingActivity row, which
// set the fields of a.
func outgoingActivityDest(a *OutgoingActivity) []any {
	return []any{
		&a.ID, database.Time(&a.CreatedAt), &a.Recipient, &a.OutboxObjectID, &a.InboxObjectID,
		&a.WebmentionTarget, &a.Tries, database.NullTime(&a.NextTry),
		database.NullTime(&a.LastTry), &a.LastStatusCode, &a.LastResponse, &a.IsSent,
		&a.IsErrored, &a.Error,
	}
}

// LoadOutboxObjectAttachments sets the attachments of outboxObject, each with its Upload.
// It returns the errors of the database.
//
// PERF(port): load the attachments in the query of the caller, as the joinedload of the
// original does.
func LoadOutboxObjectAttachments(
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

// LoadInboxObjectRelations loads the actor of inboxObject, and the inbox object and the
// outbox object that it relates to. A relation whose row does not exist stays nil.
//
// PERF(port): load the relations in the query of the caller, as the joinedload of the
// original does.
func LoadInboxObjectRelations(
	ctx context.Context, dbSession *database.Session, inboxObject *InboxObject,
) error {
	var err error
	inboxObject.ActorRelation, err = OneActorOrNil(dbSession.Query(ctx,
		SelectActor+"WHERE actor.id = ?", inboxObject.ActorID))
	if err != nil {
		return fmt.Errorf("load the actor: %w", err)
	}
	if inboxObject.RelatesToInboxObjectID != nil {
		related, err := ScanInboxObjects(dbSession.Query(ctx,
			SelectInboxObject+"WHERE inbox.id = ?", inboxObject.RelatesToInboxObjectID))
		if err != nil {
			return fmt.Errorf("load the related inbox object: %w", err)
		}
		if len(related) > 0 {
			inboxObject.RelatesToInboxObject = related[0]
		}
	}
	if inboxObject.RelatesToOutboxObjectID != nil {
		related, err := ScanOutboxObjects(dbSession.Query(ctx,
			SelectOutboxObject+"WHERE outbox.id = ?", inboxObject.RelatesToOutboxObjectID))
		if err != nil {
			return fmt.Errorf("load the related outbox object: %w", err)
		}
		if len(related) > 0 {
			inboxObject.RelatesToOutboxObject = related[0]
		}
	}
	return nil
}

// AnyboxObject is a saved object: an *InboxObject or an *OutboxObject. A nil
// AnyboxObject is the None of the original. It never holds a nil pointer.
type AnyboxObject interface {
	BaseObject
	// RelatesToAnyboxObject returns the saved object that this object is about, or nil.
	RelatesToAnyboxObject() AnyboxObject
}

// InboxObject is a saved object that the server received.
type InboxObject struct {
	ID        int64     `db:"id"`
	CreatedAt time.Time `db:"created_at,default=now"`
	UpdatedAt time.Time `db:"updated_at,default=now"`
	ActorID   int64     `db:"actor_id"`
	// Server is the host name of the server of the actor.
	Server              string    `db:"server"`
	IsHiddenFromStream  bool      `db:"is_hidden_from_stream"`
	APActorIDColumn     string    `db:"ap_actor_id"`
	APTypeColumn        string    `db:"ap_type"`
	APIDColumn          string    `db:"ap_id"`
	APContextColumn     *string   `db:"ap_context"`
	APPublishedAtColumn time.Time `db:"ap_published_at"`
	ObjectData          `db:"ap_object"`
	// Only set for activities.
	ActivityObjectAPIDColumn *string        `db:"activity_object_ap_id"`
	VisibilityColumn         VisibilityEnum `db:"visibility"`
	// Conversation is the ID of the first object of the thread, or nil.
	Conversation    *string `db:"conversation"`
	HasLocalMention bool    `db:"has_local_mention"`
	// Used for Like, Announce and Undo activities.
	RelatesToInboxObjectID  *int64 `db:"relates_to_inbox_object_id"`
	RelatesToOutboxObjectID *int64 `db:"relates_to_outbox_object_id"`
	UndoneByInboxObjectID   *int64 `db:"undone_by_inbox_object_id"`
	// LikedViaOutboxObjectAPID and AnnouncedViaOutboxObjectAPID hold the ID of the
	// activity of the outbox, so that an undo needs no other query.
	LikedViaOutboxObjectAPID     *string `db:"liked_via_outbox_object_ap_id"`
	AnnouncedViaOutboxObjectAPID *string `db:"announced_via_outbox_object_ap_id"`
	// VotedForAnswers holds the names of the poll items. nil is NULL.
	VotedForAnswers []string `db:"voted_for_answers"`
	IsBookmarked    bool     `db:"is_bookmarked"`
	// Used to mark deleted objects, but also activities that were undone.
	IsDeleted    bool  `db:"is_deleted"`
	IsTransient  bool  `db:"is_transient"`
	RepliesCount int64 `db:"replies_count"`
	// OGMetaColumn is the Open Graph data of the links of the object. nil is NULL.
	OGMetaColumn []map[string]any `db:"og_meta"`

	// ActorRelation is the actor of ActorID, or nil when the query does not load it.
	ActorRelation *Actor
	// RelatesToInboxObject is the object of RelatesToInboxObjectID, or nil when the query
	// does not load it.
	RelatesToInboxObject *InboxObject
	// RelatesToOutboxObject is the object of RelatesToOutboxObjectID, or nil when the
	// query does not load it.
	RelatesToOutboxObject *OutboxObject
}

// TableName implements database.Row.
func (o *InboxObject) TableName() string {
	return "inbox"
}

var _ BaseObject = (*InboxObject)(nil)

var _ AnyboxObject = (*InboxObject)(nil)

// RelatesToAnyboxObject implements AnyboxObject.RelatesToAnyboxObject. It returns nil
// also when the query did not load the related object.
func (o *InboxObject) RelatesToAnyboxObject() AnyboxObject {
	switch {
	case o.RelatesToInboxObjectID != nil:
		if o.RelatesToInboxObject == nil {
			return nil
		}
		return o.RelatesToInboxObject
	case o.RelatesToOutboxObjectID != nil:
		if o.RelatesToOutboxObject == nil {
			return nil
		}
		return o.RelatesToOutboxObject
	default:
		return nil
	}
}

// IsFromDB implements BaseObject.IsFromDB.
func (o *InboxObject) IsFromDB() bool {
	return true
}

// IsFromInbox implements BaseObject.IsFromInbox.
func (o *InboxObject) IsFromInbox() bool {
	return true
}

// APObject implements BaseObject.APObject.
func (o *InboxObject) APObject() RawObject {
	return RawObject(o.ObjectData)
}

// APType implements BaseObject.APType. It reads the column, and returns no error.
func (o *InboxObject) APType() (string, error) {
	return o.APTypeColumn, nil
}

// APID implements BaseObject.APID. It reads the column, and returns no error.
func (o *InboxObject) APID() (string, error) {
	return o.APIDColumn, nil
}

// APActorID implements BaseObject.APActorID. It reads the column, and returns no error.
func (o *InboxObject) APActorID() (string, error) {
	return o.APActorIDColumn, nil
}

// APContext implements BaseObject.APContext. It reads the column, and returns no error.
func (o *InboxObject) APContext() (*string, error) {
	return o.APContextColumn, nil
}

// APPublishedAt implements BaseObject.APPublishedAt. It reads the column, so it always
// returns true and no error.
func (o *InboxObject) APPublishedAt() (time.Time, bool, error) {
	return o.APPublishedAtColumn, true, nil
}

// ActivityObjectAPID implements BaseObject.ActivityObjectAPID. It reads the column, and
// returns no error.
func (o *InboxObject) ActivityObjectAPID() (*string, error) {
	return o.ActivityObjectAPIDColumn, nil
}

// Visibility implements BaseObject.Visibility.
func (o *InboxObject) Visibility() VisibilityEnum {
	return o.VisibilityColumn
}

// OGMeta implements BaseObject.OGMeta.
func (o *InboxObject) OGMeta() []map[string]any {
	return o.OGMetaColumn
}

// Actor implements BaseObject.Actor. It returns ActorRelation, or nil when the query
// did not load it.
func (o *InboxObject) Actor() BaseActor {
	if o.ActorRelation == nil {
		return nil
	}
	return o.ActorRelation
}

// OutboxObject is a saved object of the local actor.
type OutboxObject struct {
	ID                   int64     `db:"id"`
	CreatedAt            time.Time `db:"created_at,default=now"`
	UpdatedAt            time.Time `db:"updated_at,default=now"`
	IsHiddenFromHomepage bool      `db:"is_hidden_from_homepage"`
	// PublicID is the ID in the URLs of the object: 32 hexadecimal characters.
	PublicID string `db:"public_id"`
	// Slug is the part of the URL of an Article that comes from its name. It is nil for
	// the other types.
	Slug                     *string `db:"slug"`
	APTypeColumn             string  `db:"ap_type"`
	APIDColumn               string  `db:"ap_id"`
	APContextColumn          *string `db:"ap_context"`
	ObjectData               `db:"ap_object"`
	ActivityObjectAPIDColumn *string `db:"activity_object_ap_id"`
	// Source is the source text of an object, for example of a Note. It is nil for the
	// other activities.
	Source *string `db:"source"`
	// Revisions holds the earlier versions of the object. Each has the keys "ap_object"
	// (the object), "source" (a string or null) and "updated" (the "updated", else the
	// "published" value of that object). This is not the form of ObjectRevision, which
	// the original does not use. SQL NULL and JSON null scan to nil, and [] to an empty
	// slice.
	Revisions           []map[string]any `db:"revisions"`
	APPublishedAtColumn time.Time        `db:"ap_published_at,default=now"`
	VisibilityColumn    VisibilityEnum   `db:"visibility"`
	// Conversation is the ID of the first object of the thread, or nil.
	Conversation     *string `db:"conversation"`
	LikesCount       int64   `db:"likes_count"`
	AnnouncesCount   int64   `db:"announces_count"`
	RepliesCount     int64   `db:"replies_count"`
	WebmentionsCount int64   `db:"webmentions_count"`
	// OGMetaColumn is the Open Graph data of the links of the object. nil is NULL.
	OGMetaColumn []map[string]any `db:"og_meta"`
	// For the featured collection.
	IsPinned    bool `db:"is_pinned"`
	IsTransient bool `db:"is_transient"`
	// Never actually delete from the outbox.
	IsDeleted bool `db:"is_deleted"`
	// Used for Create, Like, Announce and Undo activities.
	RelatesToInboxObjectID  *int64 `db:"relates_to_inbox_object_id"`
	RelatesToOutboxObjectID *int64 `db:"relates_to_outbox_object_id"`
	// For Follow activities.
	RelatesToActorID       *int64 `db:"relates_to_actor_id"`
	UndoneByOutboxObjectID *int64 `db:"undone_by_outbox_object_id"`

	// RelatesToInboxObject is the object of RelatesToInboxObjectID, or nil when the query
	// does not load it.
	RelatesToInboxObject *InboxObject
	// RelatesToOutboxObject is the object of RelatesToOutboxObjectID, or nil when the
	// query does not load it.
	RelatesToOutboxObject *OutboxObject
	// RelatesToActor is the actor of RelatesToActorID, or nil when the query does not load
	// it.
	RelatesToActor *Actor
	// OutboxObjectAttachments holds the attachments of the object, each with its Upload.
	// It is empty when the query does not load them.
	OutboxObjectAttachments []*OutboxObjectAttachment
}

// TableName implements database.Row.
func (o *OutboxObject) TableName() string {
	return "outbox"
}

// Actor implements BaseObject.Actor. It returns LocalActor.
func (o *OutboxObject) Actor() BaseActor {
	return LocalActor
}

// Attachments implements BaseObject.Attachments. It makes the attachments from
// OutboxObjectAttachments, so the query must load them and their uploads. It returns the
// error of ParseAttachment.
func (o *OutboxObject) Attachments() ([]Attachment, error) {
	out := []Attachment{}
	for _, attachment := range o.OutboxObjectAttachments {
		attachmentURL := fmt.Sprintf("%s/attachments/%s/%s",
			config.BaseURL, attachment.Upload.ContentHash, attachment.Filename)
		name := attachment.Filename
		if attachment.Alt != nil && *attachment.Alt != "" {
			name = *attachment.Alt
		}
		// ParseAttachment reads decoded JSON: a number is a float64, and nil is a missing
		// value.
		var width, height, resizedURL any
		if attachment.Upload.Width != nil {
			width = float64(*attachment.Upload.Width)
		}
		if attachment.Upload.Height != nil {
			height = float64(*attachment.Upload.Height)
		}
		if attachment.Upload.HasThumbnail {
			resizedURL = fmt.Sprintf("%s/attachments/thumbnails/%s/%s",
				config.BaseURL, attachment.Upload.ContentHash, attachment.Filename)
		}
		parsed, err := ParseAttachment(RawObject{
			"type":       "Document",
			"mediaType":  attachment.Upload.ContentType,
			"name":       name,
			"url":        attachmentURL,
			"width":      width,
			"height":     height,
			"proxiedUrl": attachmentURL,
			"resizedUrl": resizedURL,
		})
		if err != nil {
			return nil, fmt.Errorf("parse the attachment %s of the outbox object %s: %w",
				attachment.Filename, o.APIDColumn, err)
		}
		out = append(out, *parsed)
	}
	return out, nil
}

var _ BaseObject = (*OutboxObject)(nil)

var _ AnyboxObject = (*OutboxObject)(nil)

// RelatesToAnyboxObject implements AnyboxObject.RelatesToAnyboxObject. It returns nil
// also when the query did not load the related object.
func (o *OutboxObject) RelatesToAnyboxObject() AnyboxObject {
	switch {
	case o.RelatesToInboxObjectID != nil:
		if o.RelatesToInboxObject == nil {
			return nil
		}
		return o.RelatesToInboxObject
	case o.RelatesToOutboxObjectID != nil:
		if o.RelatesToOutboxObject == nil {
			return nil
		}
		return o.RelatesToOutboxObject
	default:
		return nil
	}
}

// IsFromDB implements BaseObject.IsFromDB.
func (o *OutboxObject) IsFromDB() bool {
	return true
}

// IsFromOutbox implements BaseObject.IsFromOutbox.
func (o *OutboxObject) IsFromOutbox() bool {
	return true
}

// APObject implements BaseObject.APObject.
func (o *OutboxObject) APObject() RawObject {
	return RawObject(o.ObjectData)
}

// APType implements BaseObject.APType. It reads the column, and returns no error.
func (o *OutboxObject) APType() (string, error) {
	return o.APTypeColumn, nil
}

// APID implements BaseObject.APID. It reads the column, and returns no error.
func (o *OutboxObject) APID() (string, error) {
	return o.APIDColumn, nil
}

// APContext implements BaseObject.APContext. It reads the column, and returns no error.
func (o *OutboxObject) APContext() (*string, error) {
	return o.APContextColumn, nil
}

// APPublishedAt implements BaseObject.APPublishedAt. It reads the column, so it always
// returns true and no error.
func (o *OutboxObject) APPublishedAt() (time.Time, bool, error) {
	return o.APPublishedAtColumn, true, nil
}

// ActivityObjectAPID implements BaseObject.ActivityObjectAPID. It reads the column, and
// returns no error.
func (o *OutboxObject) ActivityObjectAPID() (*string, error) {
	return o.ActivityObjectAPIDColumn, nil
}

// Visibility implements BaseObject.Visibility.
func (o *OutboxObject) Visibility() VisibilityEnum {
	return o.VisibilityColumn
}

// OGMeta implements BaseObject.OGMeta.
func (o *OutboxObject) OGMeta() []map[string]any {
	return o.OGMetaColumn
}

// URL implements BaseObject.URL. An Article with a slug has its URL on this server.
// Another object has the URL of ObjectData.URL, with its errors.
func (o *OutboxObject) URL() (string, error) {
	// XXX: rewrite old URL here for compat
	if o.APTypeColumn == "Article" && o.Slug != nil && *o.Slug != "" && o.PublicID != "" {
		// public_id[:7] gives a shorter ID whole. The server writes 32 characters, so only a
		// row of another writer is shorter.
		publicID := o.PublicID[:min(7, len(o.PublicID))]
		return fmt.Sprintf("%s/articles/%s/%s", config.BaseURL, publicID, *o.Slug), nil
	}
	objectURL, err := o.ObjectData.URL()
	if err != nil {
		return "", fmt.Errorf("read the URL of the outbox object %s: %w", o.APIDColumn, err)
	}
	return objectURL, nil
}

// Follower is an actor that follows the local actor.
type Follower struct {
	ID            int64     `db:"id"`
	CreatedAt     time.Time `db:"created_at,default=now"`
	UpdatedAt     time.Time `db:"updated_at,default=now"`
	ActorID       int64     `db:"actor_id"`
	InboxObjectID int64     `db:"inbox_object_id"`
	APActorID     string    `db:"ap_actor_id"`

	// Actor is the actor of ActorID, or nil when the query does not load it.
	Actor *Actor
	// InboxObject is the object of InboxObjectID, or nil when the query does not load it.
	InboxObject *InboxObject
}

// TableName implements database.Row.
func (m *Follower) TableName() string {
	return "follower"
}

// Following is an actor that the local actor follows.
type Following struct {
	ID             int64     `db:"id"`
	CreatedAt      time.Time `db:"created_at,default=now"`
	UpdatedAt      time.Time `db:"updated_at,default=now"`
	ActorID        int64     `db:"actor_id"`
	OutboxObjectID int64     `db:"outbox_object_id"`
	APActorID      string    `db:"ap_actor_id"`

	// Actor is the actor of ActorID, or nil when the query does not load it.
	Actor *Actor
	// OutboxObject is the object of OutboxObjectID, or nil when the query does not load it.
	OutboxObject *OutboxObject
}

// TableName implements database.Row.
func (m *Following) TableName() string {
	return "following"
}

// IncomingActivity is a received activity in the queue of the incoming worker.
type IncomingActivity struct {
	ID        int64     `db:"id"`
	CreatedAt time.Time `db:"created_at,default=now"`
	// An incoming activity can be a webmention.
	WebmentionSource *string `db:"webmention_source"`
	// Or an ActivityPub object.
	SentByAPActorID *string `db:"sent_by_ap_actor_id"`
	APID            *string `db:"ap_id"`
	// APObject is the received object. nil is NULL.
	APObject RawObject `db:"ap_object"`
	Tries    int64     `db:"tries"`
	// NextTry is nil when there is no other try.
	NextTry     *time.Time `db:"next_try,default=now"`
	LastTry     *time.Time `db:"last_try"`
	IsProcessed bool       `db:"is_processed"`
	IsErrored   bool       `db:"is_errored"`
	// Error is the text of the last error.
	Error *string `db:"error"`
}

// TableName implements database.Row.
func (m *IncomingActivity) TableName() string {
	return "incoming_activity"
}

// OutgoingActivity is a delivery in the queue of the outgoing worker.
type OutgoingActivity struct {
	ID        int64     `db:"id"`
	CreatedAt time.Time `db:"created_at,default=now"`
	// Recipient is the URL that receives the delivery.
	Recipient      string `db:"recipient"`
	OutboxObjectID *int64 `db:"outbox_object_id"`
	// Can also reference an inbox object if it needs to be forwarded.
	InboxObjectID *int64 `db:"inbox_object_id"`
	// The source will be the outbox object URL.
	WebmentionTarget *string `db:"webmention_target"`
	Tries            int64   `db:"tries"`
	// NextTry is nil when there is no other try.
	NextTry        *time.Time `db:"next_try,default=now"`
	LastTry        *time.Time `db:"last_try"`
	LastStatusCode *int64     `db:"last_status_code"`
	LastResponse   *string    `db:"last_response"`
	IsSent         bool       `db:"is_sent"`
	IsErrored      bool       `db:"is_errored"`
	// Error is the text of the last error.
	Error *string `db:"error"`

	// OutboxObject is the object of OutboxObjectID, or nil when the query does not load it.
	OutboxObject *OutboxObject
	// InboxObject is the object of InboxObjectID, or nil when the query does not load it.
	InboxObject *InboxObject
}

// TableName implements database.Row.
func (m *OutgoingActivity) TableName() string {
	return "outgoing_activity"
}

// AnyboxObject returns the object to deliver: OutboxObject, or else InboxObject. It
// returns nil when the query did not load the object. It panics when the row has neither
// ID, which the server never writes.
func (m *OutgoingActivity) AnyboxObject() AnyboxObject {
	switch {
	case m.OutboxObjectID != nil:
		if m.OutboxObject == nil {
			return nil
		}
		return m.OutboxObject
	case m.InboxObjectID != nil:
		if m.InboxObject == nil {
			return nil
		}
		return m.InboxObject
	default:
		panic("Should never happen")
	}
}

// TaggedOutboxObject is a hashtag of an object of the outbox.
type TaggedOutboxObject struct {
	ID             int64 `db:"id"`
	OutboxObjectID int64 `db:"outbox_object_id"`
	// Tag is the name of the hashtag, without the "#", in lower case.
	Tag string `db:"tag"`

	// OutboxObject is the object of OutboxObjectID, or nil when the query does not load it.
	OutboxObject *OutboxObject
}

// TableName implements database.Row.
func (m *TaggedOutboxObject) TableName() string {
	return "tagged_outbox_object"
}

// Upload is an uploaded file.
type Upload struct {
	ID        int64     `db:"id"`
	CreatedAt time.Time `db:"created_at,default=now"`
	// ContentType is the media type of the file.
	ContentType string `db:"content_type"`
	// ContentHash is the BLAKE2b-256 hash of the file, in hexadecimal.
	ContentHash  string `db:"content_hash"`
	HasThumbnail bool   `db:"has_thumbnail"`
	// Only set for images.
	Blurhash *string `db:"blurhash"`
	// Width and Height are in pixels.
	Width  *int64 `db:"width"`
	Height *int64 `db:"height"`
}

// TableName implements database.Row.
func (m *Upload) TableName() string {
	return "upload"
}

// IsImage reports whether the file is an image.
func (m *Upload) IsImage() bool {
	return strings.HasPrefix(m.ContentType, "image")
}

// OutboxObjectAttachment attaches an upload to an object of the outbox.
type OutboxObjectAttachment struct {
	ID        int64     `db:"id"`
	CreatedAt time.Time `db:"created_at,default=now"`
	Filename  string    `db:"filename"`
	// Alt is the alternative text.
	Alt            *string `db:"alt"`
	OutboxObjectID int64   `db:"outbox_object_id"`
	UploadID       int64   `db:"upload_id"`

	// Upload is the file of UploadID, or nil when the query does not load it.
	Upload *Upload
}

// TableName implements database.Row.
func (m *OutboxObjectAttachment) TableName() string {
	return "outbox_object_attachment"
}

// IndieAuthAuthorizationRequest is an IndieAuth authorization that the user accepted.
type IndieAuthAuthorizationRequest struct {
	ID        int64     `db:"id"`
	CreatedAt time.Time `db:"created_at,default=now"`
	Code      string    `db:"code"`
	// Scope is a list of scopes, separated by spaces.
	Scope               string  `db:"scope"`
	RedirectURI         string  `db:"redirect_uri"`
	ClientID            string  `db:"client_id"`
	CodeChallenge       *string `db:"code_challenge"`
	CodeChallengeMethod *string `db:"code_challenge_method"`
	IsUsed              bool    `db:"is_used"`
}

// TableName implements database.Row.
func (m *IndieAuthAuthorizationRequest) TableName() string {
	return "indieauth_authorization_request"
}

// IndieAuthAccessToken is an access token.
type IndieAuthAccessToken struct {
	ID        int64     `db:"id"`
	CreatedAt time.Time `db:"created_at,default=now"`
	// Will be null for personal access tokens.
	IndieAuthAuthorizationRequestID *int64  `db:"indieauth_authorization_request_id"`
	AccessToken                     string  `db:"access_token"`
	RefreshToken                    *string `db:"refresh_token"`
	// ExpiresIn is the lifetime of the token, from CreatedAt.
	ExpiresIn database.Duration[config.Seconds] `db:"expires_in"`
	// Scope is a list of scopes, separated by spaces.
	Scope        string `db:"scope"`
	IsRevoked    bool   `db:"is_revoked"`
	WasRefreshed bool   `db:"was_refreshed"`

	// IndieAuthAuthorizationRequest is the request of IndieAuthAuthorizationRequestID, or
	// nil when the ID is nil or the query does not load it.
	IndieAuthAuthorizationRequest *IndieAuthAuthorizationRequest
}

// TableName implements database.Row.
func (m *IndieAuthAccessToken) TableName() string {
	return "indieauth_access_token"
}

// OAuthClient is a registered OAuth client.
type OAuthClient struct {
	ID        int64     `db:"id"`
	CreatedAt time.Time `db:"created_at,default=now"`
	// ClientName to RedirectURIs, and ClientURI to Scope, come from the request.
	ClientName   string   `db:"client_name"`
	RedirectURIs []string `db:"redirect_uris"`
	// Optional in the request.
	ClientURI *string `db:"client_uri"`
	LogoURI   *string `db:"logo_uri"`
	Scope     *string `db:"scope"`
	// ClientID and ClientSecret are the response.
	ClientID     string `db:"client_id"`
	ClientSecret string `db:"client_secret"`
}

// TableName implements database.Row.
func (m *OAuthClient) TableName() string {
	return "oauth_client"
}

// WebmentionType is the kind of a Webmention. Its constants hold the names of the members
// of the original, which the database stores.
type WebmentionType string

// The members of WebmentionType.
const (
	WebmentionTypeUnknown WebmentionType = "UNKNOWN"
	WebmentionTypeLike    WebmentionType = "LIKE"
	WebmentionTypeReply   WebmentionType = "REPLY"
	WebmentionTypeRepost  WebmentionType = "REPOST"
)

// Webmention is a received Webmention.
type Webmention struct {
	ID        int64     `db:"id"`
	CreatedAt time.Time `db:"created_at,default=now"`
	IsDeleted bool      `db:"is_deleted"`
	// Source is the URL of the page that mentions Target.
	Source string `db:"source"`
	// SourceMicroformats is the parsed microformats2 data of the source page. nil is NULL.
	SourceMicroformats map[string]any `db:"source_microformats"`
	Target             string         `db:"target"`
	OutboxObjectID     int64          `db:"outbox_object_id"`
	// WebmentionType is nil for rows of an old version of the original.
	WebmentionType *WebmentionType `db:"webmention_type"`

	// OutboxObject is the object of OutboxObjectID, or nil when the query does not load it.
	OutboxObject *OutboxObject
}

// TableName implements database.Row.
func (m *Webmention) TableName() string {
	return "webmention"
}

// AsFacepileItem returns the author of the Webmention, from SourceMicroformats. It
// returns nil when there are no microformats or no author, and also when the data does
// not have the expected form. In the last case, it logs a warning.
func (m *Webmention) AsFacepileItem() *webmention.Webmention {
	if len(m.SourceMicroformats) == 0 {
		return nil
	}
	// TODO: return a facepile with the unknown image
	warning := fmt.Sprintf("Failed to generate facefile item for Webmention id=%d", m.ID)
	rawItems, ok := m.SourceMicroformats["items"].([]any)
	if !ok {
		slog.Warn(warning)
		return nil
	}
	items := []map[string]any{}
	for _, rawItem := range rawItems {
		// An item that is not an object becomes a nil map. FromMicroformats fails only
		// when it reaches it, as the original does.
		item, _ := rawItem.(map[string]any)
		items = append(items, item)
	}
	face, err := webmention.FromMicroformats(items, m.Source)
	if err != nil {
		slog.Warn(warning)
		return nil
	}
	return face
}

// PollType is the kind of a poll, as the property of a Question names its items. The
// database stores the value of the constant.
type PollType string

// The kinds of a poll.
const (
	PollTypeOneOf PollType = "oneOf"
	PollTypeAnyOf PollType = "anyOf"
)

// PollAnswer is a vote of an actor in a poll of the local actor.
type PollAnswer struct {
	ID             int64     `db:"id"`
	CreatedAt      time.Time `db:"created_at,default=now"`
	OutboxObjectID int64     `db:"outbox_object_id"`
	PollType       PollType  `db:"poll_type"`
	InboxObjectID  int64     `db:"inbox_object_id"`
	ActorID        int64     `db:"actor_id"`
	// Name is the name of the chosen poll item.
	Name string `db:"name"`

	// OutboxObject is the object of OutboxObjectID, or nil when the query does not load it.
	OutboxObject *OutboxObject
	// InboxObject is the object of InboxObjectID, or nil when the query does not load it.
	InboxObject *InboxObject
	// Actor is the actor of ActorID, or nil when the query does not load it.
	Actor *Actor
}

// TableName implements database.Row.
func (m *PollAnswer) TableName() string {
	return "poll_answer"
}

// NotificationType is the kind of a notification. Its constants hold the names of the
// members of the original, which the database stores.
type NotificationType string

// The members of NotificationType.
const (
	NotificationTypeNewFollower             NotificationType = "NEW_FOLLOWER"
	NotificationTypePendingIncomingFollower NotificationType = "PENDING_INCOMING_FOLLOWER"
	NotificationTypeRejectedFollower        NotificationType = "REJECTED_FOLLOWER"
	NotificationTypeUnfollow                NotificationType = "UNFOLLOW"
	NotificationTypeFollowRequestAccepted   NotificationType = "FOLLOW_REQUEST_ACCEPTED"
	NotificationTypeFollowRequestRejected   NotificationType = "FOLLOW_REQUEST_REJECTED"
	NotificationTypeMove                    NotificationType = "MOVE"
	NotificationTypeLike                    NotificationType = "LIKE"
	NotificationTypeUndoLike                NotificationType = "UNDO_LIKE"
	NotificationTypeAnnounce                NotificationType = "ANNOUNCE"
	NotificationTypeUndoAnnounce            NotificationType = "UNDO_ANNOUNCE"
	NotificationTypeMention                 NotificationType = "MENTION"
	NotificationTypeNewWebmention           NotificationType = "NEW_WEBMENTION"
	NotificationTypeUpdatedWebmention       NotificationType = "UPDATED_WEBMENTION"
	NotificationTypeDeletedWebmention       NotificationType = "DELETED_WEBMENTION"
	// incoming
	NotificationTypeBlocked   NotificationType = "BLOCKED"
	NotificationTypeUnblocked NotificationType = "UNBLOCKED"
	// outgoing
	NotificationTypeBlock   NotificationType = "BLOCK"
	NotificationTypeUnblock NotificationType = "UNBLOCK"
)

// Value returns the value of the member in the original: its name in lower case, as
// "new_follower". The configuration and the templates use the value.
func (t NotificationType) Value() string {
	return strings.ToLower(string(t))
}

// Notification is a notification for the user.
type Notification struct {
	ID               int64             `db:"id"`
	CreatedAt        time.Time         `db:"created_at,default=now"`
	NotificationType *NotificationType `db:"notification_type"`
	IsNew            bool              `db:"is_new,default=true"`
	ActorID          *int64            `db:"actor_id"`
	OutboxObjectID   *int64            `db:"outbox_object_id"`
	InboxObjectID    *int64            `db:"inbox_object_id"`
	WebmentionID     *int64            `db:"webmention_id"`
	// IsAccepted and IsRejected are nil until the user answers a follow request.
	IsAccepted *bool `db:"is_accepted"`
	IsRejected *bool `db:"is_rejected"`

	// Actor is the actor of ActorID, or nil when the query does not load it.
	Actor *Actor
	// OutboxObject is the object of OutboxObjectID, or nil when the query does not load it.
	OutboxObject *OutboxObject
	// InboxObject is the object of InboxObjectID, or nil when the query does not load it.
	InboxObject *InboxObject
	// Webmention is the Webmention of WebmentionID, or nil when the query does not load it.
	Webmention *Webmention
}

// TableName implements database.Row.
func (m *Notification) TableName() string {
	return "notifications"
}

// PORT STATUS: confidence=high todos=0
