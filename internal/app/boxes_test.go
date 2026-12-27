// Tests of app/boxes.py, translated in boxes.go.
//
// NewOutgoingActivity is not translated yet, so no test here queues a delivery. The send
// functions are tested only up to their errors, or where the activity has no recipient.
//
// These tests adapt tests of the original: TestSaveToInboxCreateOfADeletedObject
// (test_inbox__create_already_deleted_object), TestSaveToInboxFromABlockedActor
// (test_inbox__actor_is_blocked), TestSaveToInboxBlock (test_inbox__block_activity),
// TestSaveToInboxFollow (test_inbox_incoming_follow_request__manually_approves_followers),
// TestSaveToInboxAnswerToFollow (test_inbox_accept_follow_request),
// TestSaveToInboxDeleteOfAnActor (test_inbox__incoming_delete_for_known_actor),
// TestSaveToInboxFromAGoneActor (test_inbox__incoming_delete_for_unknown_actor),
// TestSendDeleteUpdatesTheRepliesCount (test_send_delete__reverts_side_effects, without
// the follower) and TestSendCreate (the test_send_create_activity tests, without
// followers).

package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"path"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"

	"github.com/nevkontakte/microblog.go/internal/config"
	"github.com/nevkontakte/microblog.go/internal/database"
	"github.com/nevkontakte/microblog.go/internal/database/testdb"
	"github.com/nevkontakte/microblog.go/internal/testserver"
)

const (
	localHandle    = "@me@me.example"
	localFollowers = mediaBaseURL + "/followers"
	bobID          = "https://remote.test/users/bob"
	remoteNoteID   = "https://remote.test/notes/1"
	remoteThreadID = "https://remote.test/contexts/1"
	localThreadID  = mediaBaseURL + "/contexts/1"
	localNoteID    = mediaBaseURL + "/o/aaaa"
)

// boxesTime is the publication time of the saved objects of the tests.
var boxesTime = time.Date(2024, time.June, 1, 12, 0, 0, 0, time.UTC)

// setInstance sets the configuration and the local actor of an instance at mediaBaseURL.
func setInstance(t testing.TB) {
	t.Helper()
	oldID, oldBaseURL, oldCfg, oldActor := config.ID, config.BaseURL, config.Cfg, LocalActor
	t.Cleanup(func() {
		config.ID, config.BaseURL, config.Cfg, LocalActor = oldID, oldBaseURL, oldCfg, oldActor
	})
	config.ID, config.BaseURL, config.Cfg = mediaBaseURL, mediaBaseURL, &config.Config{}
	LocalActor = remoteActor(t, RawObject{
		"id": mediaBaseURL, "type": "Person", "followers": localFollowers,
	}, localHandle)
}

// openBoxes sets up an instance with an empty database that has one actor, the remote
// actor, which is fresh enough that no test fetches it again.
func openBoxes(t testing.TB) (*database.Session, *Actor) {
	t.Helper()
	setInstance(t)
	testdb.Open(t)
	s := newTestSession(t)
	alice := savedActor(t, remoteActorObject(nil), 0)
	insertAndCommit(t, s, alice)
	return s, alice
}

// saveBob saves a second remote actor.
func saveBob(t testing.TB, s *database.Session) *Actor {
	t.Helper()
	bob := savedActor(t, remoteActorObject(RawObject{"id": bobID, "inbox": bobID + "/inbox"}), 0)
	insertAndCommit(t, s, bob)
	return bob
}

// noteObject returns a public Note of actorID in the thread apContext, with the changes: a
// nil value removes its key.
func noteObject(id, actorID, apContext string, changes RawObject) RawObject {
	object := RawObject{
		"id":           id,
		"type":         "Note",
		"attributedTo": actorID,
		"context":      apContext,
		"content":      "<p>Hello</p>",
		"published":    "2024-06-01T12:00:00Z",
		"to":           []any{ASPublic},
		"cc":           []any{},
	}
	maps.Copy(object, changes)
	maps.DeleteFunc(object, func(_ string, value any) bool { return value == nil })
	return object
}

// activity returns an activity of the remote actor about object.
func activity(apType, name string, object any) RawObject {
	return RawObject{
		"@context": ASCtx,
		"id":       "https://remote.test/activities/" + name,
		"type":     apType,
		"actor":    remoteActorID,
		"object":   object,
	}
}

// optionalField returns the string under key of object, or nil.
func optionalField(object RawObject, key string) *string {
	if value, ok := object[key].(string); ok {
		return &value
	}
	return nil
}

// inboxRow returns a new public inbox row of object, which actor sent.
func inboxRow(actor *Actor, object RawObject) *InboxObject {
	apID, _ := object["id"].(string)
	apType, _ := object["type"].(string)
	return &InboxObject{
		ActorID:                  actor.ID,
		Server:                   "remote.test",
		APActorIDColumn:          actor.APID(),
		APTypeColumn:             apType,
		APIDColumn:               apID,
		APContextColumn:          optionalField(object, "context"),
		APPublishedAtColumn:      boxesTime,
		ObjectData:               ObjectData(object),
		ActivityObjectAPIDColumn: optionalField(object, "object"),
		VisibilityColumn:         VisibilityPublic,
		Conversation:             optionalField(object, "context"),
	}
}

// outboxRow returns a new public outbox row of object. The last part of its ID is the
// public ID.
func outboxRow(object RawObject) *OutboxObject {
	apID, _ := object["id"].(string)
	apType, _ := object["type"].(string)
	return &OutboxObject{
		PublicID:                 path.Base(apID),
		APTypeColumn:             apType,
		APIDColumn:               apID,
		APContextColumn:          optionalField(object, "context"),
		ObjectData:               ObjectData(object),
		ActivityObjectAPIDColumn: optionalField(object, "object"),
		APPublishedAtColumn:      boxesTime,
		VisibilityColumn:         VisibilityPublic,
		Conversation:             optionalField(object, "context"),
	}
}

// saveLocalNote saves the note localNoteID of the local actor.
func saveLocalNote(t testing.TB, s *database.Session) *OutboxObject {
	t.Helper()
	row := outboxRow(noteObject(localNoteID, mediaBaseURL, localThreadID, nil))
	insertAndCommit(t, s, row)
	return row
}

// saveRemoteNote saves the note remoteNoteID of actor.
func saveRemoteNote(t testing.TB, s *database.Session, actor *Actor) *InboxObject {
	t.Helper()
	row := inboxRow(actor, noteObject(remoteNoteID, actor.APID(), remoteThreadID, nil))
	insertAndCommit(t, s, row)
	return row
}

// saveFollowing makes the local actor follow actor, and returns the Follow.
func saveFollowing(t testing.TB, s *database.Session, actor *Actor) *OutboxObject {
	t.Helper()
	follow := outboxRow(RawObject{
		"id": mediaBaseURL + "/o/follow", "type": "Follow", "object": actor.APID(),
	})
	follow.RelatesToActorID = &actor.ID
	insertAndCommit(t, s, follow)
	insertAndCommit(t, s, &Following{
		ActorID: actor.ID, OutboxObjectID: follow.ID, APActorID: actor.APID(),
	})
	return follow
}

// saveFollower makes actor a follower, and returns its Follow.
func saveFollower(t testing.TB, s *database.Session, actor *Actor) *InboxObject {
	t.Helper()
	follow := inboxRow(actor, RawObject{
		"id": actor.APID() + "/follow", "type": "Follow", "object": mediaBaseURL,
	})
	insertAndCommit(t, s, follow)
	insertAndCommit(t, s, &Follower{
		ActorID: actor.ID, InboxObjectID: follow.ID, APActorID: actor.APID(),
	})
	return follow
}

// deliver calls SaveToInbox with raw, sent by its own actor.
func deliver(t testing.TB, s *database.Session, raw RawObject) {
	t.Helper()
	if err := SaveToInbox(context.Background(), s, raw, remoteActorID); err != nil {
		t.Fatalf("want: SaveToInbox(%v) returns no error; got: %v", raw, err)
	}
}

// storedInbox returns the inbox object apID, or nil.
func storedInbox(t testing.TB, s *database.Session, apID string) *InboxObject {
	t.Helper()
	object, err := GetInboxObjectByAPID(context.Background(), s, apID)
	if err != nil {
		t.Fatalf("want: GetInboxObjectByAPID(%q) returns no error; got: %v", apID, err)
	}
	return object
}

// storedOutbox returns the outbox object apID, which must be saved.
func storedOutbox(t testing.TB, s *database.Session, apID string) *OutboxObject {
	t.Helper()
	object, err := GetOutboxObjectByAPID(context.Background(), s, apID)
	if err != nil {
		t.Fatalf("want: GetOutboxObjectByAPID(%q) returns no error; got: %v", apID, err)
	}
	if object == nil {
		t.Fatalf("want: GetOutboxObjectByAPID(%q) returns an object; got: nil", apID)
	}
	return object
}

// committed returns the first column of each row that query reads outside a session, so it
// sees only committed rows. NULL is "NULL". args are the values of the parameters of query.
func committed(t testing.TB, query string, args ...any) []string {
	t.Helper()
	rows, err := database.DB.QueryContext(context.Background(), query, args...)
	if err != nil {
		t.Fatalf("want: DB.QueryContext(%q) returns no error; got: %v", query, err)
	}
	defer rows.Close()
	values := []string{}
	for rows.Next() {
		var value sql.NullString
		if err := rows.Scan(&value); err != nil {
			t.Fatalf("want: Rows.Scan() of %q returns no error; got: %v", query, err)
		}
		if !value.Valid {
			value.String = "NULL"
		}
		values = append(values, value.String)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("want: Rows.Err() of %q returns nil; got: %v", query, err)
	}
	return values
}

const (
	notificationsQuery = "SELECT notification_type FROM notifications ORDER BY id"
	inboxIDsQuery      = "SELECT ap_id FROM inbox ORDER BY id"
)

// checkCommitted compares the result of committed(query) with want.
func checkCommitted(t testing.TB, query string, want ...string) {
	t.Helper()
	if diff := cmp.Diff(want, committed(t, query), cmpopts.EquateEmpty()); diff != "" {
		t.Errorf("committed(%q) returned diff (-want,+got):\n%s", query, diff)
	}
}

// checkCommittedWith is checkCommitted for a query with parameters. args are their values.
func checkCommittedWith(t testing.TB, query string, args []any, want ...string) {
	t.Helper()
	if diff := cmp.Diff(want, committed(t, query, args...), cmpopts.EquateEmpty()); diff != "" {
		t.Errorf("committed(%q, %v) returned diff (-want,+got):\n%s", query, args, diff)
	}
}

// jsonBody returns object as a response of a testserver.
func jsonBody(t testing.TB, object RawObject) testserver.Response {
	t.Helper()
	body, err := json.Marshal(object)
	if err != nil {
		t.Fatalf("want: json.Marshal(%v) returns no error; got: %v", object, err)
	}
	return testserver.Response{Body: string(body)}
}

func TestIsNotificationEnabled(t *testing.T) {
	setInstance(t)
	config.Cfg.DisabledNotifications = []string{"like", "pending_incoming_follower"}
	tests := []struct {
		notificationType NotificationType
		want             bool
	}{
		{NotificationTypeLike, false},
		{NotificationTypeAnnounce, true},
		// It cannot be disabled.
		{NotificationTypePendingIncomingFollower, true},
	}
	for _, tt := range tests {
		t.Run(string(tt.notificationType), func(t *testing.T) {
			if got := IsNotificationEnabled(tt.notificationType); got != tt.want {
				t.Errorf("want: IsNotificationEnabled(%q) returns %v; got: %v",
					tt.notificationType, tt.want, got)
			}
		})
	}
}

func TestAllocateOutboxID(t *testing.T) {
	// A random UUID of version 4, without hyphens.
	format := regexp.MustCompile(`^[0-9a-f]{12}4[0-9a-f]{3}[89ab][0-9a-f]{15}$`)
	first, second := AllocateOutboxID(), AllocateOutboxID()
	if !format.MatchString(first) {
		t.Errorf("want: AllocateOutboxID() matches %v; got: %q", format, first)
	}
	if first == second {
		t.Errorf("want: AllocateOutboxID() returns a new ID each time; got: %q twice", first)
	}
}

func TestPyISOFormatZ(t *testing.T) {
	tests := []struct {
		name string
		in   time.Time
		want string
	}{
		{"no microseconds", boxesTime.Add(999 * time.Nanosecond), "2024-06-01T12:00:00Z"},
		{"microseconds", boxesTime.Add(1500 * time.Microsecond), "2024-06-01T12:00:00.001500Z"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := pyISOFormatZ(tt.in); got != tt.want {
				t.Errorf("want: pyISOFormatZ(%v) returns %q; got: %q", tt.in, tt.want, got)
			}
		})
	}
}

func TestSaveOutboxObject(t *testing.T) {
	s, alice := openBoxes(t)
	raw := noteObject(localNoteID, mediaBaseURL, localThreadID, RawObject{
		"inReplyTo": remoteNoteID, "to": []any{localFollowers},
	})
	opts := SaveOutboxObjectOptions{
		RelatesToActorID: &alice.ID,
		Source:           new("Hello"),
		Conversation:     new(remoteThreadID),
		Slug:             new("hello"),
		IsTransient:      true,
	}

	got, err := SaveOutboxObject(context.Background(), s, "aaaa", raw, opts)
	if err != nil {
		t.Fatalf("want: SaveOutboxObject(%v) returns no error; got: %v", raw, err)
	}

	want := &OutboxObject{
		IsHiddenFromHomepage: true,
		PublicID:             "aaaa",
		Slug:                 opts.Slug,
		APTypeColumn:         "Note",
		APIDColumn:           localNoteID,
		APContextColumn:      new(localThreadID),
		ObjectData:           ObjectData(raw),
		Source:               opts.Source,
		VisibilityColumn:     VisibilityFollowersOnly,
		Conversation:         opts.Conversation,
		IsTransient:          true,
		RelatesToActorID:     &alice.ID,
	}
	ignored := cmpopts.IgnoreFields(OutboxObject{},
		"ID", "CreatedAt", "UpdatedAt", "APPublishedAtColumn")
	if diff := cmp.Diff(want, got, ignored, cmpopts.EquateEmpty()); diff != "" {
		t.Errorf("SaveOutboxObject(%v) returned diff (-want,+got):\n%s", raw, diff)
	}
	if got.ID == 0 {
		t.Errorf("want: SaveOutboxObject(%v) sets the ID; got: 0", raw)
	}
	// It does not commit.
	checkCommitted(t, "SELECT ap_id FROM outbox")
}

func TestOutboxObjectLookupLoadsRelations(t *testing.T) {
	s, alice := openBoxes(t)
	remoteNote := saveRemoteNote(t, s, alice)
	localNote := saveLocalNote(t, s)
	upload := &Upload{ContentType: "image/png", ContentHash: "abc"}
	insertAndCommit(t, s, upload)
	insertAndCommit(t, s, &OutboxObjectAttachment{
		Filename: "cat.png", OutboxObjectID: localNote.ID, UploadID: upload.ID,
	})
	like := outboxRow(RawObject{"id": mediaBaseURL + "/o/like", "type": "Like"})
	like.RelatesToInboxObjectID = &remoteNote.ID
	insertAndCommit(t, s, like)
	undo := outboxRow(RawObject{"id": mediaBaseURL + "/o/undo", "type": "Undo"})
	undo.RelatesToOutboxObjectID = &localNote.ID
	insertAndCommit(t, s, undo)

	related := storedOutbox(t, s, like.APIDColumn).RelatesToInboxObject
	if related == nil || related.ActorRelation == nil || related.ActorRelation.ID != alice.ID {
		t.Errorf("want: GetOutboxObjectByAPID(%q) loads the inbox object and its actor; got: %+v",
			like.APIDColumn, related)
	}
	undone := storedOutbox(t, s, undo.APIDColumn).RelatesToOutboxObject
	if undone == nil || len(undone.OutboxObjectAttachments) != 1 ||
		undone.OutboxObjectAttachments[0].Upload.ContentHash != "abc" {
		t.Errorf("want: GetOutboxObjectByAPID(%q) loads the outbox object with its upload; got: %+v",
			undo.APIDColumn, undone)
	}
}

