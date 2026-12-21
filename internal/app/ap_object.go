// Translated from app/ap_object.py.

package app

import (
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/nevkontakte/microblog.go/internal/config"
	"github.com/nevkontakte/microblog.go/internal/datetime"
	"github.com/nevkontakte/microblog.go/internal/markdown"
)

// BaseObject is an ActivityPub object: a remote object that is not saved (RemoteObject),
// or a saved object (the models InboxObject and OutboxObject). It is the base class
// Object of the original. A method that can fail in the original returns an error.
type BaseObject interface {
	// IsFromDB reports whether the object is a saved object.
	IsFromDB() bool
	// IsFromOutbox reports whether the object is an object of the outbox.
	IsFromOutbox() bool
	// IsFromInbox reports whether the object is an object of the inbox.
	IsFromInbox() bool

	// APType returns the first type of the object. It returns an error when the object
	// has no type.
	APType() (string, error)
	// APObject returns the ActivityPub object.
	APObject() RawObject
	// APID returns the ID of the object. It returns an error when the object has no ID.
	APID() (string, error)
	// APActorID returns the ID of the actor of the object, see GetActorID.
	APActorID() (string, error)
	// APPublishedAt returns the time in the "published" of the object, or in its
	// "created" when it has no "published". It returns false when it has neither. It
	// returns an error when the value is not a valid date.
	APPublishedAt() (time.Time, bool, error)
	// Actor returns the actor of the object.
	Actor() BaseActor
	// Visibility returns the audience of the object.
	Visibility() VisibilityEnum
	// APContext returns the "context" of the object, or its "conversation" when the
	// "context" is empty. It returns nil when it has neither. It returns an error when
	// the value is not a string.
	APContext() (*string, error)
	// Sensitive reports whether the object is marked as sensitive. It returns an error
	// when "sensitive" is not a boolean.
	Sensitive() (bool, error)
	// Tags returns the tags of the object: hashtags, mentions and emoji. It returns an
	// error when a tag is not an object.
	Tags() ([]RawObject, error)
	// InlinedImages returns the "src" of each image in the content of the object. It
	// returns the error of Content, and an error when the content cannot be parsed as
	// HTML.
	InlinedImages() (map[string]struct{}, error)
	// Attachments returns the attachments of the object, and the video links of a
	// Video. It returns an error when an attachment or a video link is not valid, and
	// the error of APType.
	Attachments() ([]Attachment, error)
	// URL returns the "url" of the object, or its ID when it has no usable "url". It
	// returns an error when an item of the "url" list is not valid, and the error of
	// APID.
	URL() (string, error)
	// Content returns the content of the object, as HTML. A content with the media type
	// "text/markdown" is converted. It returns nil when the object has no content, and
	// an error when the content is not a string.
	Content() (*string, error)
	// Summary returns the summary of the object, or nil when it has none. It returns
	// an error when the summary is not a string.
	Summary() (*string, error)
	// Name returns the name of the object, or nil when it has none. It returns an error
	// when the name is not a string.
	Name() (*string, error)
	// PermalinkID returns the ID of the HTML element of the object, "permalink-" and the
	// MD5 sum of the ID of the object. It returns the error of APID.
	PermalinkID() (string, error)
	// ActivityObjectAPID returns the ID of the "object" of an activity, or nil when
	// there is no "object". It returns an error when GetID does.
	ActivityObjectAPID() (*string, error)
	// InReplyTo returns the "inReplyTo" of the object, or nil when it has none. It
	// returns an error when the value is not a string.
	InReplyTo() (*string, error)
	// IsLocalReply reports whether the object replies to an object of this server and
	// has a content (a vote of a poll has none). It returns the errors of InReplyTo and
	// Content.
	IsLocalReply() (bool, error)
	// IsInReplyToFromInbox reports whether the object replies to an object of another
	// server. It is false when the object replies to nothing. It returns the error of
	// InReplyTo.
	IsInReplyToFromInbox() (bool, error)
	// HasLDSignature reports whether the object has a JSON-LD signature.
	HasLDSignature() bool
	// IsPollEnded reports whether the end time of the poll is in the past. It is false
	// for an object without an end time. It returns the error of PollEndTime.
	IsPollEnded() (bool, error)
	// PollItems returns the "oneOf" of the object, or its "anyOf" when the "oneOf" is
	// empty. It returns an error when the value is not a list of objects.
	PollItems() ([]RawObject, error)
	// PollEndTime returns the end time of the poll, or nil when it has none. It returns
	// an error when the value is not a valid date.
	PollEndTime() (*time.Time, error)
	// PollVotersCount returns the number of voters of the poll: its "votersCount", or
	// else the sum of the "totalItems" of the replies of its items. It returns nil when
	// the poll has no items. It returns an error when a value is not an integer, and the
	// error of PollItems.
	PollVotersCount() (*int, error)
	// IsOneOfPoll reports whether a voter can choose one item only.
	IsOneOfPoll() bool
	// OGMeta returns the Open Graph data of the object, or nil when it has none.
	OGMeta() []map[string]any
}

