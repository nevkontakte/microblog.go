// Translated from app/templates/utils.html.

package templates

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/nevkontakte/microblog.go/internal/app"
	"github.com/nevkontakte/microblog.go/internal/datetime"
	"github.com/nevkontakte/microblog.go/internal/route"
)

// ObjectBox is the data of the template "object", the macro display_object: one object,
// with its actor, its content and its actions. Layout.ObjectBox makes it.
//
// The fields that only one model has, as the counts of an object of the outbox, are
// methods here. For an object without the field they return the zero value, as an
// undefined attribute is false in the original.
type ObjectBox struct {
	Layout

	// Object is the object. It is never nil. It is an *app.InboxObject, an
	// *app.OutboxObject or an *app.RemoteObject. A saved object of the inbox must have its
	// actor loaded, and an object of the outbox must have its attachments loaded.
	Object app.BaseObject
	// Likes and Shares are the faces of the actors that liked and shared the object. Only
	// the page of the object has them.
	Likes, Shares []*app.Face
	// Webmentions are the Webmentions of the object. Only the page of the object has them.
	Webmentions []*app.Webmention
	// Expanded marks a reply that the page of a thread shows open.
	Expanded bool
	// ActorsMetadata holds the relations of the actors of the page. It can be nil.
	ActorsMetadata app.ActorsMetadata
	// IsObjectPage is true on the page of the object.
	IsObjectPage bool
	// IsHEntry adds the class h-entry. Layout.ObjectBox sets it to true.
	IsHEntry bool
}

// ObjectBox returns the box of object, with IsHEntry set, as by default in the original.
// The caller sets the other fields, which are empty here. object must not be nil.
func (l Layout) ObjectBox(object app.BaseObject) ObjectBox {
	return ObjectBox{Layout: l, Object: object, IsHEntry: true}
}

// IsShown reports whether the page shows the object: ap_type is "Note", "Article",
// "Video", "Page", "Question" or "Event". It returns the error of APType.
func (b ObjectBox) IsShown() (bool, error) {
	apType, err := b.Object.APType()
	if err != nil {
		return false, fmt.Errorf("read the type of the object to show: %w", err)
	}
	return slices.Contains(
		[]string{"Note", "Article", "Video", "Page", "Question", "Event"}, apType), nil
}

// IsArticleMode is is_article_mode: it reports whether the box is the page of an Article
// of this server. It returns the error of APType.
func (b ObjectBox) IsArticleMode() (bool, error) {
	apType, err := b.Object.APType()
	if err != nil {
		return false, fmt.Errorf("read the type of the object for the article mode: %w", err)
	}
	return b.Object.IsFromOutbox() && apType == "Article" && b.IsObjectPage, nil
}

// AuthorBox is display_actor(object.actor, actors_metadata, embedded=True): the box of
// the actor of the object. It returns an error when the object has no loaded actor.
func (b ObjectBox) AuthorBox() (ActorBox, error) {
	actor := b.Object.Actor()
	if actor == nil {
		return ActorBox{}, errors.New("show the actor of the object: the actor is not loaded")
	}
	box := b.Layout.ActorBox(actor, b.ActorsMetadata)
	box.Embedded = true
	return box, nil
}

// InReplyTo is object.in_reply_to: the ID of the object that this object answers, or ""
// when it answers nothing. It returns the error of BaseObject.InReplyTo.
func (b ObjectBox) InReplyTo() (string, error) {
	inReplyTo, err := b.Object.InReplyTo()
	if err != nil {
		return "", fmt.Errorf("read the object that the object answers: %w", err)
	}
	if inReplyTo == nil {
		return "", nil
	}
	return *inReplyTo, nil
}

// InReplyToURL returns the target of the "in reply to" link. For the admin, a reply to an
// object of another server goes to the lookup page. Every other reply goes to InReplyTo.
func (b ObjectBox) InReplyToURL() (string, error) {
	inReplyTo, err := b.InReplyTo()
	if err != nil {
		return "", fmt.Errorf("read the target of the reply link: %w", err)
	}
	if !b.IsAdmin {
		return inReplyTo, nil
	}
	fromInbox, err := b.Object.IsInReplyToFromInbox()
	if err != nil {
		return "", fmt.Errorf("test if the reply answers another server: %w", err)
	}
	if fromInbox {
		return b.LookupURL(inReplyTo), nil
	}
	return inReplyTo, nil
}