func TestGetInboxObjectByAPIDLoadsRelations(t *testing.T) {
	s, alice := openBoxes(t)
	remoteNote := saveRemoteNote(t, s, alice)
	localNote := saveLocalNote(t, s)
	like := inboxRow(alice, activity("Like", "like", localNoteID))
	like.RelatesToOutboxObjectID = &localNote.ID
	insertAndCommit(t, s, like)
	announce := inboxRow(alice, activity("Announce", "announce", remoteNoteID))
	announce.RelatesToInboxObjectID = &remoteNote.ID
	insertAndCommit(t, s, announce)

	got := storedInbox(t, s, like.APIDColumn)
	if got.ActorRelation == nil || got.ActorRelation.ID != alice.ID ||
		got.RelatesToOutboxObject == nil || got.RelatesToOutboxObject.ID != localNote.ID {
		t.Errorf("want: GetInboxObjectByAPID(%q) loads the actor and the outbox object; got: %+v",
			like.APIDColumn, got)
	}
	got = storedInbox(t, s, announce.APIDColumn)
	if got.RelatesToInboxObject == nil || got.RelatesToInboxObject.ID != remoteNote.ID {
		t.Errorf("want: GetInboxObjectByAPID(%q) loads the inbox object; got: %+v",
			announce.APIDColumn, got)
	}
}

func TestGetAnyboxObjectByAPID(t *testing.T) {
	s, alice := openBoxes(t)
	saveRemoteNote(t, s, alice)
	saveLocalNote(t, s)
	tests := []struct {
		name       string
		apID       string
		wantFound  bool
		wantOutbox bool
	}{
		{"local", localNoteID, true, true},
		{"remote", remoteNoteID, true, false},
		{"unknown local", mediaBaseURL + "/o/none", false, false},
		{"unknown remote", "https://remote.test/notes/none", false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := GetAnyboxObjectByAPID(context.Background(), s, tt.apID)
			if err != nil {
				t.Fatalf("want: GetAnyboxObjectByAPID(%q) returns no error; got: %v", tt.apID, err)
			}
			if !tt.wantFound {
				// A nil pointer in the interface is not equal to nil.
				if got != nil {
					t.Errorf("want: GetAnyboxObjectByAPID(%q) returns nil; got: %#v", tt.apID, got)
				}
				return
			}
			if got == nil || got.IsFromOutbox() != tt.wantOutbox {
				t.Errorf("want: GetAnyboxObjectByAPID(%q) returns an object with IsFromOutbox() %v; got: %#v",
					tt.apID, tt.wantOutbox, got)
			}
		})
	}
}

func TestGetInboxDeleteForActivityObjectAPID(t *testing.T) {
	s, alice := openBoxes(t)
	insertAndCommit(t, s, inboxRow(alice, activity("Like", "like", remoteNoteID)))
	ctx := context.Background()

	got, err := GetInboxDeleteForActivityObjectAPID(ctx, s, remoteNoteID)
	if err != nil || got != nil {
		t.Errorf("want: GetInboxDeleteForActivityObjectAPID(%q) returns nil, nil without a Delete; got: %v, %v",
			remoteNoteID, got, err)
	}

	insertAndCommit(t, s, inboxRow(alice, activity("Delete", "delete1", remoteNoteID)))
	got, err = GetInboxDeleteForActivityObjectAPID(ctx, s, remoteNoteID)
	if err != nil {
		t.Fatalf("want: GetInboxDeleteForActivityObjectAPID(%q) returns no error; got: %v", remoteNoteID, err)
	}
	if got == nil || got.APTypeColumn != "Delete" || got.ActorRelation == nil {
		t.Errorf("want: GetInboxDeleteForActivityObjectAPID(%q) returns the Delete with its actor; got: %+v",
			remoteNoteID, got)
	}

	insertAndCommit(t, s, inboxRow(alice, activity("Delete", "delete2", remoteNoteID)))
	if _, err = GetInboxDeleteForActivityObjectAPID(ctx, s, remoteNoteID); err == nil {
		t.Errorf("want: GetInboxDeleteForActivityObjectAPID(%q) returns an error for two Deletes; got: nil",
			remoteNoteID)
	}
}

func TestGetOutboxObjectBySlugAndShortID(t *testing.T) {
	s, _ := openBoxes(t)
	for _, article := range []struct {
		publicID, slug string
		deleted        bool
	}{
		{"abc1", "one", false},
		{"abc2", "two", false},
		{"abd2", "two", false},
		{"abc3", "gone", true},
	} {
		row := outboxRow(RawObject{"id": mediaBaseURL + "/o/" + article.publicID, "type": "Article"})
		row.Slug, row.IsDeleted = &article.slug, article.deleted
		insertAndCommit(t, s, row)
	}
	tests := []struct {
		name          string
		slug, shortID string
		wantPublicID  string
		wantErr       bool
	}{
		{"prefix of the public ID", "one", "abc", "abc1", false},
		{"deleted", "gone", "abc", "", false},
		{"ambiguous", "two", "ab", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := GetOutboxObjectBySlugAndShortID(context.Background(), s, tt.slug, tt.shortID)
			if (err != nil) != tt.wantErr {
				t.Fatalf("want: GetOutboxObjectBySlugAndShortID(%q, %q) returns an error: %v; got: %v",
					tt.slug, tt.shortID, tt.wantErr, err)
			}
			gotPublicID := ""
			if got != nil {
				gotPublicID = got.PublicID
			}
			if gotPublicID != tt.wantPublicID {
				t.Errorf("want: GetOutboxObjectBySlugAndShortID(%q, %q) returns the object %q; got: %q",
					tt.slug, tt.shortID, tt.wantPublicID, gotPublicID)
			}
		})
	}
}

func TestGetNotificationByID(t *testing.T) {
	s, alice := openBoxes(t)
	note := saveRemoteNote(t, s, alice)
	mention := &Notification{
		NotificationType: new(NotificationTypeMention), InboxObjectID: &note.ID,
	}
	insertAndCommit(t, s, mention)

	got, err := GetNotificationByID(context.Background(), s, mention.ID)
	if err != nil {
		t.Fatalf("want: GetNotificationByID(%d) returns no error; got: %v", mention.ID, err)
	}
	if got == nil || got.InboxObject == nil || got.InboxObject.ActorRelation == nil ||
		got.InboxObject.ActorRelation.ID != alice.ID {
		t.Errorf("want: GetNotificationByID(%d) loads the inbox object and its actor; got: %+v",
			mention.ID, got)
	}
}

func TestGetWebmentionByID(t *testing.T) {
	s, _ := openBoxes(t)
	note := saveLocalNote(t, s)
	row := &Webmention{Source: webmentionSource, Target: localNoteID, OutboxObjectID: note.ID}
	insertAndCommit(t, s, row)

	got, err := GetWebmentionByID(context.Background(), s, row.ID)
	if err != nil {
		t.Fatalf("want: GetWebmentionByID(%d) returns no error; got: %v", row.ID, err)
	}
	if got == nil || got.OutboxObject == nil || got.OutboxObject.ID != note.ID {
		t.Errorf("want: GetWebmentionByID(%d) loads the outbox object; got: %+v", row.ID, got)
	}
}

func TestOutboxCounts(t *testing.T) {
	s, alice := openBoxes(t)
	note := saveLocalNote(t, s)

	// Each count gets live and deleted rows, and Webmentions of its type.
	insertInbox := func(object RawObject, deleted bool) {
		row := inboxRow(alice, object)
		row.RelatesToOutboxObjectID, row.IsDeleted = &note.ID, deleted
		insertAndCommit(t, s, row)
	}
	reply := func(name string) RawObject {
		return noteObject("https://remote.test/notes/"+name, remoteActorID, localThreadID,
			RawObject{"inReplyTo": localNoteID})
	}
	insertInbox(reply("r1"), false)
	insertInbox(reply("r2"), true)
	insertAndCommit(t, s, outboxRow(noteObject(mediaBaseURL+"/o/r3", mediaBaseURL, localThreadID,
		RawObject{"inReplyTo": localNoteID})))
	insertInbox(activity("Like", "l1", localNoteID), false)
	insertInbox(activity("Like", "l2", localNoteID), true)
	insertInbox(activity("Announce", "a1", localNoteID), false)
	insertInbox(activity("Announce", "a2", localNoteID), false)
	insertInbox(activity("Announce", "a3", localNoteID), true)
	for i, mention := range []struct {
		kind    WebmentionType
		deleted bool
	}{
		{WebmentionTypeReply, false},
		{WebmentionTypeReply, true},
		{WebmentionTypeLike, false},
		{WebmentionTypeLike, false},
		{WebmentionTypeRepost, false},
		{WebmentionTypeRepost, false},
	} {
		insertAndCommit(t, s, &Webmention{
			Source: webmentionSource + strings.Repeat("x", i), Target: localNoteID,
			OutboxObjectID: note.ID, WebmentionType: &mention.kind, IsDeleted: mention.deleted,
		})
	}

	tests := []struct {
		name  string
		count func(context.Context, *database.Session, *OutboxObject) (int64, error)
		want  int64
	}{
		{"GetOutboxRepliesCount", GetOutboxRepliesCount, 3},
		{"GetOutboxLikesCount", GetOutboxLikesCount, 3},
		{"GetOutboxAnnouncesCount", GetOutboxAnnouncesCount, 4},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.count(context.Background(), s, note)
			if err != nil {
				t.Fatalf("want: %s() returns no error; got: %v", tt.name, err)
			}
			if got != tt.want {
				t.Errorf("want: %s() returns %d; got: %d", tt.name, tt.want, got)
			}
		})
	}
}

func TestPublicOutboxObjectsCount(t *testing.T) {
	s, _ := openBoxes(t)
	saveLocalNote(t, s)
	unlisted := outboxRow(RawObject{"id": mediaBaseURL + "/o/unlisted", "type": "Note"})
	unlisted.VisibilityColumn = VisibilityUnlisted
	insertAndCommit(t, s, unlisted)
	deleted := outboxRow(RawObject{"id": mediaBaseURL + "/o/deleted", "type": "Note"})
	deleted.IsDeleted = true
	insertAndCommit(t, s, deleted)

	got, err := PublicOutboxObjectsCount(context.Background(), s)
	if err != nil {
		t.Fatalf("want: PublicOutboxObjectsCount() returns no error; got: %v", err)
	}
	if got != 1 {
		t.Errorf("want: PublicOutboxObjectsCount() returns 1; got: %d", got)
	}
}

func TestComputeAllKnownRecipients(t *testing.T) {
	s, _ := openBoxes(t)
	const sharedInbox = "https://remote.test/inbox"
	for _, name := range []string{"bob", "carol", "gone"} {
		object := remoteActorObject(RawObject{
			"id":        "https://remote.test/users/" + name,
			"endpoints": map[string]any{"sharedInbox": sharedInbox},
		})
		if name == "gone" {
			object["endpoints"] = map[string]any{"sharedInbox": "https://gone.test/inbox"}
		}
		actor := savedActor(t, object, 0)
		actor.IsDeleted = name == "gone"
		insertAndCommit(t, s, actor)
	}

	got, err := ComputeAllKnownRecipients(context.Background(), s)
	if err != nil {
		t.Fatalf("want: ComputeAllKnownRecipients() returns no error; got: %v", err)
	}
	want := map[string]struct{}{sharedInbox: {}, remoteActorID + "/inbox": {}}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("ComputeAllKnownRecipients() returned diff (-want,+got):\n%s", diff)
	}
}

func TestComputeRecipients(t *testing.T) {
	s, alice := openBoxes(t)
	setHTTPSig(t)
	saveFollower(t, s, saveBob(t, s))
	const daveID = "http://remote.test/users/dave"
	testserver.NewProxy(t, map[string]testserver.Response{
		"remote.test/users/dave": jsonBody(t, remoteActorObject(RawObject{
			"id": daveID, "preferredUsername": "dave", "inbox": daveID + "/inbox",
		})),
		"remote.test/list": jsonBody(t, RawObject{
			"type": "Collection",
			"items": []any{remoteActorObject(RawObject{
				"id": "http://remote.test/users/erin", "inbox": "http://remote.test/users/erin/inbox",
			})},
		}),
	})
	object := RawObject{
		"to":  []any{ASPublic, mediaBaseURL},
		"cc":  localFollowers,
		"bto": []any{alice.APID()},
		"bcc": []any{daveID, "http://remote.test/list"},
	}

	got, err := computeRecipients(context.Background(), s, object)
	if err != nil {
		t.Fatalf("want: computeRecipients(%v) returns no error; got: %v", object, err)
	}

	want := map[string]struct{}{
		bobID + "/inbox":                      {},
		remoteActorID + "/inbox":              {},
		daveID + "/inbox":                     {},
		"http://remote.test/users/erin/inbox": {},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("computeRecipients(%v) returned diff (-want,+got):\n%s", object, diff)
	}
	saved, err := FetchActor(context.Background(), s, daveID, false)
	if err != nil || saved == nil {
		t.Errorf("want: computeRecipients() saves the fetched actor %s; got: %v", daveID, err)
	}
}

func TestFetchActorCollectionRefusesOtherLocalCollections(t *testing.T) {
	s, _ := openBoxes(t)
	url := mediaBaseURL + "/following"
	if got, err := FetchActorCollection(context.Background(), s, url); err == nil {
		t.Errorf("want: FetchActorCollection(%q) returns an error; got: %v", url, got)
	}
}