// ObjectData is the ActivityPub object of an object. Its methods are the properties of
// the base class Object of the original that only read the object. RemoteObject and the
// models embed it, as their Python classes inherit from Object.
//
// The properties that RemoteObject and the models define in another way are not here:
// APObject, Actor, Visibility, OGMeta and, for the models, the columns. The models define
// IsFromDB, and IsFromInbox or IsFromOutbox, again to return true. A method that reads a
// property that a model replaces reads it from the object (ADR 0058).
//
// PERF(port): Python caches the result of a cached_property (APType, APPublishedAt,
// InlinedImages, Attachments, URL, Content, PermalinkID, PollItems, PollEndTime,
// PollVotersCount, IsOneOfPoll). Each call here makes the result again. The fast version
// keeps it in the model.
type ObjectData RawObject

// IsFromDB implements BaseObject.IsFromDB.
func (o ObjectData) IsFromDB() bool {
	return false
}

// IsFromOutbox implements BaseObject.IsFromOutbox.
func (o ObjectData) IsFromOutbox() bool {
	return false
}

// IsFromInbox implements BaseObject.IsFromInbox.
func (o ObjectData) IsFromInbox() bool {
	return false
}

// APType implements BaseObject.APType.
func (o ObjectData) APType() (string, error) {
	rawType, ok := o["type"]
	if !ok {
		return "", fmt.Errorf("read the type of %v: no type", RawObject(o))
	}
	types := AsList(rawType)
	if len(types) == 0 {
		return "", fmt.Errorf("read the type of %v: empty type list", RawObject(o))
	}
	apType, ok := types[0].(string)
	if !ok {
		return "", fmt.Errorf("read the type of %v: %v is not a string", RawObject(o), types[0])
	}
	return apType, nil
}

// APID implements BaseObject.APID.
func (o ObjectData) APID() (string, error) {
	rawID, ok := o["id"]
	if !ok {
		return "", fmt.Errorf("read the ID of %v: no id", RawObject(o))
	}
	id, err := GetID(rawID)
	if err != nil {
		return "", fmt.Errorf("get the ID from the id of the object: %w", err)
	}
	return id, nil
}

// APActorID implements BaseObject.APActorID.
func (o ObjectData) APActorID() (string, error) {
	actorID, err := GetActorID(RawObject(o))
	if err != nil {
		return "", fmt.Errorf("get the actor ID of the object: %w", err)
	}
	return actorID, nil
}