// PublishedAt is object.ap_published_at. It returns an error when the date is not valid,
// and when the object has no date, where the original fails too.
func (b ObjectBox) PublishedAt() (time.Time, error) {
	publishedAt, ok, err := b.Object.APPublishedAt()
	if err != nil {
		return time.Time{}, fmt.Errorf("read the publication time of the object: %w", err)
	}
	if !ok {
		return time.Time{}, errors.New("show the publication time of the object: it has none")
	}
	return publishedAt, nil
}

// utcOffset is the end of isoformat() in Python for a time with the zone UTC. The
// original has this zone on a time that it parses from an ActivityPub object. A time from
// the database has no zone.
const utcOffset = "+00:00"

// PublishedAtISO is object.ap_published_at.replace(microsecond=0).isoformat(). It returns
// the errors of PublishedAt.
func (b ObjectBox) PublishedAtISO() (string, error) {
	publishedAt, err := b.PublishedAt()
	if err != nil {
		return "", fmt.Errorf("format the publication time of the object: %w", err)
	}
	iso := datetime.Isoformat(dropMicroseconds(publishedAt))
	if !b.Object.IsFromDB() {
		iso += utcOffset
	}
	return iso, nil
}

// PollEndTimeISO is object.poll_end_time.replace(microsecond=0).isoformat(). It returns ""
// when the poll has no end time, and the error of PollEndTime.
func (b ObjectBox) PollEndTimeISO() (string, error) {
	endTime, err := b.Object.PollEndTime()
	if err != nil {
		return "", fmt.Errorf("format the end time of the poll: %w", err)
	}
	if endTime == nil {
		return "", nil
	}
	return datetime.Isoformat(dropMicroseconds(*endTime)) + utcOffset, nil
}

// ObjectPlace is the location of an object, as the page writes it.
type ObjectPlace struct {
	// Name is the name of the place, or "" when it has none.
	Name string
	// Latitude and Longitude are in degrees, as Python prints the JSON values.
	Latitude, Longitude string
}

// Location returns object.ap_object.location when it is a "Place" with a latitude and a
// longitude, and else nil. A latitude or a longitude of 0 counts as missing, as in the
// original.
func (b ObjectBox) Location() *ObjectPlace {
	var location app.RawObject
	switch value := b.Object.APObject()["location"].(type) {
	case map[string]any:
		location = value
	case app.RawObject:
		location = value
	}
	if location["type"] != "Place" ||
		!location.Truthy("latitude") || !location.Truthy("longitude") {
		return nil
	}
	place := &ObjectPlace{
		Latitude:  pyString(location["latitude"]),
		Longitude: pyString(location["longitude"]),
	}
	if location.Truthy("name") {
		place.Name = pyString(location["name"])
	}
	return place
}

// pyString returns str(value) of Python for a string, a number or a boolean from JSON,
// and "None" for nil. A RawObject holds each JSON number as a float64, so an integral
// number has no ".0". A JSON "48.0" gives "48" here, and "48.0" in Python.
func pyString(value any) string {
	switch v := value.(type) {
	case nil:
		return "None"
	case bool:
		if v {
			return "True"
		}
		return "False"
	case float64:
		// Python uses an exponent only for a very small or a very large number.
		abs := math.Abs(v)
		if abs != 0 && (abs < 1e-4 || abs >= 1e16) {
			return strconv.FormatFloat(v, 'e', -1, 64)
		}
		return strconv.FormatFloat(v, 'f', -1, 64)
	default:
		return fmt.Sprint(v)
	}
}

// Summary is object.summary: the summary of the object as HTML that is not yet clean, or
// "" when it has none. It returns the error of BaseObject.Summary.
func (b ObjectBox) Summary() (string, error) {
	summary, err := b.Object.Summary()
	if err != nil {
		return "", fmt.Errorf("read the summary to show: %w", err)
	}
	if summary == nil {
		return "", nil
	}
	return *summary, nil
}