func TestFetchConversationRoot(t *testing.T) {
	const (
		id      = "https://remote.test/notes/reply"
		parent  = "http://remote.test/notes/parent"
		ownRoot = "microblogpub:root:" + id
	)
	tests := []struct {
		name      string
		apContext string
		inReplyTo any
		routes    func(t testing.TB) map[string]testserver.Response
		want      string
		wantErr   bool
	}{
		{name: "own context", apContext: "own", inReplyTo: parent, want: "own"},
		{name: "not a reply", want: ownRoot},
		{name: "context of a saved parent", inReplyTo: localNoteID, want: localThreadID},
		{
			name: "context of a fetched parent", inReplyTo: parent, want: remoteThreadID,
			routes: func(t testing.TB) map[string]testserver.Response {
				return map[string]testserver.Response{
					"remote.test/notes/parent": jsonBody(t, noteObject(parent, remoteActorID, remoteThreadID, nil)),
				}
			},
		},
		{name: "parent that cannot be fetched", inReplyTo: parent, want: ownRoot},
		// The limit of the depth ends the recursion.
		{name: "reply to itself", inReplyTo: id, want: ownRoot},
		{
			name: "transport error", inReplyTo: parent, wantErr: true,
			routes: func(testing.TB) map[string]testserver.Response {
				return map[string]testserver.Response{
					"remote.test/notes/parent": {Status: testserver.StatusAbort},
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, alice := openBoxes(t)
			setHTTPSig(t)
			var routes map[string]testserver.Response
			if tt.routes != nil {
				routes = tt.routes(t)
			}
			testserver.NewProxy(t, routes)
			saveLocalNote(t, s)
			object := noteObject(id, remoteActorID, tt.apContext, RawObject{"inReplyTo": tt.inReplyTo})
			if tt.apContext == "" {
				delete(object, "context")
			}
			row := inboxRow(alice, object)
			insertAndCommit(t, s, row)

			got, err := FetchConversationRoot(context.Background(), s, row, false, 0)
			if (err != nil) != tt.wantErr {
				t.Fatalf("want: FetchConversationRoot(%v) returns an error: %v; got: %v",
					object, tt.wantErr, err)
			}
			if got != tt.want {
				t.Errorf("want: FetchConversationRoot(%v) returns %q; got: %q", object, tt.want, got)
			}
		})
	}
}

// treeShape is the part of a ReplyTreeNode that the tests compare.
type treeShape struct {
	ID                  string
	IsRequested, IsRoot bool
	Children            []treeShape
}

func shapeOf(t testing.TB, node *ReplyTreeNode) treeShape {
	t.Helper()
	apID, err := node.APObject.APID()
	if err != nil {
		t.Fatalf("want: APID() of a tree node returns no error; got: %v", err)
	}
	shape := treeShape{ID: apID, IsRequested: node.IsRequested, IsRoot: node.IsRoot}
	for _, child := range node.Children {
		shape.Children = append(shape.Children, shapeOf(t, child))
	}
	return shape
}

func TestGetRepliesTree(t *testing.T) {
	s, alice := openBoxes(t)
	const (
		early   = "https://remote.test/notes/early"
		late    = "https://remote.test/notes/late"
		private = "https://remote.test/notes/private"
		local   = mediaBaseURL + "/o/local"
	)
	saveLocalNote(t, s)
	insertReply := func(id, parent string, age int, change func(*InboxObject)) {
		row := inboxRow(alice, noteObject(id, remoteActorID, localThreadID, RawObject{"inReplyTo": parent}))
		row.APPublishedAtColumn = boxesTime.Add(time.Duration(age) * time.Minute)
		if change != nil {
			change(row)
		}
		insertAndCommit(t, s, row)
	}
	insertReply(late, localNoteID, 2, nil)
	insertReply(early, localNoteID, 1, func(o *InboxObject) { o.VisibilityColumn = VisibilityUnlisted })
	insertReply(private, localNoteID, 3, func(o *InboxObject) { o.VisibilityColumn = VisibilityFollowersOnly })
	insertReply("https://remote.test/notes/deleted", localNoteID, 4, func(o *InboxObject) { o.IsDeleted = true })
	insertReply("https://remote.test/activities/like", localNoteID, 5,
		func(o *InboxObject) { o.APTypeColumn = "Like" })
	localReply := outboxRow(noteObject(local, mediaBaseURL, localThreadID, RawObject{"inReplyTo": late}))
	insertAndCommit(t, s, localReply)

	public := []treeShape{{ID: early}, {ID: late, IsRequested: true, Children: []treeShape{{ID: local}}}}
	tests := []struct {
		name    string
		isAdmin bool
		want    treeShape
	}{
		{"visitor", false, treeShape{ID: localNoteID, IsRoot: true, Children: public}},
		{"admin", true, treeShape{
			ID: localNoteID, IsRoot: true,
			Children: append(append([]treeShape{}, public...), treeShape{ID: private}),
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := GetRepliesTree(context.Background(), s, storedInbox(t, s, late), tt.isAdmin)
			if err != nil {
				t.Fatalf("want: GetRepliesTree(%q) returns no error; got: %v", late, err)
			}
			if diff := cmp.Diff(tt.want, shapeOf(t, got)); diff != "" {
				t.Errorf("GetRepliesTree(%q, %v) returned diff (-want,+got):\n%s", late, tt.isAdmin, diff)
			}
		})
	}
}

func TestGetRepliesTreeShapes(t *testing.T) {
	const (
		a = "https://remote.test/notes/a"
		b = "https://remote.test/notes/b"
	)
	// note is a saved note a or b, published age minutes after boxesTime.
	type note struct {
		id        string
		inReplyTo any
		age       int
	}
	tests := []struct {
		name string
		// notes are saved. The first one is the requested object.
		notes          []note
		noConversation bool
		visibility     VisibilityEnum
		want           treeShape
		wantErr        string
	}{
		{
			name:  "no conversation",
			notes: []note{{a, b, 0}, {b, nil, 0}}, noConversation: true,
			want: treeShape{ID: a, IsRoot: true, IsRequested: true},
		},
		{
			name:  "no object without inReplyTo",
			notes: []note{{a, b, 1}, {b, "https://remote.test/notes/unknown", 0}},
			want: treeShape{ID: b, IsRoot: true, Children: []treeShape{
				{ID: a, IsRequested: true},
			}},
		},
		{name: "two roots", notes: []note{{a, nil, 0}, {b, nil, 0}}, wantErr: "Invalid replies tree"},
		{name: "reply cycle", notes: []note{{a, b, 0}, {b, a, 1}}, wantErr: "cycle"},
		{
			name: "no visible object", notes: []note{{a, nil, 0}}, visibility: VisibilityDirect,
			wantErr: "no object in the replies tree",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, alice := openBoxes(t)
			for _, n := range tt.notes {
				row := inboxRow(alice, noteObject(n.id, remoteActorID, remoteThreadID,
					RawObject{"inReplyTo": n.inReplyTo}))
				row.APPublishedAtColumn = boxesTime.Add(time.Duration(n.age) * time.Minute)
				if tt.noConversation {
					row.Conversation = nil
				}
				if tt.visibility != "" {
					row.VisibilityColumn = tt.visibility
				}
				insertAndCommit(t, s, row)
			}
			requested := storedInbox(t, s, tt.notes[0].id)

			got, err := GetRepliesTree(context.Background(), s, requested, false)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Errorf("want: GetRepliesTree() returns an error with %q; got: %v", tt.wantErr, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("want: GetRepliesTree() returns no error; got: %v", err)
			}
			if diff := cmp.Diff(tt.want, shapeOf(t, got)); diff != "" {
				t.Errorf("GetRepliesTree() returned diff (-want,+got):\n%s", diff)
			}
		})
	}
}

func TestRevertSideEffectForDeletedObject(t *testing.T) {
	tests := []struct {
		name string
		// object is the deleted object of the inbox.
		object RawObject
		// wantLocal is "replies,likes,shares" of the local note, which starts at 5,5,5.
		wantLocal string
		// wantRemote is the replies count of the remote note, which starts at 5.
		wantRemote string
	}{
		{
			name: "reply to a local object",
			object: noteObject("https://remote.test/notes/2", remoteActorID, localThreadID,
				RawObject{"inReplyTo": localNoteID}),
			wantLocal: "0,5,5", wantRemote: "5",
		},
		{
			name: "reply to a remote object",
			object: noteObject("https://remote.test/notes/2", remoteActorID, remoteThreadID,
				RawObject{"inReplyTo": remoteNoteID}),
			wantLocal: "5,5,5", wantRemote: "0",
		},
		{name: "like", object: activity("Like", "like", localNoteID), wantLocal: "5,0,5", wantRemote: "5"},
		{name: "announce", object: activity("Announce", "announce", localNoteID), wantLocal: "5,5,0", wantRemote: "5"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, alice := openBoxes(t)
			local := outboxRow(noteObject(localNoteID, mediaBaseURL, localThreadID, nil))
			local.RepliesCount, local.LikesCount, local.AnnouncesCount = 5, 5, 5
			insertAndCommit(t, s, local)
			remote := inboxRow(alice, noteObject(remoteNoteID, remoteActorID, remoteThreadID, nil))
			remote.RepliesCount = 5
			insertAndCommit(t, s, remote)
			deleted := inboxRow(alice, tt.object)
			deleted.RelatesToOutboxObjectID = &local.ID
			insertAndCommit(t, s, deleted)
			insertAndCommit(t, s, &Notification{InboxObjectID: &deleted.ID})
			about := outboxRow(RawObject{
				"id": mediaBaseURL + "/o/about", "type": "Like", "object": deleted.APIDColumn,
			})
			insertAndCommit(t, s, about)
			ctx := context.Background()

			if err := RevertSideEffectForDeletedObject(ctx, s, nil, deleted, nil); err != nil {
				t.Fatalf("want: RevertSideEffectForDeletedObject(%v) returns no error; got: %v", tt.object, err)
			}
			if err := s.Commit(ctx); err != nil {
				t.Fatalf("want: Session.Commit() returns no error; got: %v", err)
			}

			checkCommitted(t, `SELECT replies_count || ',' || likes_count || ',' || announces_count
				FROM outbox WHERE public_id = 'aaaa'`, tt.wantLocal)
			checkCommittedWith(t, "SELECT replies_count FROM inbox WHERE ap_id = ?", []any{remoteNoteID}, tt.wantRemote)
			checkCommitted(t, "SELECT count(*) FROM notifications", "0")
			checkCommitted(t, "SELECT is_deleted FROM outbox WHERE public_id = 'about'", "1")
		})
	}
}

func TestSaveToInboxLike(t *testing.T) {
	s, _ := openBoxes(t)
	saveLocalNote(t, s)
	like := activity("Like", "like", localNoteID)

	deliver(t, s, like)
	// A duplicate changes nothing.
	deliver(t, s, like)

	checkCommitted(t, inboxIDsQuery, "https://remote.test/activities/like")
	checkCommitted(t, "SELECT likes_count FROM outbox", "1")
	checkCommitted(t, notificationsQuery, string(NotificationTypeLike))
}

func TestSaveToInboxAnnounceOfALocalObject(t *testing.T) {
	s, _ := openBoxes(t)
	saveLocalNote(t, s)

	deliver(t, s, activity("Announce", "announce", localNoteID))

	checkCommitted(t, "SELECT announces_count FROM outbox", "1")
	checkCommitted(t, notificationsQuery, string(NotificationTypeAnnounce))
}

func TestSaveToInboxStoresNothing(t *testing.T) {
	const unknown = mediaBaseURL + "/o/unknown"
	tests := []struct {
		name string
		raw  RawObject
	}{
		{"like of an unknown object", activity("Like", "1", unknown)},
		{"reaction to an unknown object", activity("EmojiReact", "1", unknown)},
		{"view", activity("View", "1", unknown)},
		{"follow of another actor", activity("Follow", "1", bobID)},
		{"block of another actor", activity("Block", "1", bobID)},
		{"create of a cache file", activity("Create", "1", map[string]any{"type": "CacheFile", "id": "https://remote.test/cache/1"})},
		{"transient activity", RawObject{"type": "Add", "actor": remoteActorID}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, _ := openBoxes(t)

			deliver(t, s, tt.raw)

			checkCommitted(t, inboxIDsQuery)
			checkCommitted(t, notificationsQuery)
		})
	}
}

func TestSaveToInboxFromABlockedServer(t *testing.T) {
	s, _ := openBoxes(t)
	saveLocalNote(t, s)
	old := config.BlockedServers
	t.Cleanup(func() { config.BlockedServers = old })
	config.BlockedServers = map[string]struct{}{"remote.test": {}}

	deliver(t, s, activity("Like", "like", localNoteID))

	checkCommitted(t, inboxIDsQuery)
}

func TestSaveToInboxFromABlockedActor(t *testing.T) {
	s, alice := openBoxes(t)
	saveLocalNote(t, s)
	block := inboxRow(alice, activity("Block", "block", mediaBaseURL))
	insertAndCommit(t, s, block)
	alice.IsBlocked = true
	if err := s.Update(context.Background(), alice, "is_blocked"); err != nil {
		t.Fatalf("want: Session.Update() of the actor returns no error; got: %v", err)
	}
	if err := s.Commit(context.Background()); err != nil {
		t.Fatalf("want: Session.Commit() returns no error; got: %v", err)
	}

	deliver(t, s, activity("Like", "like", localNoteID))
	checkCommitted(t, inboxIDsQuery, block.APIDColumn)

	// An Undo is the one activity that a blocked actor can send.
	deliver(t, s, activity("Undo", "undo", block.APIDColumn))
	checkCommitted(t, inboxIDsQuery, block.APIDColumn, "https://remote.test/activities/undo")
	checkCommitted(t, notificationsQuery, string(NotificationTypeUnblocked))
}

func TestSaveToInboxFromAGoneActor(t *testing.T) {
	setInstance(t)
	testdb.Open(t)
	setHTTPSig(t)
	testserver.NewProxy(t, nil)
	s := newTestSession(t)
	raw := activity("Delete", "delete", remoteActorHTTPID)
	raw["actor"] = remoteActorHTTPID

	if err := SaveToInbox(context.Background(), s, raw, remoteActorHTTPID); err != nil {
		t.Fatalf("want: SaveToInbox(%v) returns no error; got: %v", raw, err)
	}

	checkCommitted(t, inboxIDsQuery)
	checkCommitted(t, "SELECT ap_id FROM actor")
}

func TestSaveToInboxForwarded(t *testing.T) {
	const id = "http://remote.test/activities/flag"
	fetched := RawObject{"id": id, "type": "Flag", "actor": remoteActorID, "summary": "fetched"}
	tests := []struct {
		name string
		// response is the object at id, or nil when there is none.
		response   RawObject
		wantStored []string
		wantErr    string
	}{
		{name: "stores the fetched activity", response: fetched, wantStored: []string{"fetched"}},
		{name: "another object at the ID", response: RawObject{"id": remoteActorID}},
		{name: "not fetchable", wantErr: "Invalid LD sig"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, _ := openBoxes(t)
			saveBob(t, s)
			setHTTPSig(t)
			routes := map[string]testserver.Response{}
			if tt.response != nil {
				routes["remote.test/activities/flag"] = jsonBody(t, tt.response)
			}
			testserver.NewProxy(t, routes)
			raw := RawObject{"id": id, "type": "Flag", "actor": remoteActorID, "summary": "forwarded"}

			err := SaveToInbox(context.Background(), s, raw, bobID)

			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Errorf("want: SaveToInbox(%v) returns an error with %q; got: %v", raw, tt.wantErr, err)
				}
			} else if err != nil {
				t.Fatalf("want: SaveToInbox(%v) returns no error; got: %v", raw, err)
			}
			checkCommitted(t, "SELECT json_extract(ap_object, '$.summary') FROM inbox", tt.wantStored...)
		})
	}
}

func TestSaveToInboxFollow(t *testing.T) {
	s, _ := openBoxes(t)
	old := config.ManuallyApprovesFollowers
	t.Cleanup(func() { config.ManuallyApprovesFollowers = old })
	config.ManuallyApprovesFollowers = true

	deliver(t, s, activity("Follow", "follow", mediaBaseURL))

	checkCommitted(t, inboxIDsQuery, "https://remote.test/activities/follow")
	checkCommitted(t, notificationsQuery, string(NotificationTypePendingIncomingFollower))
	checkCommitted(t, "SELECT ap_actor_id FROM follower")
}

func TestSaveToInboxBlock(t *testing.T) {
	s, _ := openBoxes(t)

	deliver(t, s, activity("Block", "block", mediaBaseURL))

	checkCommitted(t, inboxIDsQuery, "https://remote.test/activities/block")
	checkCommitted(t, notificationsQuery, string(NotificationTypeBlocked))
}

func TestSaveToInboxUndo(t *testing.T) {
	const activityID = "https://remote.test/activities/first"
	tests := []struct {
		name string
		// first is the activity to undo.
		first RawObject
		// wantCounts is "likes,shares" of the local note after the Undo.
		wantCounts        string
		wantNotifications []string
	}{
		{
			// BUG(port): the recount leaves out the undone Like and then subtracts one.
			name: "like", first: activity("Like", "first", localNoteID), wantCounts: "-1,0",
			wantNotifications: []string{"LIKE", "UNDO_LIKE"},
		},
		{
			name: "announce", first: activity("Announce", "first", localNoteID), wantCounts: "0,0",
			wantNotifications: []string{"ANNOUNCE", "UNDO_ANNOUNCE"},
		},
		{
			name: "block", first: activity("Block", "first", mediaBaseURL), wantCounts: "0,0",
			wantNotifications: []string{"BLOCKED", "UNBLOCKED"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, _ := openBoxes(t)
			saveLocalNote(t, s)
			deliver(t, s, tt.first)

			deliver(t, s, activity("Undo", "undo", activityID))

			checkCommittedWith(t, "SELECT is_deleted FROM inbox WHERE ap_id = ?", []any{activityID}, "1")
			checkCommitted(t, "SELECT likes_count || ',' || announces_count FROM outbox", tt.wantCounts)
			checkCommitted(t, notificationsQuery, tt.wantNotifications...)
		})
	}
}