// APPublishedAt implements BaseObject.APPublishedAt.
func (o ObjectData) APPublishedAt() (time.Time, bool, error) {
	// The original asks if the result should default to None or to now() (ap_object.py:52).
	if value, ok := o["published"]; ok {
		published, ok := value.(string)
		if !ok {
			return time.Time{}, false, fmt.Errorf("read the published time of the object: %v is not a string", value)
		}
		t, err := datetime.ParseIsoformat(published)
		if err != nil {
			return time.Time{}, false, fmt.Errorf("parse the published time of the object: %w", err)
		}
		return t, true, nil
	}
	if value, ok := o["created"]; ok {
		created, ok := value.(string)
		if !ok {
			return time.Time{}, false, fmt.Errorf("read the created time of the object: %v is not a string", value)
		}
		t, err := datetime.ParseIsoformat(created)
		if err != nil {
			return time.Time{}, false, fmt.Errorf("parse the created time of the object: %w", err)
		}
		return t, true, nil
	}
	return time.Time{}, false, nil
}

// APContext implements BaseObject.APContext.
func (o ObjectData) APContext() (*string, error) {
	if RawObject(o).Truthy("context") {
		// BUG(port): the spec allows an object or a link as the "context". The original
		// returns it, and then fails where it stores it in the column of a string.
		apContext, ok := o["context"].(string)
		if !ok {
			return nil, fmt.Errorf("read the context of the object: %v is not a string", o["context"])
		}
		return &apContext, nil
	}
	// Python's "a or b" gives b as it is, also when b is "" or None.
	conversation := o["conversation"]
	if conversation == nil {
		return nil, nil
	}
	apContext, ok := conversation.(string)
	if !ok {
		return nil, fmt.Errorf("read the conversation of the object: %v is not a string", conversation)
	}
	return &apContext, nil
}

// Sensitive implements BaseObject.Sensitive.
func (o ObjectData) Sensitive() (bool, error) {
	value := o["sensitive"]
	if value == nil {
		return false, nil
	}
	sensitive, ok := value.(bool)
	if !ok {
		return false, fmt.Errorf("read the sensitive flag of the object: %v is not a boolean", value)
	}
	return sensitive, nil
}

// Tags implements BaseObject.Tags.
func (o ObjectData) Tags() ([]RawObject, error) {
	value, ok := o["tag"]
	if !ok {
		return nil, nil
	}
	tags := []RawObject{}
	for _, item := range AsList(value) {
		// BUG(port): the spec allows a link as a tag, and a link can be an IRI string.
		// The original fails when it reads such a tag.
		tag, ok := asObject(item)
		if !ok {
			return nil, fmt.Errorf("read the tags of the object: tag %v is not an object", item)
		}
		tags = append(tags, tag)
	}
	return tags, nil
}

// Content implements BaseObject.Content.
func (o ObjectData) Content() (*string, error) {
	if !RawObject(o).Truthy("content") {
		return nil, nil
	}
	content, ok := o["content"].(string)
	if !ok {
		return nil, fmt.Errorf("read the content of the object: %v is not a string", o["content"])
	}

	// PeerTube returns the content as markdown
	if mediaType, _ := o["mediaType"].(string); mediaType == "text/markdown" {
		content = markdown.Markdown(content)
	}

	return &content, nil
}

// Summary implements BaseObject.Summary.
func (o ObjectData) Summary() (*string, error) {
	value := o["summary"]
	if value == nil {
		return nil, nil
	}
	summary, ok := value.(string)
	if !ok {
		return nil, fmt.Errorf("read the summary of the object: %v is not a string", value)
	}
	return &summary, nil
}

// Name implements BaseObject.Name.
func (o ObjectData) Name() (*string, error) {
	value := o["name"]
	if value == nil {
		return nil, nil
	}
	name, ok := value.(string)
	if !ok {
		return nil, fmt.Errorf("read the name of the object: %v is not a string", value)
	}
	return &name, nil
}