// votedForAnswers is object.voted_for_answers. Only an object of the inbox has it.
func (b ObjectBox) votedForAnswers() []string {
	if object, ok := b.Object.(*app.InboxObject); ok {
		return object.VotedForAnswers
	}
	return nil
}

// CanVote is can_vote: the admin can vote on a poll of the inbox that did not end and
// that the admin did not vote on. It returns the error of IsPollEnded.
func (b ObjectBox) CanVote() (bool, error) {
	ended, err := b.Object.IsPollEnded()
	if err != nil {
		return false, fmt.Errorf("test if the admin can vote: %w", err)
	}
	return b.IsAdmin && b.Object.IsFromInbox() && !ended && len(b.votedForAnswers()) == 0, nil
}

// VotedFor reports whether the admin voted for item, an item of the poll: item.name is in
// object.voted_for_answers.
func (b ObjectBox) VotedFor(item app.RawObject) bool {
	name, ok := item["name"].(string)
	return ok && slices.Contains(b.votedForAnswers(), name)
}

// ItemVotes is item.replies.totalItems, as the page writes it: the number of votes for
// item. It returns "" when the replies have no total, and an error when item has no
// replies.
func (b ObjectBox) ItemVotes(item app.RawObject) (string, error) {
	var replies map[string]any
	switch value := item["replies"].(type) {
	case map[string]any:
		replies = value
	case app.RawObject:
		replies = value
	default:
		return "", fmt.Errorf("read the votes of the poll item %v: no replies object", item)
	}
	total, ok := replies["totalItems"]
	if !ok {
		return "", nil
	}
	return pyString(total), nil
}

// FirstOGMeta returns the first entry of object.og_meta, or nil when there is none.
func (b ObjectBox) FirstOGMeta() map[string]any {
	entries := b.Object.OGMeta()
	if len(entries) == 0 {
		return nil
	}
	return entries[0]
}

// AttachmentItems returns the attachments of the object for the template "attachments". It
// returns the errors of NewAttachmentItems.
func (b ObjectBox) AttachmentItems() ([]AttachmentItem, error) {
	items, err := NewAttachmentItems(b.Object)
	if err != nil {
		return nil, fmt.Errorf("make the attachments of the object: %w", err)
	}
	return items, nil
}

// RemoteInteractionURL returns the target of the link "interact from your instance". Only
// a visitor of the page of an object of this server has the link. It returns "" for no
// link, also on the pages under "/remote_interaction". It returns the error of APID.
func (b ObjectBox) RemoteInteractionURL() (string, error) {
	if !b.Object.IsFromOutbox() || !b.IsObjectPage || b.IsAdmin ||
		strings.HasPrefix(b.Request.URL.Path, route.Path(route.RemoteInteraction)) {
		return "", nil
	}
	apID, err := b.Object.APID()
	if err != nil {
		return "", fmt.Errorf("read the ID for the remote interaction link: %w", err)
	}
	// BUG(port): as in ProfileURL, the value is not encoded.
	return b.URLFor(route.RemoteInteraction) + "?ap_id=" + apID, nil
}

// VisibilityValue is object.visibility.value: the value of the enum of the original, as
// "public" or "followers-only".
func (b ObjectBox) VisibilityValue() string {
	// app.VisibilityEnum holds the name of the member. The value is the name in lower
	// case, with "-" for "_".
	return strings.ReplaceAll(strings.ToLower(string(b.Object.Visibility())), "_", "-")
}

// IsShareable reports whether the admin can share the object: object.visibility is public
// or unlisted.
func (b ObjectBox) IsShareable() bool {
	visibility := b.Object.Visibility()
	return visibility == app.VisibilityPublic || visibility == app.VisibilityUnlisted
}

// outbox returns the object when it is an object of the outbox, and else an empty one, so
// that each field has its zero value.
func (b ObjectBox) outbox() *app.OutboxObject {
	if object, ok := b.Object.(*app.OutboxObject); ok {
		return object
	}
	return &app.OutboxObject{}
}

// inbox is as outbox, for an object of the inbox.
func (b ObjectBox) inbox() *app.InboxObject {
	if object, ok := b.Object.(*app.InboxObject); ok {
		return object
	}
	return &app.InboxObject{}
}