func TestSaveToInboxUndoFollow(t *testing.T) {
	s, alice := openBoxes(t)
	follow := saveFollower(t, s, alice)

	deliver(t, s, activity("Undo", "undo", follow.APIDColumn))

	checkCommitted(t, "SELECT ap_actor_id FROM follower")
	checkCommitted(t, notificationsQuery, string(NotificationTypeUnfollow))
}

func TestSaveToInboxUndoOfAnotherActor(t *testing.T) {
	s, _ := openBoxes(t)
	follow := saveFollower(t, s, saveBob(t, s))

	deliver(t, s, activity("Undo", "undo", follow.APIDColumn))

	checkCommitted(t, "SELECT ap_actor_id FROM follower", bobID)
	checkCommitted(t, "SELECT is_deleted FROM inbox WHERE ap_type = 'Follow'", "0")
}

func TestSaveToInboxDeleteOfAnObject(t *testing.T) {
	tests := []struct {
		name        string
		byAuthor    bool
		wantDeleted string
	}{
		{"by its actor", true, "1"},
		{"by another actor", false, "0"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, author := openBoxes(t)
			if !tt.byAuthor {
				author = saveBob(t, s)
			}
			saveRemoteNote(t, s, author)

			deliver(t, s, activity("Delete", "delete", remoteNoteID))

			checkCommitted(t, "SELECT is_deleted FROM inbox WHERE ap_type = 'Note'", tt.wantDeleted)
		})
	}
}

func TestSaveToInboxDeleteOfAnActor(t *testing.T) {
	s, alice := openBoxes(t)
	saveFollower(t, s, alice)
	saveFollowing(t, s, alice)
	saveRemoteNote(t, s, alice)

	deliver(t, s, activity("Delete", "delete", remoteActorID))

	checkCommitted(t, "SELECT is_deleted FROM actor", "1")
	checkCommitted(t, "SELECT ap_actor_id FROM follower")
	checkCommitted(t, "SELECT ap_actor_id FROM following")
	checkCommitted(t, "SELECT is_deleted FROM outbox WHERE ap_type = 'Follow'", "1")
	checkCommitted(t, "SELECT DISTINCT is_deleted FROM inbox", "1")
}

func TestSaveToInboxCreate(t *testing.T) {
	const reply = "https://remote.test/notes/reply"
	tests := []struct {
		name       string
		changes    RawObject
		isFollowed bool
		// wantNote is "hidden from the stream,conversation" of the saved note.
		wantNote          string
		wantLocalReplies  string
		wantRemoteReplies string
		wantNotifications []string
	}{
		{
			name: "reply to a local object that mentions the local actor",
			changes: RawObject{
				"inReplyTo": localNoteID, "context": localThreadID,
				"tag": []any{map[string]any{"type": "Mention", "href": mediaBaseURL, "name": localHandle}},
			},
			wantNote: "0," + localThreadID, wantLocalReplies: "1", wantRemoteReplies: "0",
			wantNotifications: []string{"MENTION"},
		},
		{
			name: "reply to a remote object", changes: RawObject{"inReplyTo": remoteNoteID}, isFollowed: true,
			wantNote: "1," + remoteThreadID, wantLocalReplies: "0", wantRemoteReplies: "1",
		},
		{
			name: "post of a followed actor", isFollowed: true,
			wantNote: "0," + remoteThreadID, wantLocalReplies: "0", wantRemoteReplies: "0",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, alice := openBoxes(t)
			saveLocalNote(t, s)
			saveRemoteNote(t, s, alice)
			if tt.isFollowed {
				saveFollowing(t, s, alice)
			}
			note := noteObject(reply, remoteActorID, remoteThreadID, tt.changes)

			deliver(t, s, activity("Create", "create", map[string]any(note)))

			checkCommittedWith(t, `SELECT is_hidden_from_stream || ',' || conversation FROM inbox
				WHERE ap_id = ?`, []any{reply}, tt.wantNote)
			checkCommitted(t, "SELECT replies_count FROM outbox WHERE public_id = 'aaaa'", tt.wantLocalReplies)
			checkCommittedWith(t, "SELECT replies_count FROM inbox WHERE ap_id = ?", []any{remoteNoteID},
				tt.wantRemoteReplies)
			checkCommitted(t, notificationsQuery, tt.wantNotifications...)
			// The Create is linked to the note.
			checkCommitted(t, `SELECT n.ap_id FROM inbox c JOIN inbox n ON n.id = c.relates_to_inbox_object_id
				WHERE c.ap_type = 'Create'`, reply)
		})
	}
}

func TestSaveToInboxCreateOfADeletedObject(t *testing.T) {
	tests := []struct {
		name           string
		deletedByActor bool
		wantDeleted    string
	}{
		{"deleted by its actor", true, "1"},
		{"deleted by another actor", false, "0"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, deleter := openBoxes(t)
			if !tt.deletedByActor {
				deleter = saveBob(t, s)
			}
			insertAndCommit(t, s, inboxRow(deleter, activity("Delete", "delete", remoteNoteID)))
			note := noteObject(remoteNoteID, remoteActorID, remoteThreadID, nil)

			deliver(t, s, activity("Create", "create", map[string]any(note)))

			checkCommitted(t, "SELECT is_deleted FROM inbox WHERE ap_type = 'Create'", tt.wantDeleted)
			checkCommitted(t, "SELECT ap_id FROM inbox WHERE ap_type = 'Note'")
		})
	}
}

func TestSaveToInboxCreateForAnotherActor(t *testing.T) {
	s, _ := openBoxes(t)
	note := noteObject(remoteNoteID, bobID, remoteThreadID, nil)
	create := activity("Create", "create", map[string]any(note))

	err := SaveToInbox(context.Background(), s, create, remoteActorID)

	if err == nil || !strings.Contains(err.Error(), "does not match activity") {
		t.Errorf("want: SaveToInbox(%v) returns an actor mismatch error; got: %v", create, err)
	}
}

func TestSaveToInboxPollAnswer(t *testing.T) {
	const questionID = mediaBaseURL + "/o/aaaa"
	tests := []struct {
		name    string
		answer  string
		endTime string
		// wantPoll is "voters,votes for yes" of the question.
		wantPoll    string
		wantAnswers []string
	}{
		{"valid answer", "yes", "2999-01-01T00:00:00Z", "1,1", []string{"yes"}},
		{"unknown answer", "maybe", "2999-01-01T00:00:00Z", "0,0", nil},
		{"ended poll", "yes", "2000-01-01T00:00:00Z", "0,0", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, _ := openBoxes(t)
			option := func(name string) any {
				return map[string]any{
					"type": "Note", "name": name,
					"replies": map[string]any{"type": "Collection", "totalItems": 0},
				}
			}
			insertAndCommit(t, s, outboxRow(noteObject(questionID, mediaBaseURL, localThreadID, RawObject{
				"type": "Question", "oneOf": []any{option("yes"), option("no")}, "votersCount": 0,
				"endTime": tt.endTime, "cc": []any{localFollowers},
			})))
			vote := noteObject(remoteNoteID, remoteActorID, localThreadID, RawObject{
				"inReplyTo": questionID, "name": tt.answer, "content": nil,
				"to": []any{mediaBaseURL},
			})

			deliver(t, s, activity("Create", "create", map[string]any(vote)))

			checkCommitted(t, `SELECT json_extract(ap_object, '$.votersCount') || ',' ||
				json_extract(ap_object, '$.oneOf[0].replies.totalItems') FROM outbox`, tt.wantPoll)
			checkCommitted(t, "SELECT name FROM poll_answer", tt.wantAnswers...)
			checkCommitted(t, "SELECT count(*) FROM inbox WHERE is_transient", map[bool]string{
				true: "1", false: "0",
			}[len(tt.wantAnswers) > 0])
			// A vote is not a reply.
			checkCommitted(t, "SELECT replies_count FROM outbox", "0")
		})
	}
}

func TestSaveToInboxRead(t *testing.T) {
	s, _ := openBoxes(t)
	setHTTPSig(t)
	const noteURL = "http://remote.test/notes/2"
	testserver.NewProxy(t, map[string]testserver.Response{
		"remote.test/notes/2": jsonBody(t, noteObject(noteURL, remoteActorID, remoteThreadID, nil)),
	})

	deliver(t, s, activity("Read", "read1", noteURL))
	// The second Read of the note saves only the activity.
	deliver(t, s, activity("Read", "read2", noteURL))

	checkCommitted(t, inboxIDsQuery,
		"https://remote.test/activities/read1", noteURL, "https://remote.test/activities/read2")
}

func TestSaveToInboxUpdateOfANote(t *testing.T) {
	tests := []struct {
		name     string
		byAuthor bool
		want     string
	}{
		{"by its actor", true, "<p>Edited</p>"},
		{"by another actor", false, "<p>Hello</p>"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, author := openBoxes(t)
			if !tt.byAuthor {
				author = saveBob(t, s)
			}
			saveRemoteNote(t, s, author)
			note := noteObject(remoteNoteID, author.APID(), remoteThreadID,
				RawObject{"content": "<p>Edited</p>"})

			deliver(t, s, activity("Update", "update", map[string]any(note)))

			checkCommitted(t, "SELECT json_extract(ap_object, '$.content') FROM inbox WHERE ap_type = 'Note'",
				tt.want)
		})
	}
}

func TestSaveToInboxUpdateOfAnActor(t *testing.T) {
	tests := []struct {
		name     string
		changes  RawObject
		wantName string
		wantErr  bool
	}{
		{"of the sender", RawObject{"name": "Alice B"}, "Alice B", false},
		{"of another actor", RawObject{"id": bobID, "name": "Mallory"}, "Alice", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, _ := openBoxes(t)
			testserver.NewProxy(t, remoteActorRoutes(t, remoteActorObject(nil)))
			update := activity("Update", "update", map[string]any(remoteActorObject(tt.changes)))

			err := SaveToInbox(context.Background(), s, update, remoteActorID)

			if (err != nil) != tt.wantErr {
				t.Fatalf("want: SaveToInbox(%v) returns an error: %v; got: %v", update, tt.wantErr, err)
			}
			checkCommitted(t, "SELECT json_extract(ap_actor, '$.name') FROM actor", tt.wantName)
		})
	}
}

func TestSaveToInboxActorPayload(t *testing.T) {
	tests := []struct {
		name     string
		sender   string
		wantName string
	}{
		{"from the actor", remoteActorID, "Alice B"},
		{"from another actor", bobID, "Alice"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, _ := openBoxes(t)
			testserver.NewProxy(t, remoteActorRoutes(t, remoteActorObject(nil)))
			payload := remoteActorObject(RawObject{"name": "Alice B"})

			if err := SaveToInbox(context.Background(), s, payload, tt.sender); err != nil {
				t.Fatalf("want: SaveToInbox(%v, %q) returns no error; got: %v", payload, tt.sender, err)
			}

			checkCommitted(t, "SELECT json_extract(ap_actor, '$.name') FROM actor", tt.wantName)
		})
	}
}

// These are the Moves that change nothing. A Move that changes the following collection
// queues deliveries.
func TestSaveToInboxMoveThatIsIgnored(t *testing.T) {
	tests := []struct {
		name        string
		object      string
		target      any
		alsoKnownAs any
	}{
		{"object is not the actor", bobID, bobID, []any{remoteActorID}},
		{"no target", remoteActorID, nil, []any{remoteActorID}},
		{"no alias", remoteActorID, bobID, nil},
		{"actor is not followed", remoteActorID, bobID, []any{remoteActorID}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, _ := openBoxes(t)
			insertAndCommit(t, s, savedActor(t,
				remoteActorObject(RawObject{"id": bobID, "alsoKnownAs": tt.alsoKnownAs}), 0))
			move := activity("Move", "move", tt.object)
			if tt.target != nil {
				move["target"] = tt.target
			}

			deliver(t, s, move)

			checkCommitted(t, inboxIDsQuery, "https://remote.test/activities/move")
			checkCommitted(t, notificationsQuery)
			checkCommitted(t, "SELECT ap_id FROM outbox")
		})
	}
}

func TestSaveToInboxAnswerToFollow(t *testing.T) {
	tests := []struct {
		apType string
		// isFollowing tells whether the actor is followed before the answer.
		isFollowing      bool
		wantFollowing    []string
		wantNotification NotificationType
	}{
		{"Accept", false, []string{remoteActorID}, NotificationTypeFollowRequestAccepted},
		{"Reject", true, nil, NotificationTypeFollowRequestRejected},
	}
	for _, tt := range tests {
		t.Run(tt.apType, func(t *testing.T) {
			s, alice := openBoxes(t)
			// The outbox of the actor cannot be fetched after an Accept. This is only logged.
			setHTTPSig(t)
			testserver.NewProxy(t, nil)
			var follow *OutboxObject
			if tt.isFollowing {
				follow = saveFollowing(t, s, alice)
			} else {
				follow = outboxRow(RawObject{
					"id": mediaBaseURL + "/o/follow", "type": "Follow", "object": remoteActorID,
				})
				insertAndCommit(t, s, follow)
			}

			deliver(t, s, activity(tt.apType, "answer", follow.APIDColumn))

			checkCommitted(t, "SELECT ap_actor_id FROM following", tt.wantFollowing...)
			checkCommitted(t, notificationsQuery, string(tt.wantNotification))
		})
	}
}

func TestSaveToInboxAnnounceOfASavedObject(t *testing.T) {
	tests := []struct {
		name       string
		isFollowed bool
		// noteAge is the time since the publication of the shared note.
		noteAge time.Duration
		// isNoteShown tells whether the stream shows the note itself.
		isNoteShown bool
		// hasRecentShare tells whether the stream already shows a recent share of the note.
		hasRecentShare bool
		wantHidden     string
	}{
		{name: "from a followed actor", isFollowed: true, noteAge: 2 * time.Hour, isNoteShown: true, wantHidden: "0"},
		{name: "from another actor", noteAge: 2 * time.Hour, wantHidden: "1"},
		{name: "of a recent post", isFollowed: true, isNoteShown: true, wantHidden: "1"},
		{name: "of a recent post that is hidden", isFollowed: true, wantHidden: "0"},
		{name: "after another share", isFollowed: true, noteAge: 2 * time.Hour, hasRecentShare: true, wantHidden: "1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, alice := openBoxes(t)
			if tt.isFollowed {
				saveFollowing(t, s, alice)
			}
			note := inboxRow(alice, noteObject(remoteNoteID, remoteActorID, remoteThreadID, nil))
			note.APPublishedAtColumn = time.Now().UTC().Add(-tt.noteAge)
			note.IsHiddenFromStream = !tt.isNoteShown
			insertAndCommit(t, s, note)
			if tt.hasRecentShare {
				share := inboxRow(alice, activity("Announce", "earlier", remoteNoteID))
				share.RelatesToInboxObjectID = &note.ID
				share.APPublishedAtColumn = time.Now().UTC()
				insertAndCommit(t, s, share)
			}

			deliver(t, s, activity("Announce", "announce", remoteNoteID))

			checkCommitted(t, `SELECT is_hidden_from_stream FROM inbox
				WHERE ap_id = 'https://remote.test/activities/announce'`, tt.wantHidden)
		})
	}
}

