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
	"maps"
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