// PublicID is object.public_id, or "" for an object that is not in the outbox.
func (b ObjectBox) PublicID() string { return b.outbox().PublicID }

// IsPinned is object.is_pinned. It is false for an object that is not in the outbox.
func (b ObjectBox) IsPinned() bool { return b.outbox().IsPinned }

// LikesCount is object.likes_count. It is 0 for an object that is not in the outbox.
func (b ObjectBox) LikesCount() int64 { return b.outbox().LikesCount }

// AnnouncesCount is object.announces_count. It is 0 for an object that is not in the
// outbox.
func (b ObjectBox) AnnouncesCount() int64 { return b.outbox().AnnouncesCount }

// WebmentionsCount is object.webmentions_count. It is 0 for an object that is not in the
// outbox.
func (b ObjectBox) WebmentionsCount() int64 { return b.outbox().WebmentionsCount }

// RepliesCount is object.replies_count. It is 0 for an object that is not saved.
func (b ObjectBox) RepliesCount() int64 {
	switch object := b.Object.(type) {
	case *app.InboxObject:
		return object.RepliesCount
	case *app.OutboxObject:
		return object.RepliesCount
	default:
		return 0
	}
}

// IsBookmarked is object.is_bookmarked. It is false for an object that is not in the
// inbox.
func (b ObjectBox) IsBookmarked() bool { return b.inbox().IsBookmarked }

// LikedViaOutboxObjectAPID is object.liked_via_outbox_object_ap_id: the ID of the Like of
// the admin, or "" when there is none.
func (b ObjectBox) LikedViaOutboxObjectAPID() string {
	if id := b.inbox().LikedViaOutboxObjectAPID; id != nil {
		return *id
	}
	return ""
}

// AnnouncedViaOutboxObjectAPID is object.announced_via_outbox_object_ap_id: the ID of the
// Announce of the admin, or "" when there is none.
func (b ObjectBox) AnnouncedViaOutboxObjectAPID() string {
	if id := b.inbox().AnnouncedViaOutboxObjectAPID; id != nil {
		return *id
	}
	return ""
}

// RepliesURL returns the target of the link with the number of replies. For the admin, an
// object that is not in the outbox goes to its admin page, at its own element when it is a
// reply. Every other object goes to its URL.
func (b ObjectBox) RepliesURL() (string, error) {
	if !b.IsAdmin || b.Object.IsFromOutbox() {
		objectURL, err := b.Object.URL()
		if err != nil {
			return "", fmt.Errorf("read the URL for the replies link: %w", err)
		}
		return objectURL, nil
	}
	apID, err := b.Object.APID()
	if err != nil {
		return "", fmt.Errorf("read the ID for the replies link: %w", err)
	}
	// BUG(port): as in ProfileURL, the value is not encoded.
	repliesURL := b.URLFor(route.AdminObject) + "?ap_id=" + apID
	inReplyTo, err := b.InReplyTo()
	if err != nil {
		return "", fmt.Errorf("test if the object of the replies link is a reply: %w", err)
	}
	if inReplyTo == "" {
		return repliesURL, nil
	}
	permalinkID, err := b.Object.PermalinkID()
	if err != nil {
		return "", fmt.Errorf("read the permalink ID for the replies link: %w", err)
	}
	return repliesURL + "#" + permalinkID, nil
}

// MoreLikes is object.likes_count - likes|length: the number of likes without a face. It
// is 0 or less when the faces show each like.
func (b ObjectBox) MoreLikes() int64 { return b.LikesCount() - int64(len(b.Likes)) }

// MoreShares is as MoreLikes, for the shares.
func (b ObjectBox) MoreShares() int64 { return b.AnnouncesCount() - int64(len(b.Shares)) }

// FaceURL returns the target of the face of a like or a share. For the admin, a face of an
// actor goes to the admin profile of the actor. Every other face goes to its URL.
func (b ObjectBox) FaceURL(face *app.Face) string {
	if b.IsAdmin && face.APActorID != nil && *face.APActorID != "" {
		return b.ProfileURL(*face.APActorID)
	}
	return face.URL
}

// PORT STATUS: confidence=high todos=0