func TestSaveToInboxAnnounceOfAnUnknownObject(t *testing.T) {
	const noteURL = "http://remote.test/notes/2"
	tests := []struct {
		name         string
		hidesShares  bool
		isBlocked    bool
		wantNote     []string
		wantAnnounce string
	}{
		{name: "shown", wantNote: []string{"1"}, wantAnnounce: "0"},
		{name: "shares of the actor are hidden", hidesShares: true, wantNote: []string{"1"}, wantAnnounce: "1"},
		{name: "blocked author", isBlocked: true, wantAnnounce: "1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, alice := openBoxes(t)
			saveFollowing(t, s, alice)
			author := saveBob(t, s)
			author.IsBlocked = tt.isBlocked
			alice.AreAnnouncesHiddenFromStream = tt.hidesShares
			ctx := context.Background()
			if err := s.Update(ctx, author, "is_blocked"); err != nil {
				t.Fatalf("want: Session.Update() of the author returns no error; got: %v", err)
			}
			if err := s.Update(ctx, alice, "are_announces_hidden_from_stream"); err != nil {
				t.Fatalf("want: Session.Update() of the actor returns no error; got: %v", err)
			}
			if err := s.Commit(ctx); err != nil {
				t.Fatalf("want: Session.Commit() returns no error; got: %v", err)
			}
			setHTTPSig(t)
			testserver.NewProxy(t, map[string]testserver.Response{
				"remote.test/notes/2": jsonBody(t, noteObject(noteURL, bobID, remoteThreadID, nil)),
			})

			deliver(t, s, activity("Announce", "announce", noteURL))

			checkCommitted(t, "SELECT is_hidden_from_stream FROM inbox WHERE ap_type = 'Note'", tt.wantNote...)
			checkCommitted(t, "SELECT is_hidden_from_stream FROM inbox WHERE ap_type = 'Announce'",
				tt.wantAnnounce)
		})
	}
}

func TestPrefetchActorOutbox(t *testing.T) {
	s, alice := openBoxes(t)
	setHTTPSig(t)
	const outboxURL = "http://remote.test/users/alice/outbox"
	alice.ActorObject["outbox"] = outboxURL

	routes := map[string]testserver.Response{}
	items := []any{}
	// addItem adds an activity to the outbox.
	addItem := func(name, apType string, object any) {
		id := "http://remote.test/activities/" + name
		raw := activity(apType, name, object)
		raw["id"] = id
		routes["remote.test/activities/"+name] = jsonBody(t, raw)
		items = append(items, id)
	}
	addItem("like", "Like", remoteNoteID)
	// The first note is a reply. The sixth is after the limit of 5.
	for _, name := range []string{"1", "2", "3", "4", "5", "6"} {
		changes := RawObject{}
		if name == "1" {
			changes["inReplyTo"] = remoteNoteID
		}
		note := noteObject("https://remote.test/notes/p"+name, remoteActorID, remoteThreadID, changes)
		addItem(name, "Create", map[string]any(note))
	}
	routes["remote.test/users/alice/outbox"] = jsonBody(t, RawObject{
		"type": "OrderedCollection", "orderedItems": items,
	})
	testserver.NewProxy(t, routes)
	ctx := context.Background()

	if err := prefetchActorOutbox(ctx, s, alice); err != nil {
		t.Fatalf("want: prefetchActorOutbox() returns no error; got: %v", err)
	}
	if err := s.Commit(ctx); err != nil {
		t.Fatalf("want: Session.Commit() returns no error; got: %v", err)
	}

	checkCommitted(t, "SELECT substr(ap_id, -2) || ',' || is_hidden_from_stream FROM inbox ORDER BY id",
		"p1,1", "p2,0", "p3,0", "p4,0", "p5,0")
}

func TestSendCreate(t *testing.T) {
	tests := []struct {
		name       string
		apType     string
		source     string
		inReplyTo  *string
		opts       SendCreateOptions
		wantObject map[string]string
	}{
		{
			name: "note with a hashtag", apType: "Note", source: "Hello #Go",
			opts: SendCreateOptions{ContentWarning: new("cw")},
			wantObject: map[string]string{
				"$.summary": "cw", "$.tag[0].name": "#go", "$.to[0]": ASPublic, "$.cc[0]": localFollowers,
				"$.attachment[0].name": "A cat",
			},
		},
		{
			name: "reply", apType: "Note", source: "Hello", inReplyTo: new(localNoteID),
			wantObject: map[string]string{"$.inReplyTo": localNoteID, "$.context": localThreadID},
		},
		{
			name: "poll", apType: "Question", source: "Which?",
			opts: SendCreateOptions{
				PollType: new("anyOf"), PollAnswers: []string{"A", "B"}, PollDuration: 5 * time.Minute,
			},
			wantObject: map[string]string{
				"$.anyOf[1].name": "B", "$.anyOf[1].replies.totalItems": "0", "$.votersCount": "0",
			},
		},
		{
			name: "article", apType: "Article", source: "Text",
			opts:       SendCreateOptions{Name: new("Hello World")},
			wantObject: map[string]string{"$.name": "Hello World"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, _ := openBoxes(t)
			saveLocalNote(t, s)
			upload := &Upload{ContentType: "image/png", ContentHash: "abc"}
			insertAndCommit(t, s, upload)
			uploads := []UploadWithName{{Upload: upload, Filename: "cat.png", Alt: new("A cat")}}
			ctx := context.Background()

			publicID, got, err := SendCreate(ctx, s, tt.apType, tt.source, uploads, tt.inReplyTo,
				VisibilityPublic, tt.opts)
			if err != nil {
				t.Fatalf("want: SendCreate(%q, %q) returns no error; got: %v", tt.apType, tt.source, err)
			}

			stored := storedOutbox(t, s, OutboxObjectID(publicID))
			if stored.ID != got.ID || stored.Source == nil || *stored.Source != tt.source {
				t.Errorf("want: SendCreate() saves the object %d with its source %q; got: %+v",
					got.ID, tt.source, stored)
			}
			for jsonPath, want := range tt.wantObject {
				var value string
				err := database.DB.QueryRowContext(ctx,
					"SELECT json_extract(ap_object, ?) FROM outbox WHERE id = ?", jsonPath, got.ID).Scan(&value)
				if err != nil {
					t.Errorf("want: the object of SendCreate(%q) has %s; got: %v", tt.apType, jsonPath, err)
				} else if value != want {
					t.Errorf("want: the object of SendCreate(%q) has %s %q; got: %q",
						tt.apType, jsonPath, want, value)
				}
			}
			objectURL, err := got.URL()
			if err != nil {
				t.Fatalf("want: URL() of the new object returns no error; got: %v", err)
			}
			wantURL := OutboxObjectID(publicID)
			if tt.apType == "Article" {
				wantURL = mediaBaseURL + "/articles/" + publicID[:7] + "/hello-world"
			}
			if objectURL != wantURL {
				t.Errorf("want: SendCreate(%q) gives the URL %q; got: %q", tt.apType, wantURL, objectURL)
			}
			wantTags := []string{}
			if strings.Contains(tt.source, "#Go") {
				wantTags = []string{"go"}
			}
			checkCommitted(t, "SELECT tag FROM tagged_outbox_object", wantTags...)
			checkCommitted(t, "SELECT filename FROM outbox_object_attachment", "cat.png")
			wantReplies := "0"
			if tt.inReplyTo != nil {
				wantReplies = "1"
			}
			checkCommitted(t, "SELECT replies_count FROM outbox WHERE public_id = 'aaaa'", wantReplies)
		})
	}
}

func TestSendDeleteUpdatesTheRepliesCount(t *testing.T) {
	s, alice := openBoxes(t)
	note := inboxRow(alice, noteObject(remoteNoteID, remoteActorID, remoteThreadID, nil))
	note.RepliesCount = 5
	insertAndCommit(t, s, note)
	reply := func(name string) *OutboxObject {
		row := outboxRow(noteObject(mediaBaseURL+"/o/"+name, mediaBaseURL, remoteThreadID, RawObject{
			"inReplyTo": remoteNoteID, "cc": []any{localFollowers},
		}))
		insertAndCommit(t, s, row)
		return row
	}
	reply("kept")
	deleted := reply("deleted")

	if err := SendDelete(context.Background(), s, deleted.APIDColumn); err != nil {
		t.Fatalf("want: SendDelete(%q) returns no error; got: %v", deleted.APIDColumn, err)
	}

	checkCommitted(t, "SELECT replies_count FROM inbox", "1")
	checkCommitted(t, "SELECT is_deleted FROM outbox WHERE public_id = 'deleted'", "1")
	checkCommitted(t, "SELECT activity_object_ap_id FROM outbox WHERE ap_type = 'Delete'", deleted.APIDColumn)
}

func TestSendUpdate(t *testing.T) {
	s, _ := openBoxes(t)
	row := outboxRow(noteObject(localNoteID, mediaBaseURL, localThreadID,
		RawObject{"attachment": []any{}}))
	row.Source = new("first")
	insertAndCommit(t, s, row)
	ctx := context.Background()

	for _, source := range []string{"second", "third"} {
		publicID, err := SendUpdate(ctx, s, localNoteID, source)
		if err != nil {
			t.Fatalf("want: SendUpdate(%q) returns no error; got: %v", source, err)
		}
		if publicID != "aaaa" {
			t.Errorf("want: SendUpdate(%q) returns %q; got: %q", source, "aaaa", publicID)
		}
	}

	got := storedOutbox(t, s, localNoteID)
	if got.Source == nil || *got.Source != "third" {
		t.Errorf("want: SendUpdate() stores the last source %q; got: %v", "third", got.Source)
	}
	// BUG(port): the original does not store the revision of the second edit.
	if len(got.Revisions) != 1 || got.Revisions[0]["source"] != "first" {
		t.Errorf("want: SendUpdate() keeps only the revision of the first source; got: %v", got.Revisions)
	}
}

func TestSendVoteWithoutAnswers(t *testing.T) {
	s, alice := openBoxes(t)
	saveRemoteNote(t, s, alice)

	_, err := SendVote(context.Background(), s, remoteNoteID, []string{})

	// BUG(port): the empty list is committed before the error.
	if err == nil {
		t.Errorf("want: SendVote(%q, []) returns an error; got: nil", remoteNoteID)
	}
	checkCommitted(t, "SELECT voted_for_answers FROM inbox", "[]")
}

// sendErrorTest is a call to a send function that fails before it queues a delivery.
type sendErrorTest struct {
	name string
	call func(context.Context, *database.Session) error
	// wantErr is a part of the text of the error.
	wantErr string
}

// runSendErrorTests runs each test on a database with a local note, a remote note
// without a context, and two notifications: with the ID 1 and no object, and with the ID 2
// and the remote note.
func runSendErrorTests(t *testing.T, tests []sendErrorTest) {
	t.Helper()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, alice := openBoxes(t)
			saveLocalNote(t, s)
			note := inboxRow(alice, noteObject(remoteNoteID, remoteActorID, "", nil))
			note.APContextColumn = nil
			insertAndCommit(t, s, note)
			insertAndCommit(t, s, &Notification{})
			insertAndCommit(t, s, &Notification{InboxObjectID: &note.ID})

			err := tt.call(context.Background(), s)

			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("want: the call (%s) returns an error with %q; got: %v", tt.name, tt.wantErr, err)
			}
		})
	}
}

func TestSendInteractionErrors(t *testing.T) {
	const unknown = mediaBaseURL + "/o/unknown"
	tests := []sendErrorTest{
		{
			"unblock of an actor that is not blocked",
			func(ctx context.Context, s *database.Session) error { return SendUnblock(ctx, s, remoteActorID) },
			"No Block activity",
		},
		{
			"undo of an unknown activity",
			func(ctx context.Context, s *database.Session) error { return SendUndo(ctx, s, unknown) },
			"not found in the outbox",
		},
		{
			"undo of a note",
			func(ctx context.Context, s *database.Session) error { return SendUndo(ctx, s, localNoteID) },
			"Cannot build Undo for Note activity",
		},
		{
			"accept of an unknown notification",
			func(ctx context.Context, s *database.Session) error { return SendAccept(ctx, s, 99) },
			"not found",
		},
		{
			"reject of a notification without an object",
			func(ctx context.Context, s *database.Session) error { return SendReject(ctx, s, 1) },
			"no inbox object",
		},
		{
			"accept of a notification that is not a follow request",
			func(ctx context.Context, s *database.Session) error { return SendAccept(ctx, s, 2) },
			"Unexpected ap_type=True",
		},
	}
	runSendErrorTests(t, tests)
}

func TestSendPostErrors(t *testing.T) {
	const unknown = mediaBaseURL + "/o/unknown"
	create := func(apType string, inReplyTo *string, visibility VisibilityEnum, opts SendCreateOptions,
	) func(context.Context, *database.Session) error {
		return func(ctx context.Context, s *database.Session) error {
			_, _, err := SendCreate(ctx, s, apType, "Hello", nil, inReplyTo, visibility, opts)
			return err
		}
	}
	vote := func(inReplyTo string) func(context.Context, *database.Session) error {
		return func(ctx context.Context, s *database.Session) error {
			_, err := SendVote(ctx, s, inReplyTo, []string{"yes"})
			return err
		}
	}
	answers := []string{"A", "B"}
	tests := []sendErrorTest{
		{
			"delete of an unknown object",
			func(ctx context.Context, s *database.Session) error { return SendDelete(ctx, s, unknown) },
			"not found in the outbox",
		},
		{
			"reply to an unknown object",
			create("Note", new(unknown), VisibilityPublic, SendCreateOptions{}),
			"Invalid in reply to",
		},
		{"unknown visibility", create("Note", nil, "SECRET", SendCreateOptions{}), "Unhandled visibility"},
		{
			"poll with one answer",
			create("Question", nil, VisibilityPublic, SendCreateOptions{PollAnswers: []string{"A"}}),
			"at least 2",
		},
		{
			"poll without a type",
			create("Question", nil, VisibilityPublic, SendCreateOptions{PollAnswers: answers}),
			"poll_type",
		},
		{
			"poll without a duration",
			create("Question", nil, VisibilityPublic,
				SendCreateOptions{PollAnswers: answers, PollType: new("oneOf")}),
			"poll_duration_in_minutes",
		},
		{
			"article without a name",
			create("Article", nil, VisibilityPublic, SendCreateOptions{}),
			"must have a name",
		},
		{"vote in an unknown poll", vote(unknown), "Invalid in reply to"},
		{"vote in a poll without context", vote(remoteNoteID), "no context"},
	}
	runSendErrorTests(t, tests)
}

const (
	aliceInbox     = remoteActorID + "/inbox"
	sharedInboxURL = "https://remote.test/inbox"
	bobInbox       = bobID + "/inbox"

	// The proxy serves only http, so a note that a test fetches has an http ID.
	fetchedNoteID    = "http://remote.test/notes/fetched"
	fetchedNoteRoute = "remote.test/notes/fetched"

	notificationRowsQuery = `SELECT notifications.notification_type ||
		' actor=' || coalesce(actor.ap_id, '-') ||
		' outbox=' || coalesce(outbox.ap_type, '-') ||
		' inbox=' || coalesce(inbox.ap_id, '-')
		FROM notifications LEFT JOIN actor ON actor.id = notifications.actor_id
		LEFT JOIN outbox ON outbox.id = notifications.outbox_object_id
		LEFT JOIN inbox ON inbox.id = notifications.inbox_object_id
		ORDER BY notifications.id`
	followingQuery   = "SELECT ap_actor_id FROM following ORDER BY ap_actor_id"
	followersQuery   = "SELECT ap_actor_id FROM follower ORDER BY ap_actor_id"
	blockedQuery     = "SELECT ap_id FROM actor WHERE is_blocked IS 1 ORDER BY ap_id"
	outboxTypesQuery = "SELECT ap_type FROM outbox ORDER BY id"
)