// PermalinkID implements BaseObject.PermalinkID.
func (o ObjectData) PermalinkID() (string, error) {
	id, err := o.APID()
	if err != nil {
		return "", fmt.Errorf("read the ID for the permalink ID: %w", err)
	}
	sum := md5.Sum([]byte(id))
	return "permalink-" + hex.EncodeToString(sum[:]), nil
}

// ActivityObjectAPID implements BaseObject.ActivityObjectAPID.
func (o ObjectData) ActivityObjectAPID() (*string, error) {
	rawObject, ok := o["object"]
	if !ok {
		return nil, nil
	}
	id, err := GetID(rawObject)
	if err != nil {
		return nil, fmt.Errorf("get the ID of the object of the activity: %w", err)
	}
	return &id, nil
}

// InReplyTo implements BaseObject.InReplyTo.
func (o ObjectData) InReplyTo() (*string, error) {
	value := o["inReplyTo"]
	if value == nil {
		return nil, nil
	}
	// BUG(port): the spec allows an object or a link as "inReplyTo". The original returns
	// it, and fails later at startswith (a 500).
	inReplyTo, ok := value.(string)
	if !ok {
		return nil, fmt.Errorf("read the inReplyTo of the object: %v is not a string", value)
	}
	return &inReplyTo, nil
}

// IsLocalReply implements BaseObject.IsLocalReply.
func (o ObjectData) IsLocalReply() (bool, error) {
	inReplyTo, err := o.InReplyTo()
	if err != nil {
		return false, fmt.Errorf("read the inReplyTo for a local reply: %w", err)
	}
	if inReplyTo == nil || *inReplyTo == "" {
		return false, nil
	}

	if !strings.HasPrefix(*inReplyTo, config.ID) {
		return false, nil
	}
	// Hide votes from Question. A vote is a Note that replies to the Question, with the
	// answer as its name and no content (send_vote in boxes.py).
	//
	// BUG(port): the test of the content is weaker than the test of the vote handler, which
	// reads the name. See migration/post-parity/poll-votes.md.
	content, err := o.Content()
	if err != nil {
		return false, fmt.Errorf("read the content of a local reply: %w", err)
	}
	return content != nil, nil
}

// IsInReplyToFromInbox implements BaseObject.IsInReplyToFromInbox.
func (o ObjectData) IsInReplyToFromInbox() (bool, error) {
	inReplyTo, err := o.InReplyTo()
	if err != nil {
		return false, fmt.Errorf("read the inReplyTo for a reply to a remote object: %w", err)
	}
	if inReplyTo == nil || *inReplyTo == "" {
		return false, nil
	}

	return !strings.HasPrefix(*inReplyTo, LocalActor.APID()), nil
}

// HasLDSignature implements BaseObject.HasLDSignature.
func (o ObjectData) HasLDSignature() bool {
	return RawObject(o).Truthy("signature")
}

// IsPollEnded implements BaseObject.IsPollEnded.
func (o ObjectData) IsPollEnded() (bool, error) {
	endTime, err := o.PollEndTime()
	if err != nil {
		return false, fmt.Errorf("read the end time to test if the poll ended: %w", err)
	}
	if endTime == nil {
		return false, nil
	}
	return datetime.Now().After(*endTime), nil
}

// PollItems implements BaseObject.PollItems.
func (o ObjectData) PollItems() ([]RawObject, error) {
	rawItems, err := o.rawPollItems()
	if err != nil {
		return nil, fmt.Errorf("read the raw poll items for the poll items: %w", err)
	}
	if rawItems == nil {
		return nil, nil
	}
	items := []RawObject{}
	for _, rawItem := range rawItems {
		// BUG(port): the spec allows a link as an item of "oneOf" and "anyOf", and a link
		// can be an IRI string. The original fails when it reads such an item.
		item, ok := asObject(rawItem)
		if !ok {
			return nil, fmt.Errorf("read the poll items of the object: item %v is not an object", rawItem)
		}
		items = append(items, item)
	}
	return items, nil
}