// delivery is a row of the outgoing_activity table, with the activity that it delivers: an
// activity of the outbox, or a forwarded activity of the inbox. A field is "" where the
// row has no such value.
type delivery struct {
	Recipient string
	// Type and APID are of the outbox object. An empty APID in a wanted delivery matches
	// any ID, for a test that cannot know the random ID of a new activity.
	Type      string
	APID      string
	InboxAPID string

	WebmentionTarget string
}

// queuedDeliveries returns the committed outgoing activities, in the order of their
// creation.
func queuedDeliveries(t testing.TB) []delivery {
	t.Helper()
	const query = `SELECT d.recipient, ifnull(o.ap_type, ''), ifnull(o.ap_id, ''),
		ifnull(i.ap_id, ''), ifnull(d.webmention_target, '') FROM outgoing_activity d
		LEFT JOIN outbox o ON o.id = d.outbox_object_id
		LEFT JOIN inbox i ON i.id = d.inbox_object_id ORDER BY d.id`
	rows, err := database.DB.QueryContext(context.Background(), query)
	if err != nil {
		t.Fatalf("want: DB.QueryContext(%q) returns no error; got: %v", query, err)
	}
	defer rows.Close()
	deliveries := []delivery{}
	for rows.Next() {
		var d delivery
		err := rows.Scan(&d.Recipient, &d.Type, &d.APID, &d.InboxAPID, &d.WebmentionTarget)
		if err != nil {
			t.Fatalf("want: Rows.Scan() of %q returns no error; got: %v", query, err)
		}
		deliveries = append(deliveries, d)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("want: Rows.Err() of %q returns nil; got: %v", query, err)
	}
	return deliveries
}

// checkDeliveries compares the committed outgoing activities with want, in any order: the
// order of the original is the random order of a set.
func checkDeliveries(t testing.TB, want ...delivery) {
	t.Helper()
	less := func(a, b delivery) bool { return fmt.Sprint(a) < fmt.Sprint(b) }
	same := func(a, b delivery) bool {
		if a.APID == "" || b.APID == "" {
			a.APID, b.APID = "", ""
		}
		return a == b
	}
	diff := cmp.Diff(want, queuedDeliveries(t),
		cmpopts.EquateEmpty(), cmpopts.SortSlices(less), cmp.Comparer(same))
	if diff != "" {
		t.Errorf("the queued deliveries returned diff (-want,+got):\n%s", diff)
	}
}

// openSending is openBoxes where the remote actor alice also has a shared inbox, so that a
// test can tell a delivery to the inbox of an actor from one to its shared inbox.
func openSending(t testing.TB) (*database.Session, *Actor) {
	t.Helper()
	s, alice := openBoxes(t)
	alice.ActorObject["endpoints"] = map[string]any{"sharedInbox": sharedInboxURL}
	if err := s.Update(context.Background(), alice, "ap_actor"); err != nil {
		t.Fatalf("want: Session.Update() of the actor returns no error; got: %v", err)
	}
	if err := s.Commit(context.Background()); err != nil {
		t.Fatalf("want: Session.Commit() of the actor returns no error; got: %v", err)
	}
	return s, alice
}

// localActivity returns an activity of the local actor about object, with the ID that ends
// in name.
func localActivity(apType, name string, object any) RawObject {
	return RawObject{
		"@context": ASCtx,
		"id":       mediaBaseURL + "/o/" + name,
		"type":     apType,
		"actor":    mediaBaseURL,
		"object":   object,
	}
}

// saveBlock makes the local actor block actor, and returns the Block.
func saveBlock(t testing.TB, s *database.Session, actor *Actor) *OutboxObject {
	t.Helper()
	actor.IsBlocked = true
	if err := s.Update(context.Background(), actor, "is_blocked"); err != nil {
		t.Fatalf("want: Session.Update() of the blocked actor returns no error; got: %v", err)
	}
	block := outboxRow(localActivity("Block", "block", actor.APID()))
	insertAndCommit(t, s, block)
	return block
}

// saveFollowOf makes the local actor follow actor with the Follow that ends in name, and
// returns it.
func saveFollowOf(t testing.TB, s *database.Session, actor *Actor, name string) *OutboxObject {
	t.Helper()
	follow := outboxRow(localActivity("Follow", name, actor.APID()))
	follow.RelatesToActorID = &actor.ID
	insertAndCommit(t, s, follow)
	insertAndCommit(t, s, &Following{
		ActorID: actor.ID, OutboxObjectID: follow.ID, APActorID: actor.APID(),
	})
	return follow
}

// withoutContext returns the activity as an Undo embeds it.
func withoutContext(activity RawObject) RawObject {
	delete(activity, "@context")
	return activity
}

// sentActivity is the part of a new outbox object that the tests compare.
type sentActivity struct {
	Object                  RawObject
	ActivityObjectAPID      string
	RelatesToInboxObjectID  *int64
	RelatesToOutboxObjectID *int64
	RelatesToActorID        *int64
	Visibility              VisibilityEnum
}

// checkSent finds the one committed outbox object of the type apType and compares it with
// want. want.Object has no "id": the ID of a new activity is random. It returns the outbox
// object.
func checkSent(t testing.TB, s *database.Session, apType string, want sentActivity) *OutboxObject {
	t.Helper()
	var found []*OutboxObject
	for _, apID := range committed(t, "SELECT ap_id FROM outbox ORDER BY id") {
		if object := storedOutbox(t, s, apID); object.APTypeColumn == apType {
			found = append(found, object)
		}
	}
	if len(found) != 1 {
		t.Fatalf("want: the outbox has 1 %s; got: %d", apType, len(found))
	}
	row := found[0]
	if wantID := OutboxObjectID(row.PublicID); row.APIDColumn != wantID {
		t.Errorf("want: the %s has the ID %q; got: %q", apType, wantID, row.APIDColumn)
	}
	want.Object["id"] = row.APIDColumn

	// The stored object has the types that encoding/json decodes to.
	body, err := json.Marshal(want.Object)
	if err != nil {
		t.Fatalf("want: json.Marshal(%v) returns no error; got: %v", want.Object, err)
	}
	want.Object = nil
	if err := json.Unmarshal(body, &want.Object); err != nil {
		t.Fatalf("want: json.Unmarshal(%s) returns no error; got: %v", body, err)
	}

	got := sentActivity{
		Object:                  row.APObject(),
		RelatesToInboxObjectID:  row.RelatesToInboxObjectID,
		RelatesToOutboxObjectID: row.RelatesToOutboxObjectID,
		RelatesToActorID:        row.RelatesToActorID,
		Visibility:              row.VisibilityColumn,
	}
	if row.ActivityObjectAPIDColumn != nil {
		got.ActivityObjectAPID = *row.ActivityObjectAPIDColumn
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("the saved %s returned diff (-want,+got):\n%s", apType, diff)
	}
	return row
}

// checkUndone checks the Undo of original: the row of the Undo, and that original is
// deleted and names the Undo. undone is the object that the Undo embeds.
func checkUndone(t testing.TB, s *database.Session, original *OutboxObject, undone RawObject) {
	t.Helper()
	undo := checkSent(t, s, "Undo", sentActivity{
		Object: RawObject{
			"@context": ASCtx, "type": "Undo", "actor": mediaBaseURL, "object": undone,
		},
		ActivityObjectAPID:      original.APIDColumn,
		RelatesToOutboxObjectID: &original.ID,
		Visibility:              VisibilityDirect,
	})
	got := storedOutbox(t, s, original.APIDColumn)
	if !got.IsDeleted || got.UndoneByOutboxObjectID == nil || *got.UndoneByOutboxObjectID != undo.ID {
		t.Errorf("want: the undone %s is deleted and undone by %d; got: IsDeleted %v, undone by %v",
			original.APTypeColumn, undo.ID, got.IsDeleted, got.UndoneByOutboxObjectID)
	}
}

func TestSendUnblock(t *testing.T) {
	t.Skip("TODO(port): runs when NewOutgoingActivity is translated (batch 15)")
	s, alice := openSending(t)
	block := saveBlock(t, s, alice)

	if err := SendUnblock(context.Background(), s, remoteActorID); err != nil {
		t.Fatalf("want: SendUnblock(%q) returns no error; got: %v", remoteActorID, err)
	}

	checkUndone(t, s, block, withoutContext(localActivity("Block", "block", remoteActorID)))
	checkCommitted(t, blockedQuery)
	checkDeliveries(t, delivery{Recipient: aliceInbox, Type: "Undo"})
	checkCommitted(t, notificationRowsQuery, "UNBLOCK actor="+remoteActorID+" outbox=Undo inbox=-")
}

func TestSendUnblockUndoesALiveFollow(t *testing.T) {
	t.Skip("TODO(port): runs when NewOutgoingActivity is translated (batch 15)")
	s, alice := openSending(t)
	follow := saveFollowOf(t, s, alice, "follow")

	// The original looks for an outbox object about the actor, of any type. So without a
	// Block, it undoes the Follow (BUG(port) in SendUnblock).
	if err := SendUnblock(context.Background(), s, remoteActorID); err != nil {
		t.Fatalf("want: SendUnblock(%q) returns no error; got: %v", remoteActorID, err)
	}

	checkUndone(t, s, follow, withoutContext(localActivity("Follow", "follow", remoteActorID)))
	checkCommitted(t, followingQuery)
	checkDeliveries(t, delivery{Recipient: aliceInbox, Type: "Undo"})
	checkCommitted(t, notificationRowsQuery)
}

func TestSendBlock(t *testing.T) {
	t.Skip("TODO(port): runs when NewOutgoingActivity is translated (batch 15)")
	tests := []struct {
		name string
		// isRelated makes the local actor follow the blocked actor, and the blocked actor
		// follow the local actor.
		isRelated         bool
		disabled          []string
		wantOutbox        []string
		wantDeliveries    []delivery
		wantNotifications []string
	}{
		{
			name: "followed follower", isRelated: true,
			wantOutbox: []string{"Follow", "Undo", "Reject", "Block"},
			wantDeliveries: []delivery{
				{Recipient: aliceInbox, Type: "Block"},
				{Recipient: aliceInbox, Type: "Reject"},
				{Recipient: aliceInbox, Type: "Undo"},
			},
			wantNotifications: []string{
				"REJECTED_FOLLOWER actor=" + remoteActorID + " outbox=- inbox=-",
				"BLOCK actor=" + remoteActorID + " outbox=Block inbox=-",
			},
		},
		{
			name: "stranger, Block notification disabled", disabled: []string{"block"},
			wantOutbox:     []string{"Block"},
			wantDeliveries: []delivery{{Recipient: aliceInbox, Type: "Block"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, alice := openSending(t)
			config.Cfg.DisabledNotifications = tt.disabled
			// Another follower, which stays.
			saveFollower(t, s, saveBob(t, s))
			var follow *OutboxObject
			var incomingFollow *InboxObject
			if tt.isRelated {
				follow = saveFollowOf(t, s, alice, "follow")
				incomingFollow = saveFollower(t, s, alice)
			}

			if err := SendBlock(context.Background(), s, remoteActorID); err != nil {
				t.Fatalf("want: SendBlock(%q) returns no error; got: %v", remoteActorID, err)
			}

			checkCommitted(t, outboxTypesQuery, tt.wantOutbox...)
			checkSent(t, s, "Block", sentActivity{
				Object: RawObject{
					"@context": ASExtendedCtx, "type": "Block", "actor": mediaBaseURL,
					"object": remoteActorID,
				},
				ActivityObjectAPID: remoteActorID,
				Visibility:         VisibilityDirect,
			})
			if tt.isRelated {
				checkUndone(t, s, follow,
					withoutContext(localActivity("Follow", "follow", remoteActorID)))
				checkSent(t, s, "Reject", sentActivity{
					Object: RawObject{
						"@context": ASCtx, "type": "Reject", "actor": mediaBaseURL,
						"object": incomingFollow.APIDColumn,
					},
					ActivityObjectAPID:     incomingFollow.APIDColumn,
					RelatesToInboxObjectID: &incomingFollow.ID,
					Visibility:             VisibilityDirect,
				})
			}
			checkCommitted(t, blockedQuery, remoteActorID)
			checkCommitted(t, followingQuery)
			checkCommitted(t, followersQuery, bobID)
			checkDeliveries(t, tt.wantDeliveries...)
			checkCommitted(t, notificationRowsQuery, tt.wantNotifications...)
		})
	}
}

// interactionTest is a case of SendLike or SendAnnounce about a note of alice.
type interactionTest struct {
	name string
	// apID is the ID of the note.
	apID string
	// isSaved saves the note in the inbox before the call. Else the call fetches it.
	isSaved bool
}

// setInteraction saves the note of tt, or serves it for the fetch.
func setInteraction(
	t testing.TB, s *database.Session, alice *Actor, tt interactionTest, visibility VisibilityEnum,
) {
	t.Helper()
	note := noteObject(tt.apID, remoteActorID, remoteThreadID, nil)
	if !tt.isSaved {
		setHTTPSig(t)
		testserver.NewProxy(t, map[string]testserver.Response{fetchedNoteRoute: jsonBody(t, note)})
		return
	}
	row := inboxRow(alice, note)
	row.VisibilityColumn = visibility
	insertAndCommit(t, s, row)
}

// committedInbox returns the committed inbox object apID.
func committedInbox(t testing.TB, s *database.Session, apID string) *InboxObject {
	t.Helper()
	checkCommitted(t, inboxIDsQuery, apID)
	row := storedInbox(t, s, apID)
	if row == nil {
		t.Fatalf("want: GetInboxObjectByAPID(%q) returns an object; got: nil", apID)
	}
	return row
}

func TestSendLike(t *testing.T) {
	t.Skip("TODO(port): runs when NewOutgoingActivity is translated (batch 15)")
	tests := []interactionTest{
		{name: "saved object", apID: remoteNoteID, isSaved: true},
		{name: "fetched object", apID: fetchedNoteID},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, alice := openSending(t)
			setInteraction(t, s, alice, tt, VisibilityPublic)

			if err := SendLike(context.Background(), s, tt.apID); err != nil {
				t.Fatalf("want: SendLike(%q) returns no error; got: %v", tt.apID, err)
			}

			note := committedInbox(t, s, tt.apID)
			// A fetched object is not in the stream.
			if note.IsHiddenFromStream != !tt.isSaved {
				t.Errorf("want: SendLike(%q) leaves IsHiddenFromStream %v; got: %v",
					tt.apID, !tt.isSaved, note.IsHiddenFromStream)
			}
			like := checkSent(t, s, "Like", sentActivity{
				Object: RawObject{
					"@context": ASCtx, "type": "Like", "actor": mediaBaseURL, "object": tt.apID,
				},
				ActivityObjectAPID:     tt.apID,
				RelatesToInboxObjectID: &note.ID,
				Visibility:             VisibilityDirect,
			})
			if diff := cmp.Diff(&like.APIDColumn, note.LikedViaOutboxObjectAPID); diff != "" {
				t.Errorf("SendLike(%q) LikedViaOutboxObjectAPID returned diff (-want,+got):\n%s",
					tt.apID, diff)
			}
			checkDeliveries(t, delivery{Recipient: aliceInbox, Type: "Like"})
		})
	}
}

func TestSendAnnounce(t *testing.T) {
	t.Skip("TODO(port): runs when NewOutgoingActivity is translated (batch 15)")
	tests := []struct {
		interactionTest
		visibility VisibilityEnum
		// hasFollowers makes alice, the author, and bob followers.
		hasFollowers   bool
		wantDeliveries []delivery
	}{
		{
			interactionTest: interactionTest{
				name: "unlisted object, author follows", apID: remoteNoteID, isSaved: true,
			},
			visibility:   VisibilityUnlisted,
			hasFollowers: true,
			// One delivery to alice, who is a follower and the author.
			wantDeliveries: []delivery{
				{Recipient: sharedInboxURL, Type: "Announce"},
				{Recipient: bobInbox, Type: "Announce"},
			},
		},
		{
			interactionTest: interactionTest{name: "fetched object, no followers", apID: fetchedNoteID},
			visibility:      VisibilityPublic,
			wantDeliveries:  []delivery{{Recipient: sharedInboxURL, Type: "Announce"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, alice := openSending(t)
			setInteraction(t, s, alice, tt.interactionTest, tt.visibility)
			if tt.hasFollowers {
				saveFollower(t, s, alice)
				saveFollower(t, s, saveBob(t, s))
			}

			if err := SendAnnounce(context.Background(), s, tt.apID); err != nil {
				t.Fatalf("want: SendAnnounce(%q) returns no error; got: %v", tt.apID, err)
			}

			note := storedInbox(t, s, tt.apID)
			if note == nil {
				t.Fatalf("want: GetInboxObjectByAPID(%q) returns an object; got: nil", tt.apID)
			}
			announce := checkSent(t, s, "Announce", sentActivity{
				Object: RawObject{
					"@context": ASCtx, "type": "Announce", "actor": mediaBaseURL, "object": tt.apID,
					"to": []any{ASPublic}, "cc": []any{localFollowers, remoteActorID},
				},
				ActivityObjectAPID:     tt.apID,
				RelatesToInboxObjectID: &note.ID,
				Visibility:             VisibilityPublic,
			})
			// It reads outside the session, so it sees only a committed mark.
			checkCommitted(t,
				"SELECT announced_via_outbox_object_ap_id FROM inbox WHERE ap_type = 'Note'",
				announce.APIDColumn)
			checkDeliveries(t, tt.wantDeliveries...)
		})
	}
}

// checkFollowSent checks the rows of a new Follow of alice.
func checkFollowSent(t testing.TB, s *database.Session, alice *Actor) {
	t.Helper()
	checkSent(t, s, "Follow", sentActivity{
		Object: RawObject{
			"@context": ASCtx, "type": "Follow", "actor": mediaBaseURL, "object": remoteActorID,
		},
		ActivityObjectAPID: remoteActorID,
		RelatesToActorID:   &alice.ID,
		Visibility:         VisibilityDirect,
	})
	checkDeliveries(t, delivery{Recipient: aliceInbox, Type: "Follow"})
	// The Accept of the followed actor adds the row of following.
	checkCommitted(t, followingQuery)
}

func TestSendFollow(t *testing.T) {
	t.Skip("TODO(port): runs when NewOutgoingActivity is translated (batch 15)")
	s, alice := openSending(t)

	if err := SendFollow(context.Background(), s, remoteActorID); err != nil {
		t.Fatalf("want: SendFollow(%q) returns no error; got: %v", remoteActorID, err)
	}

	checkFollowSent(t, s, alice)
}

func TestSendFollowNoCommit(t *testing.T) {
	t.Skip("TODO(port): runs when NewOutgoingActivity is translated (batch 15)")
	s, alice := openSending(t)

	if err := SendFollowNoCommit(context.Background(), s, remoteActorID); err != nil {
		t.Fatalf("want: SendFollowNoCommit(%q) returns no error; got: %v", remoteActorID, err)
	}

	checkCommitted(t, outboxTypesQuery)
	checkDeliveries(t)
	if err := s.Commit(context.Background()); err != nil {
		t.Fatalf("want: Session.Commit() after SendFollowNoCommit() returns no error; got: %v", err)
	}
	checkFollowSent(t, s, alice)
}

// saveInteraction saves a note of alice that the local actor liked and announced, and the
// activity of the type apType that did it.
func saveInteraction(
	t testing.TB, s *database.Session, alice *Actor, activity RawObject,
) (*InboxObject, *OutboxObject) {
	t.Helper()
	note := inboxRow(alice, noteObject(remoteNoteID, remoteActorID, remoteThreadID, nil))
	note.LikedViaOutboxObjectAPID = new(mediaBaseURL + "/o/like")
	note.AnnouncedViaOutboxObjectAPID = new(mediaBaseURL + "/o/announce")
	insertAndCommit(t, s, note)
	row := outboxRow(activity)
	row.RelatesToInboxObjectID = &note.ID
	insertAndCommit(t, s, row)
	return note, row
}

func TestSendUndoOfALike(t *testing.T) {
	t.Skip("TODO(port): runs when NewOutgoingActivity is translated (batch 15)")
	s, alice := openSending(t)
	_, like := saveInteraction(t, s, alice, localActivity("Like", "like", remoteNoteID))

	if err := SendUndo(context.Background(), s, like.APIDColumn); err != nil {
		t.Fatalf("want: SendUndo(%q) returns no error; got: %v", like.APIDColumn, err)
	}

	checkUndone(t, s, like, withoutContext(localActivity("Like", "like", remoteNoteID)))
	checkCommitted(t, "SELECT liked_via_outbox_object_ap_id FROM inbox", "NULL")
	checkCommitted(t, "SELECT announced_via_outbox_object_ap_id FROM inbox",
		mediaBaseURL+"/o/announce")
	checkDeliveries(t, delivery{Recipient: aliceInbox, Type: "Undo"})
	checkCommitted(t, notificationRowsQuery)
}

func TestSendUndoOfAnAnnounce(t *testing.T) {
	t.Skip("TODO(port): runs when NewOutgoingActivity is translated (batch 15)")
	s, alice := openSending(t)
	announceActivity := func() RawObject {
		announce := localActivity("Announce", "announce", remoteNoteID)
		announce["to"] = []any{ASPublic}
		announce["cc"] = []any{localFollowers, remoteActorID}
		return announce
	}
	_, announce := saveInteraction(t, s, alice, announceActivity())
	saveFollower(t, s, saveBob(t, s))

	if err := SendUndo(context.Background(), s, announce.APIDColumn); err != nil {
		t.Fatalf("want: SendUndo(%q) returns no error; got: %v", announce.APIDColumn, err)
	}

	checkUndone(t, s, announce, withoutContext(announceActivity()))
	checkCommitted(t,
		"SELECT announced_via_outbox_object_ap_id FROM inbox WHERE ap_type = 'Note'", "NULL")
	checkCommitted(t,
		"SELECT liked_via_outbox_object_ap_id FROM inbox WHERE ap_type = 'Note'",
		mediaBaseURL+"/o/like")
	// The recipients of the Announce, not of the Undo, which has none.
	checkDeliveries(t,
		delivery{Recipient: sharedInboxURL, Type: "Undo"},
		delivery{Recipient: bobInbox, Type: "Undo"})
	checkCommitted(t, notificationRowsQuery)
}

func TestSendUndoOfAFollow(t *testing.T) {
	t.Skip("TODO(port): runs when NewOutgoingActivity is translated (batch 15)")
	s, alice := openSending(t)
	follow := saveFollowOf(t, s, alice, "follow")
	saveFollowOf(t, s, saveBob(t, s), "follow-bob")

	if err := SendUndo(context.Background(), s, follow.APIDColumn); err != nil {
		t.Fatalf("want: SendUndo(%q) returns no error; got: %v", follow.APIDColumn, err)
	}

	checkUndone(t, s, follow, withoutContext(localActivity("Follow", "follow", remoteActorID)))
	checkCommitted(t, followingQuery, bobID)
	checkDeliveries(t, delivery{Recipient: aliceInbox, Type: "Undo"})
	checkCommitted(t, notificationRowsQuery)
}

// saveFollowRequest saves a Follow of actor that waits for the review of the user, and
// returns it with the ID of its notification.
func saveFollowRequest(t testing.TB, s *database.Session, actor *Actor) (*InboxObject, int64) {
	t.Helper()
	follow := inboxRow(actor, RawObject{
		"id": actor.APID() + "/follow", "type": "Follow", "object": mediaBaseURL,
	})
	insertAndCommit(t, s, follow)
	notification := &Notification{
		NotificationType: new(NotificationTypePendingIncomingFollower),
		ActorID:          &actor.ID,
		InboxObjectID:    &follow.ID,
	}
	insertAndCommit(t, s, notification)
	return follow, notification.ID
}

// reviewQuery reads the review of the follow request.
const reviewQuery = `SELECT 'accepted=' || coalesce(is_accepted, '-') ||
	' rejected=' || coalesce(is_rejected, '-') FROM notifications
	WHERE notification_type = 'PENDING_INCOMING_FOLLOWER'`

func TestSendAccept(t *testing.T) {
	t.Skip("TODO(port): runs when NewOutgoingActivity is translated (batch 15)")
	s, alice := openSending(t)
	follow, notificationID := saveFollowRequest(t, s, alice)

	if err := SendAccept(context.Background(), s, notificationID); err != nil {
		t.Fatalf("want: SendAccept(%d) returns no error; got: %v", notificationID, err)
	}

	checkSent(t, s, "Accept", sentActivity{
		Object: RawObject{
			"@context": ASCtx, "type": "Accept", "actor": mediaBaseURL, "object": follow.APIDColumn,
		},
		ActivityObjectAPID:     follow.APIDColumn,
		RelatesToInboxObjectID: &follow.ID,
		Visibility:             VisibilityDirect,
	})
	got := followerRows(t, s)
	want := []Follower{{ActorID: alice.ID, InboxObjectID: follow.ID, APActorID: remoteActorID}}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("SendAccept(%d) followers returned diff (-want,+got):\n%s", notificationID, diff)
	}
	checkDeliveries(t, delivery{Recipient: aliceInbox, Type: "Accept"})
	checkCommitted(t, reviewQuery, "accepted=1 rejected=-")
	checkCommitted(t, notificationRowsQuery,
		"PENDING_INCOMING_FOLLOWER actor="+remoteActorID+" outbox=- inbox="+follow.APIDColumn,
		"NEW_FOLLOWER actor="+remoteActorID+" outbox=- inbox=-")
}

// followerRows returns the columns of the followers that the tests compare.
func followerRows(t testing.TB, s *database.Session) []Follower {
	t.Helper()
	followers, err := getFollowers(context.Background(), s)
	if err != nil {
		t.Fatalf("want: getFollowers() returns no error; got: %v", err)
	}
	rows := []Follower{}
	for _, follower := range followers {
		rows = append(rows, Follower{
			ActorID:       follower.ActorID,
			InboxObjectID: follower.InboxObjectID,
			APActorID:     follower.APActorID,
		})
	}
	return rows
}

func TestSendReject(t *testing.T) {
	t.Skip("TODO(port): runs when NewOutgoingActivity is translated (batch 15)")
	s, alice := openSending(t)
	follow, notificationID := saveFollowRequest(t, s, alice)

	if err := SendReject(context.Background(), s, notificationID); err != nil {
		t.Fatalf("want: SendReject(%d) returns no error; got: %v", notificationID, err)
	}

	checkSent(t, s, "Reject", sentActivity{
		Object: RawObject{
			"@context": ASCtx, "type": "Reject", "actor": mediaBaseURL, "object": follow.APIDColumn,
		},
		ActivityObjectAPID:     follow.APIDColumn,
		RelatesToInboxObjectID: &follow.ID,
		Visibility:             VisibilityDirect,
	})
	checkCommitted(t, followersQuery)
	checkDeliveries(t, delivery{Recipient: aliceInbox, Type: "Reject"})
	checkCommitted(t, reviewQuery, "accepted=- rejected=1")
	checkCommitted(t, notificationRowsQuery,
		"PENDING_INCOMING_FOLLOWER actor="+remoteActorID+" outbox=- inbox="+follow.APIDColumn,
		"REJECTED_FOLLOWER actor="+remoteActorID+" outbox=- inbox=-")
}

const (
	carolID         = "https://remote.test/users/carol"
	carolHandle     = "@carol@remote.test"
	bobHandle       = "@bob@remote.test"
	linkedPageURL   = "http://blog.test/post"
	plainPageURL    = "http://plain.test/page"
	webmentionURL   = "http://blog.test/webmention"
	linkedPageRoute = "blog.test/post"
)

// saveRecipient saves the remote actor apID with the handle. Its inbox is apID + "/inbox".
// sharedInbox is its shared inbox, or "" for none.
func saveRecipient(t testing.TB, s *database.Session, apID, handle, sharedInbox string) *Actor {
	t.Helper()
	changes := RawObject{"id": apID, "inbox": apID + "/inbox", "url": apID + "/profile"}
	if sharedInbox != "" {
		changes["endpoints"] = map[string]any{"sharedInbox": sharedInbox}
	}
	actor := savedActor(t, remoteActorObject(changes), 0)
	actor.HandleColumn = &handle
	insertAndCommit(t, s, actor)
	return actor
}

// newLinkedPages starts a proxy with a page that has a Webmention endpoint and a page that
// has none.
func newLinkedPages(t testing.TB) {
	t.Helper()
	testserver.NewProxy(t, map[string]testserver.Response{
		linkedPageRoute: {
			Header: http.Header{"Link": {"<" + webmentionURL + `>; rel="webmention"`}},
		},
		"plain.test/page": {Body: "<p>No endpoint</p>"},
	})
}

func TestSendCreateDeliveries(t *testing.T) {
	t.Skip("TODO(port): runs when NewOutgoingActivity is translated (batch 15)")
	tests := []struct {
		name       string
		visibility VisibilityEnum
		source     string
		reply      bool
		recipients []string
	}{
		{
			// Two followers have one shared inbox, which gets one delivery.
			name: "to the followers and the mentioned actor", visibility: VisibilityPublic,
			source:     "Hello " + carolHandle,
			recipients: []string{sharedInboxURL, aliceInbox, carolID + "/inbox"},
		},
		{
			// The original does not add the actor of the replied object by itself.
			name: "direct reply only to the mentioned actor", visibility: VisibilityDirect,
			source: "Hello " + carolHandle, reply: true,
			recipients: []string{carolID + "/inbox"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, alice := openBoxes(t)
			testserver.NewProxy(t, nil)
			saveFollower(t, s, alice)
			for _, name := range []string{"dave", "erin"} {
				saveFollower(t, s, saveRecipient(t, s, "https://remote.test/users/"+name,
					"@"+name+"@remote.test", sharedInboxURL))
			}
			saveRecipient(t, s, carolID, carolHandle, "")
			var inReplyTo *string
			if tt.reply {
				bob := saveRecipient(t, s, bobID, bobHandle, "")
				saveRemoteNote(t, s, bob)
				inReplyTo = new(remoteNoteID)
			}

			publicID, _, err := SendCreate(context.Background(), s, "Note", tt.source, nil, inReplyTo,
				tt.visibility, SendCreateOptions{})
			if err != nil {
				t.Fatalf("want: SendCreate(%q) returns no error; got: %v", tt.source, err)
			}

			want := []delivery{}
			for _, recipient := range tt.recipients {
				want = append(want,
					delivery{Recipient: recipient, Type: "Note", APID: OutboxObjectID(publicID)})
			}
			checkDeliveries(t, want...)
		})
	}
}

func TestSendCreateWebmentions(t *testing.T) {
	t.Skip("TODO(port): runs when NewOutgoingActivity is translated (batch 15)")
	tests := []struct {
		name       string
		visibility VisibilityEnum
		wantQueued bool
	}{
		{"public note", VisibilityPublic, true},
		{"unlisted note", VisibilityUnlisted, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, _ := openBoxes(t)
			newLinkedPages(t)
			source := "See " + linkedPageURL + " and " + plainPageURL

			publicID, _, err := SendCreate(context.Background(), s, "Note", source, nil, nil,
				tt.visibility, SendCreateOptions{})
			if err != nil {
				t.Fatalf("want: SendCreate(%q) returns no error; got: %v", source, err)
			}

			want := []delivery{}
			if tt.wantQueued {
				want = append(want, delivery{
					Recipient: webmentionURL, Type: "Note", APID: OutboxObjectID(publicID),
					WebmentionTarget: linkedPageURL,
				})
			}
			checkDeliveries(t, want...)
		})
	}
}