// rawPollItems returns the "oneOf" of the object, or its "anyOf" when the "oneOf" is
// empty or missing. It returns nil when there is no list.
func (o ObjectData) rawPollItems() ([]any, error) {
	key := "oneOf"
	if !RawObject(o).Truthy("oneOf") {
		key = "anyOf"
	}
	value := o[key]
	if value == nil {
		return nil, nil
	}
	rawItems, ok := value.([]any)
	if !ok {
		return nil, fmt.Errorf("read the poll items of the object: %s %v is not a list", key, value)
	}
	return rawItems, nil
}

// PollEndTime implements BaseObject.PollEndTime.
func (o ObjectData) PollEndTime() (*time.Time, error) {
	// Some polls may not have an end time
	if !RawObject(o).Truthy("endTime") {
		return nil, nil
	}
	endTime, ok := o["endTime"].(string)
	if !ok {
		return nil, fmt.Errorf("read the end time of the object: %v is not a string", o["endTime"])
	}
	t, err := datetime.ParseIsoformat(endTime)
	if err != nil {
		return nil, fmt.Errorf("parse the end time of the object: %w", err)
	}
	return &t, nil
}

// PollVotersCount implements BaseObject.PollVotersCount.
func (o ObjectData) PollVotersCount() (*int, error) {
	rawItems, err := o.rawPollItems()
	if err != nil {
		return nil, fmt.Errorf("read the raw poll items for the voters count: %w", err)
	}
	if len(rawItems) == 0 {
		return nil, nil
	}
	// Only Mastodon set this attribute
	if RawObject(o).Truthy("votersCount") {
		votersCount, ok := o["votersCount"].(float64)
		if !ok || votersCount != math.Trunc(votersCount) {
			return nil, fmt.Errorf("read the voters count of the object: %v is not an integer", o["votersCount"])
		}
		count := int(votersCount)
		return &count, nil
	}

	items, err := o.PollItems()
	if err != nil {
		return nil, fmt.Errorf("read the poll items for the voters count: %w", err)
	}
	votersCount := 0
	for _, item := range items {
		rawReplies, ok := item["replies"]
		if !ok {
			continue
		}
		replies, ok := asObject(rawReplies)
		if !ok {
			return nil, fmt.Errorf("read the voters count of the object: replies %v is not an object", rawReplies)
		}
		rawTotalItems, ok := replies["totalItems"]
		if !ok {
			continue
		}
		totalItems, ok := rawTotalItems.(float64)
		if !ok || totalItems != math.Trunc(totalItems) {
			return nil, fmt.Errorf("read the voters count of the object: totalItems %v is not an integer", rawTotalItems)
		}
		votersCount += int(totalItems)
	}

	return &votersCount, nil
}

// IsOneOfPoll implements BaseObject.IsOneOfPoll.
func (o ObjectData) IsOneOfPoll() bool {
	return RawObject(o).Truthy("oneOf")
}

// Attachment is an attachment of an object, as the templates use it. The JSON names are
// the aliases of the original.
type Attachment struct {
	// Type is the type of the attachment, for example "Image", "Video" or "Link".
	Type string `json:"type"`
	// MediaType is the media type of the file, or nil when the attachment has none.
	MediaType *string `json:"mediaType"`
	// Name is the name of the attachment, often its alternative text, or nil when it has
	// none.
	Name *string `json:"name"`
	// URL is the URL of the file, or the href of a link.
	URL string `json:"url"`

	// ProxiedURL and ResizedURL are for the templates, and only for media. ProxiedURL is
	// the URL of the file through the media proxy. ResizedURL is the same URL for an
	// image 740 pixels wide.
	ProxiedURL *string `json:"proxiedUrl"`
	ResizedURL *string `json:"resizedUrl"`

	// Width and Height are the size of the image in pixels.
	Width  *int `json:"width"`
	Height *int `json:"height"`
}

// PORT STATUS: confidence=medium todos=0