func TestSendDeleteDeliveries(t *testing.T) {
	t.Skip("TODO(port): runs when NewOutgoingActivity is translated (batch 15)")
	s, alice := openBoxes(t)
	saveFollower(t, s, alice)
	// bob is not a follower, but was a recipient of the deleted note.
	saveBob(t, s)
	note := outboxRow(noteObject(localNoteID, mediaBaseURL, localThreadID,
		RawObject{"cc": []any{localFollowers, bobID}}))
	insertAndCommit(t, s, note)

	if err := SendDelete(context.Background(), s, localNoteID); err != nil {
		t.Fatalf("want: SendDelete(%q) returns no error; got: %v", localNoteID, err)
	}

	deleteIDs := committed(t, "SELECT ap_id FROM outbox WHERE ap_type = 'Delete'")
	if len(deleteIDs) != 1 {
		t.Fatalf("want: SendDelete() saves one Delete; got: %v", deleteIDs)
	}
	checkDeliveries(t,
		delivery{Recipient: aliceInbox, Type: "Delete", APID: deleteIDs[0]},
		delivery{Recipient: bobInbox, Type: "Delete", APID: deleteIDs[0]})
}

func TestSendUpdateDeliveries(t *testing.T) {
	t.Skip("TODO(port): runs when NewOutgoingActivity is translated (batch 15)")
	s, alice := openBoxes(t)
	newLinkedPages(t)
	saveFollower(t, s, alice)
	saveRecipient(t, s, carolID, carolHandle, "")
	note := outboxRow(noteObject(localNoteID, mediaBaseURL, localThreadID,
		RawObject{"attachment": []any{}, "cc": []any{localFollowers}}))
	note.Source = new("first")
	insertAndCommit(t, s, note)
	source := carolHandle + " see " + linkedPageURL

	if _, err := SendUpdate(context.Background(), s, localNoteID, source); err != nil {
		t.Fatalf("want: SendUpdate(%q) returns no error; got: %v", source, err)
	}

	// As in the original, the recipients stay those of the old version: carol, whom only the
	// new text mentions, gets nothing.
	checkDeliveries(t,
		delivery{
			Recipient: webmentionURL, Type: "Note", APID: localNoteID, WebmentionTarget: linkedPageURL,
		},
		delivery{Recipient: aliceInbox, Type: "Note", APID: localNoteID})
}

func TestSendVoteDeliveries(t *testing.T) {
	t.Skip("TODO(port): runs when NewOutgoingActivity is translated (batch 15)")
	s, alice := openBoxes(t)
	// A follower does not get the votes.
	saveFollower(t, s, saveBob(t, s))
	saveRemoteNote(t, s, alice)

	publicID, err := SendVote(context.Background(), s, remoteNoteID, []string{"A", "B"})
	if err != nil {
		t.Fatalf("want: SendVote(%q) returns no error; got: %v", remoteNoteID, err)
	}

	checkCommitted(t,
		`SELECT json_extract(ap_object, '$.name') || ' ' ||
			json_extract(ap_object, '$.inReplyTo') || ' ' || ap_context || ' ' || is_transient
			FROM outbox WHERE ap_type = 'Note' ORDER BY id`,
		"A "+remoteNoteID+" "+remoteThreadID+" 1", "B "+remoteNoteID+" "+remoteThreadID+" 1")
	checkCommitted(t,
		`SELECT answer.value FROM inbox, json_each(inbox.voted_for_answers) AS answer
			WHERE inbox.ap_type = 'Note' ORDER BY answer.key`, "A", "B")
	// One delivery of each vote to the actor of the poll.
	voteIDs := committed(t, "SELECT ap_id FROM outbox WHERE ap_type = 'Note' ORDER BY id")
	if len(voteIDs) != 2 {
		t.Fatalf("want: SendVote() saves two votes; got: %v", voteIDs)
	}
	checkDeliveries(t,
		delivery{Recipient: aliceInbox, Type: "Note", APID: voteIDs[0]},
		delivery{Recipient: aliceInbox, Type: "Note", APID: voteIDs[1]})
	// The result is the public ID of the last vote.
	checkCommittedWith(t,
		"SELECT json_extract(ap_object, '$.name') FROM outbox WHERE public_id = ?", []any{publicID}, "B")
}

func TestSendSelfDestruct(t *testing.T) {
	t.Skip("TODO(port): runs when NewOutgoingActivity is translated (batch 15)")
	// The Delete goes to all known actors, not only to the followers: there are none here.
	s, _ := openBoxes(t)
	saveRecipient(t, s, bobID, bobHandle, sharedInboxURL)
	gone := savedActor(t, remoteActorObject(RawObject{
		"id": carolID, "inbox": carolID + "/inbox",
	}), 0)
	gone.IsDeleted = true
	insertAndCommit(t, s, gone)

	if err := SendSelfDestruct(context.Background(), s); err != nil {
		t.Fatalf("want: SendSelfDestruct() returns no error; got: %v", err)
	}

	checkCommitted(t,
		`SELECT ap_type || ' ' || json_extract(ap_object, '$.object') || ' ' ||
			json_extract(ap_object, '$.to[0]') FROM outbox`,
		"Delete "+mediaBaseURL+" "+ASPublic)
	deleteIDs := committed(t, "SELECT ap_id FROM outbox")
	if len(deleteIDs) != 1 {
		t.Fatalf("want: SendSelfDestruct() saves one Delete; got: %v", deleteIDs)
	}
	checkDeliveries(t,
		delivery{Recipient: sharedInboxURL, Type: "Delete", APID: deleteIDs[0]},
		delivery{Recipient: aliceInbox, Type: "Delete", APID: deleteIDs[0]})
}

const (
	daveID         = "https://remote.test/users/dave"
	forwardedReply = "https://remote.test/notes/reply"
)

// saveForwardFollowers makes four followers: the actor author, two actors with one
// shared inbox, and dave, who has no shared inbox.
func saveForwardFollowers(t testing.TB, s *database.Session, author *Actor) {
	t.Helper()
	saveFollower(t, s, author)
	saveFollower(t, s, saveRecipient(t, s, bobID, bobHandle, sharedInboxURL))
	saveFollower(t, s, saveRecipient(t, s, carolID, carolHandle, sharedInboxURL))
	saveFollower(t, s, saveRecipient(t, s, daveID, "@dave@remote.test", ""))
}

// deliverSignedFrom calls SaveToInbox with raw, which has an LD signature that cannot be
// verified, sent by senderID. A sender other than the actor of raw makes SaveToInbox
// fetch raw from its ID, so the proxy serves it there.
func deliverSignedFrom(t testing.TB, s *database.Session, raw RawObject, route, senderID string) {
	t.Helper()
	setHTTPSig(t)
	testserver.NewProxy(t, map[string]testserver.Response{route: jsonBody(t, raw)})
	if err := SaveToInbox(context.Background(), s, raw, senderID); err != nil {
		t.Fatalf("want: SaveToInbox(%v, %q) returns no error; got: %v", raw, senderID, err)
	}
}

func TestSaveToInboxFollowIsAccepted(t *testing.T) {
	t.Skip("TODO(port): runs when NewOutgoingActivity is translated (batch 15)")
	s, _ := openBoxes(t)
	saveRecipient(t, s, bobID, bobHandle, sharedInboxURL)
	follow := activity("Follow", "follow", mediaBaseURL)
	follow["actor"] = bobID

	if err := SaveToInbox(context.Background(), s, follow, bobID); err != nil {
		t.Fatalf("want: SaveToInbox(%v) returns no error; got: %v", follow, err)
	}

	const followID = "https://remote.test/activities/follow"
	checkCommitted(t, `SELECT f.ap_actor_id || ', ' || i.ap_id FROM follower f
		JOIN inbox i ON i.id = f.inbox_object_id`, bobID+", "+followID)
	checkCommitted(t, `SELECT o.ap_type || ', ' || json_extract(o.ap_object, '$.actor') || ', ' ||
		o.activity_object_ap_id || ', ' || i.ap_id FROM outbox o
		JOIN inbox i ON i.id = o.relates_to_inbox_object_id`,
		"Accept, "+mediaBaseURL+", "+followID+", "+followID)
	// The Accept goes to the inbox of the actor, not to its shared inbox.
	checkDeliveries(t, delivery{Recipient: bobInbox, Type: "Accept"})
	checkCommitted(t, notificationRowsQuery,
		string(NotificationTypeNewFollower)+" actor="+bobID+" outbox=- inbox=-")
}

func TestSaveToInboxMove(t *testing.T) {
	t.Skip("TODO(port): runs when NewOutgoingActivity is translated (batch 15)")
	undoOld := delivery{Recipient: aliceInbox, Type: "Undo"}
	tests := []struct {
		name              string
		followsNewAccount bool
		wantDeliveries    []delivery
		wantNewFollows    []string
		// wantFollowing is the following collection after the Move. A new Follow adds
		// no row before its Accept.
		wantFollowing []string
	}{
		{
			name:           "follows the new account",
			wantDeliveries: []delivery{undoOld, {Recipient: bobInbox, Type: "Follow"}},
			wantNewFollows: []string{bobID + ", " + bobID},
		},
		{
			name: "already follows the new account", followsNewAccount: true,
			wantDeliveries: []delivery{undoOld},
			wantFollowing:  []string{bobID},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, alice := openBoxes(t)
			saveFollowing(t, s, alice)
			bob := savedActor(t, remoteActorObject(RawObject{
				"id": bobID, "inbox": bobID + "/inbox",
				"endpoints":   map[string]any{"sharedInbox": sharedInboxURL},
				"alsoKnownAs": []any{remoteActorID},
			}), 0)
			insertAndCommit(t, s, bob)
			if tt.followsNewAccount {
				follow := outboxRow(RawObject{
					"id": mediaBaseURL + "/o/follow-new", "type": "Follow", "object": bobID,
				})
				follow.RelatesToActorID = &bob.ID
				insertAndCommit(t, s, follow)
				insertAndCommit(t, s, &Following{
					ActorID: bob.ID, OutboxObjectID: follow.ID, APActorID: bobID,
				})
			}
			move := activity("Move", "move", remoteActorID)
			move["target"] = bobID

			deliver(t, s, move)

			// In the order of the original: the Undo comes before the new Follow.
			diff := cmp.Diff(tt.wantDeliveries, queuedDeliveries(t),
				cmpopts.IgnoreFields(delivery{}, "APID"))
			if diff != "" {
				t.Errorf("the queued deliveries returned diff (-want,+got):\n%s", diff)
			}
			checkCommitted(t, `SELECT u.ap_type || ', ' || u.activity_object_ap_id || ', ' ||
				old.is_deleted FROM outbox old
				JOIN outbox u ON u.id = old.undone_by_outbox_object_id
				WHERE u.relates_to_outbox_object_id = old.id`,
				"Undo, "+mediaBaseURL+"/o/follow, 1")
			checkCommittedWith(t, `SELECT activity_object_ap_id || ', ' || a.ap_id FROM outbox
				JOIN actor a ON a.id = outbox.relates_to_actor_id
				WHERE ap_type = 'Follow' AND outbox.ap_id NOT IN (?, ?)`,
				[]any{mediaBaseURL + "/o/follow", mediaBaseURL + "/o/follow-new"}, tt.wantNewFollows...)
			checkCommitted(t, followingQuery, tt.wantFollowing...)
			checkCommitted(t, notificationRowsQuery, string(NotificationTypeMove)+" actor="+bobID+
				" outbox=- inbox=https://remote.test/activities/move")
		})
	}
}

func TestSaveToInboxPollAnswerSendsUpdate(t *testing.T) {
	t.Skip("TODO(port): runs when NewOutgoingActivity is translated (batch 15)")
	s, alice := openBoxes(t)
	saveFollower(t, s, alice)
	saveFollower(t, s, saveRecipient(t, s, bobID, bobHandle, sharedInboxURL))
	option := map[string]any{
		"type": "Note", "name": "yes",
		"replies": map[string]any{"type": "Collection", "totalItems": 0},
	}
	insertAndCommit(t, s, outboxRow(noteObject(localNoteID, mediaBaseURL, localThreadID, RawObject{
		"type": "Question", "oneOf": []any{option}, "votersCount": 0,
		"endTime": "2999-01-01T00:00:00Z", "cc": []any{localFollowers},
	})))
	vote := noteObject(remoteNoteID, remoteActorID, localThreadID, RawObject{
		"inReplyTo": localNoteID, "name": "yes", "content": nil, "to": []any{mediaBaseURL},
	})

	deliver(t, s, activity("Create", "create", map[string]any(vote)))

	// The poll itself is delivered, to the shared inboxes of the followers.
	checkDeliveries(t,
		delivery{Recipient: sharedInboxURL, Type: "Question"},
		delivery{Recipient: aliceInbox, Type: "Question"})
}

func TestSaveToInboxForwardsLocalReply(t *testing.T) {
	t.Skip("TODO(port): runs when NewOutgoingActivity is translated (batch 15)")
	const createID = "http://remote.test/activities/create"
	forwarded := delivery{Recipient: sharedInboxURL, InboxAPID: createID}
	toDave := delivery{Recipient: daveID + "/inbox", InboxAPID: createID}
	tests := []struct {
		name   string
		sender string
		want   []delivery
	}{
		{
			name: "from its actor", sender: remoteActorID,
			want: []delivery{forwarded, toDave},
		},
		{
			name: "forwarded by a follower", sender: daveID,
			want: []delivery{forwarded},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, alice := openBoxes(t)
			saveLocalNote(t, s)
			saveForwardFollowers(t, s, alice)
			note := noteObject(forwardedReply, remoteActorID, localThreadID,
				RawObject{"inReplyTo": localNoteID})
			create := activity("Create", "create", map[string]any(note))
			create["id"] = createID
			create["signature"] = map[string]any{"type": "RsaSignature2017"}

			deliverSignedFrom(t, s, create, "remote.test/activities/create", tt.sender)

			checkDeliveries(t, tt.want...)
		})
	}
}

func TestSaveToInboxForwardsDeleteOfLocalReply(t *testing.T) {
	t.Skip("TODO(port): runs when NewOutgoingActivity is translated (batch 15)")
	const deleteID = "http://remote.test/activities/delete"
	forwarded := delivery{Recipient: sharedInboxURL, InboxAPID: deleteID}
	toDave := delivery{Recipient: daveID + "/inbox", InboxAPID: deleteID}
	tests := []struct {
		name   string
		sender string
		want   []delivery
	}{
		{
			name: "from its actor", sender: remoteActorID,
			want: []delivery{forwarded, toDave},
		},
		{
			name: "forwarded by a follower", sender: daveID,
			want: []delivery{forwarded},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, alice := openBoxes(t)
			localNote := outboxRow(noteObject(localNoteID, mediaBaseURL, localThreadID, nil))
			localNote.RepliesCount = 1
			insertAndCommit(t, s, localNote)
			insertAndCommit(t, s, inboxRow(alice, noteObject(forwardedReply, remoteActorID,
				localThreadID, RawObject{"inReplyTo": localNoteID})))
			saveForwardFollowers(t, s, alice)
			del := activity("Delete", "delete", forwardedReply)
			del["id"] = deleteID
			del["signature"] = map[string]any{"type": "RsaSignature2017"}

			deliverSignedFrom(t, s, del, "remote.test/activities/delete", tt.sender)

			checkDeliveries(t, tt.want...)
			checkCommittedWith(t, "SELECT is_deleted FROM inbox WHERE ap_id = ?", []any{forwardedReply}, "1")
			checkCommitted(t, "SELECT replies_count FROM outbox", "0")
		})
	}
}
