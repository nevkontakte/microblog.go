// Tests of app/models.py, translated in models.go.

package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"

	"github.com/nevkontakte/microblog.go/internal/config"
	"github.com/nevkontakte/microblog.go/internal/database"
	"github.com/nevkontakte/microblog.go/internal/database/testdb"
	"github.com/nevkontakte/microblog.go/internal/webmention"
)

// openOriginalDB opens a new database with the rows of testdata/models.sql, which the
// original wrote.
func openOriginalDB(t testing.TB) {
	t.Helper()
	script, err := os.ReadFile(filepath.Join("testdata", "models.sql"))
	if err != nil {
		t.Fatalf("want: os.ReadFile() reads testdata/models.sql with no error; got: %v", err)
	}
	testdb.Open(t)
	if _, err := database.DB.ExecContext(context.Background(), string(script)); err != nil {
		t.Fatalf("want: DB.ExecContext() runs testdata/models.sql with no error; got: %v", err)
	}
}

// newTestSession returns a session that is closed when the test ends.
func newTestSession(t testing.TB) *database.Session {
	t.Helper()
	s := database.NewSession()
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Errorf("want: Session.Close() returns no error; got: %v", err)
		}
	})
	return s
}

// insertAndCommit writes row as a new row.
func insertAndCommit(t testing.TB, s *database.Session, row database.Row) {
	t.Helper()
	ctx := context.Background()
	if err := s.Insert(ctx, row); err != nil {
		t.Fatalf("want: Session.Insert(%s) returns no error; got: %v", row.TableName(), err)
	}
	if err := s.Commit(ctx); err != nil {
		t.Fatalf("want: Session.Commit() of the %s row returns no error; got: %v", row.TableName(), err)
	}
}

// storedRow reads the row id of table as SQLite stores it. It maps each column name to
// the SQL literal of the value that quote() gives: 'text', 1, 1.0, X'0A' or NULL.
//
// SELECT * would not show the stored text, because the driver decodes a DATETIME column
// to a time.Time. So SQLite lists the columns of the table as the arguments of
// json_object, and the query returns the row as one JSON object. It reads through
// database.DB, because a Session takes only a SQL constant.
func storedRow(t testing.TB, table string, id int64) map[string]string {
	t.Helper()
	ctx := context.Background()
	var columns string
	err := database.DB.QueryRowContext(ctx, `SELECT
		group_concat(format('%Q, quote("%w")', name, name), ', ')
		FROM pragma_table_info(?)`, table).Scan(&columns)
	if err != nil {
		t.Fatalf("want: the columns of %s load with no error; got: %v", table, err)
	}
	query := fmt.Sprintf(`SELECT json_object(%s) FROM %q WHERE id = ?`, columns, table)
	var object string
	if err := database.DB.QueryRowContext(ctx, query, id).Scan(&object); err != nil {
		t.Fatalf("want: the stored row %d of %s loads with no error; got: %v", id, table, err)
	}
	var row map[string]string
	if err := json.Unmarshal([]byte(object), &row); err != nil {
		t.Fatalf("want: the stored row %d of %s decodes with no error; got: %v", id, table, err)
	}
	return row
}

// takeStoredRow reads the row id of table with storedRow, and deletes it. The unique
// index on ap_id then lets a test insert the same object again.
func takeStoredRow(t testing.TB, table string, id int64) map[string]string {
	t.Helper()
	row := storedRow(t, table, id)
	query := fmt.Sprintf(`DELETE FROM %q WHERE id = ?`, table)
	if _, err := database.DB.ExecContext(context.Background(), query, id); err != nil {
		t.Fatalf("want: the delete of row %d of %s returns no error; got: %v", id, table, err)
	}
	return row
}

// compareStored compares two stored rows of table, except their IDs. It compares the
// text of each JSON column as parsed JSON, because Go and Python write different bytes
// for the same value (rulebook §2, Database).
func compareStored(t *testing.T, table string, want, got map[string]string,
	jsonColumns ...string,
) {
	t.Helper()
	isJSON := func(p cmp.Path) bool {
		index, ok := p.Last().(cmp.MapIndex)
		return ok && slices.Contains(jsonColumns, index.Key().String())
	}
	parseJSON := cmp.Transformer("ParseJSON", func(literal string) any {
		text, ok := strings.CutPrefix(literal, "'")
		if !ok {
			return literal
		}
		text = strings.ReplaceAll(strings.TrimSuffix(text, "'"), "''", "'")
		var parsed any
		if err := json.Unmarshal([]byte(text), &parsed); err != nil {
			return fmt.Sprintf("not JSON: %s (%v)", literal, err)
		}
		return parsed
	})
	opts := cmp.Options{
		cmpopts.IgnoreMapEntries(func(name, _ string) bool { return name == "id" }),
		cmp.FilterPath(isJSON, parseJSON),
	}
	if diff := cmp.Diff(want, got, opts); diff != "" {
		t.Errorf("Session.Insert(%s) stored a row with diff (-original,+port):\n%s",
			table, diff)
	}
}

// The ap_actor round trip from the review of #73: Session.Insert writes an actor with the
// values of the row that the original wrote, and SQLite stores the same values. This tests
// the columns of the model (its db tags, field types and defaults). The codec tests of
// internal/database test the formats.
func TestActorInsertWritesTheOriginalRow(t *testing.T) {
	openOriginalDB(t)
	s := newTestSession(t)
	handle := "@zoe@remote.test"
	want := &Actor{
		ID:         1,
		CreatedAt:  time.Date(2026, time.December, 22, 0, 3, 37, 948564000, time.UTC),
		UpdatedAt:  time.Date(2026, time.December, 22, 0, 3, 37, 948595000, time.UTC),
		APIDColumn: "https://remote.test/users/zoe",
		ActorObject: ActorObject{
			"@context": []any{
				"https://www.w3.org/ns/activitystreams",
				"https://w3id.org/security/v1",
			},
			"id":                "https://remote.test/users/zoe",
			"type":              "Person",
			"preferredUsername": "zoe",
			"name":              "Zoë ✨ <b>",
			"summary":           "<p>Hello &amp; welcome</p>",
			"inbox":             "https://remote.test/users/zoe/inbox",
			"outbox":            "https://remote.test/users/zoe/outbox",
			"endpoints":         map[string]any{"sharedInbox": "https://remote.test/inbox"},
			"icon": map[string]any{
				"type":      "Image",
				"mediaType": "image/png",
				"url":       "https://remote.test/zoe.png",
			},
			"publicKey": map[string]any{
				"id":           "https://remote.test/users/zoe#main-key",
				"owner":        "https://remote.test/users/zoe",
				"publicKeyPem": "-----BEGIN PUBLIC KEY-----\nMIIB\n-----END PUBLIC KEY-----\n",
			},
			"attachment": []any{
				map[string]any{"type": "PropertyValue", "name": "Web", "value": "https://zoe.test"},
			},
			"tag":                       []any{},
			"manuallyApprovesFollowers": false,
			"discoverable":              nil,
			"x-score":                   float64(1),
			"x-count":                   float64(3),
		},
		APTypeColumn: "Person",
		HandleColumn: &handle,
	}

	original := takeStoredRow(t, "actor", want.ID)
	written := *want
	written.ID = 0
	insertAndCommit(t, s, &written)
	if written.ID == 0 {
		t.Fatalf("want: Session.Insert(actor) sets the ID; got: 0")
	}
	port := storedRow(t, "actor", written.ID)
	compareStored(t, "actor", original, port, "ap_actor")
}

func TestInboxObjectInsertWritesTheOriginalRow(t *testing.T) {
	openOriginalDB(t)
	s := newTestSession(t)
	want := &InboxObject{
		ID:                  1,
		CreatedAt:           time.Date(2026, time.December, 22, 0, 3, 37, 953362000, time.UTC),
		UpdatedAt:           time.Date(2026, time.December, 22, 0, 3, 37, 953372000, time.UTC),
		ActorID:             1,
		Server:              "remote.test",
		APActorIDColumn:     "https://remote.test/users/zoe",
		APTypeColumn:        "Note",
		APIDColumn:          "https://remote.test/notes/1",
		APPublishedAtColumn: time.Date(2024, time.January, 2, 3, 4, 5, 678901000, time.UTC),
		ObjectData: ObjectData{
			"@context":     "https://www.w3.org/ns/activitystreams",
			"id":           "https://remote.test/notes/1",
			"type":         "Note",
			"attributedTo": "https://remote.test/users/zoe",
			"content":      "<p>Ça va? 😀</p>",
			"published":    "2024-01-02T03:04:05Z",
			"to":           []any{"https://www.w3.org/ns/activitystreams#Public"},
			"cc":           []any{},
		},
		VisibilityColumn: VisibilityPublic,
		VotedForAnswers:  []string{},
		// The column holds the JSON value null.
		OGMetaColumn: nil,
	}

	original := takeStoredRow(t, "inbox", want.ID)
	written := *want
	written.ID = 0
	insertAndCommit(t, s, &written)
	if written.ID == 0 {
		t.Fatalf("want: Session.Insert(inbox) sets the ID; got: 0")
	}
	// The original stored og_meta as the JSON text null. The port writes the nil value as
	// SQL NULL (rulebook §2, Database).
	original["og_meta"] = "NULL"
	port := storedRow(t, "inbox", written.ID)
	compareStored(t, "inbox", original, port, "ap_object", "voted_for_answers", "og_meta")
}

func TestOutboxObjectInsertWritesTheOriginalRow(t *testing.T) {
	openOriginalDB(t)
	s := newTestSession(t)
	source, slug := "Hello *world*", "hello-world"
	want := &OutboxObject{
		ID:           1,
		CreatedAt:    time.Date(2026, time.December, 22, 0, 3, 37, 955307000, time.UTC),
		UpdatedAt:    time.Date(2026, time.December, 22, 0, 3, 37, 955313000, time.UTC),
		PublicID:     "0123456789abcdef0123456789abcdef",
		Slug:         &slug,
		APTypeColumn: "Article",
		APIDColumn:   "https://baseline.test/o/0123456789abcdef0123456789abcdef",
		ObjectData: ObjectData{
			"type": "Article",
			"id":   "https://baseline.test/o/0123456789abcdef0123456789abcdef",
			"name": "Hello world",
		},
		Source:              &source,
		Revisions:           []map[string]any{},
		APPublishedAtColumn: time.Date(2026, time.December, 22, 0, 3, 37, 955318000, time.UTC),
		VisibilityColumn:    VisibilityUnlisted,
		OGMetaColumn:        []map[string]any{{"url": "https://x.test", "title": "X"}},
	}

	original := takeStoredRow(t, "outbox", want.ID)
	written := *want
	written.ID = 0
	insertAndCommit(t, s, &written)
	if written.ID == 0 {
		t.Fatalf("want: Session.Insert(outbox) sets the ID; got: 0")
	}
	port := storedRow(t, "outbox", written.ID)
	compareStored(t, "outbox", original, port, "ap_object", "revisions", "og_meta")
}

// setBaseURL sets config.BaseURL for the test, and restores it when the test ends.
func setBaseURL(t testing.TB) {
	t.Helper()
	old := config.BaseURL
	t.Cleanup(func() { config.BaseURL = old })
	config.BaseURL = mediaBaseURL
}

func TestOutboxObjectAttachments(t *testing.T) {
	setBaseURL(t)
	const fileURL = mediaBaseURL + "/attachments/abc/cat.png"
	thumbnailURL := mediaBaseURL + "/attachments/thumbnails/abc/cat.png"
	alt, emptyAlt := "A cat", ""
	mediaType, filename := "image/png", "cat.png"
	url := fileURL
	width64, height64 := int64(800), int64(600)
	width, height := 800, 600

	tests := []struct {
		name        string
		attachments []*OutboxObjectAttachment
		want        []Attachment
	}{
		{"none", nil, []Attachment{}},
		{
			"alt, thumbnail and size",
			[]*OutboxObjectAttachment{{
				Filename: filename,
				Alt:      &alt,
				Upload: &Upload{
					ContentType: mediaType, ContentHash: "abc", HasThumbnail: true,
					Width: &width64, Height: &height64,
				},
			}},
			[]Attachment{{
				Type: "Document", MediaType: &mediaType, Name: &alt, URL: fileURL,
				ProxiedURL: &url, ResizedURL: &thumbnailURL, Width: &width, Height: &height,
			}},
		},
		{
			"no alt, no thumbnail, no size",
			[]*OutboxObjectAttachment{{
				Filename: filename,
				Upload:   &Upload{ContentType: mediaType, ContentHash: "abc"},
			}},
			[]Attachment{{
				Type: "Document", MediaType: &mediaType, Name: &filename, URL: fileURL,
				ProxiedURL: &url,
			}},
		},
		{
			"empty alt",
			[]*OutboxObjectAttachment{{
				Filename: filename,
				Alt:      &emptyAlt,
				Upload:   &Upload{ContentType: mediaType, ContentHash: "abc"},
			}},
			[]Attachment{{
				Type: "Document", MediaType: &mediaType, Name: &filename, URL: fileURL,
				ProxiedURL: &url,
			}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			object := &OutboxObject{OutboxObjectAttachments: tt.attachments}
			got, err := object.Attachments()
			if err != nil {
				t.Fatalf("want: OutboxObject.Attachments() returns no error; got: %v", err)
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("OutboxObject.Attachments() returned diff (-want,+got):\n%s", diff)
			}
		})
	}
}

func TestOutboxObjectURL(t *testing.T) {
	setBaseURL(t)
	const (
		publicID  = "0123456789abcdef0123456789abcdef"
		objectURL = "https://me.example/o/1"
	)
	slug, emptySlug := "hello-world", ""
	data := ObjectData{"id": objectURL}

	tests := []struct {
		name   string
		object OutboxObject
		want   string
	}{
		{
			"Article with slug",
			OutboxObject{
				APTypeColumn: "Article",
				Slug:         &slug,
				PublicID:     publicID,
				ObjectData:   data,
				APIDColumn:   objectURL,
			},
			mediaBaseURL + "/articles/0123456/hello-world",
		},
		{
			"Article without slug",
			OutboxObject{
				APTypeColumn: "Article",
				PublicID:     publicID,
				ObjectData:   data,
				APIDColumn:   objectURL,
			},
			objectURL,
		},
		{
			"Article with empty slug",
			OutboxObject{
				APTypeColumn: "Article",
				Slug:         &emptySlug,
				PublicID:     publicID,
				ObjectData:   data,
				APIDColumn:   objectURL,
			},
			objectURL,
		},
		{
			"Article with a public ID shorter than 7",
			OutboxObject{
				APTypeColumn: "Article",
				Slug:         &slug,
				PublicID:     "01234",
				ObjectData:   data,
				APIDColumn:   objectURL,
			},
			mediaBaseURL + "/articles/01234/hello-world",
		},
		{
			"Article without public ID",
			OutboxObject{
				APTypeColumn: "Article",
				Slug:         &slug,
				ObjectData:   data,
				APIDColumn:   objectURL,
			},
			objectURL,
		},
		{
			"Note with slug",
			OutboxObject{
				APTypeColumn: "Note",
				Slug:         &slug,
				PublicID:     publicID,
				ObjectData:   data,
				APIDColumn:   objectURL,
			},
			objectURL,
		},
		{
			"url of the object",
			OutboxObject{
				APTypeColumn: "Note",
				APIDColumn:   objectURL,
				ObjectData:   ObjectData{"id": objectURL, "url": "https://me.example/notes/1"},
			},
			"https://me.example/notes/1",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.object.URL()
			if err != nil {
				t.Fatalf("want: OutboxObject.URL() returns no error; got: %v", err)
			}
			if got != tt.want {
				t.Errorf("want: OutboxObject.URL() returns %q; got: %q", tt.want, got)
			}
		})
	}
}

func TestRelatesToAnyboxObject(t *testing.T) {
	inboxID, outboxID := int64(1), int64(2)
	inbox, outbox := &InboxObject{ID: inboxID}, &OutboxObject{ID: outboxID}

	tests := []struct {
		name          string
		inboxID       *int64
		outboxID      *int64
		relatedInbox  *InboxObject
		relatedOutbox *OutboxObject
		want          AnyboxObject
	}{
		{"inbox object", &inboxID, nil, inbox, nil, inbox},
		{"outbox object", nil, &outboxID, nil, outbox, outbox},
		{"inbox ID comes first", &inboxID, &outboxID, inbox, outbox, inbox},
		{"inbox object not loaded", &inboxID, &outboxID, nil, outbox, nil},
		{"outbox object not loaded", nil, &outboxID, nil, nil, nil},
		{"no ID", nil, nil, nil, nil, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			objects := map[string]AnyboxObject{
				"InboxObject": &InboxObject{
					RelatesToInboxObjectID:  tt.inboxID,
					RelatesToOutboxObjectID: tt.outboxID,
					RelatesToInboxObject:    tt.relatedInbox,
					RelatesToOutboxObject:   tt.relatedOutbox,
				},
				"OutboxObject": &OutboxObject{
					RelatesToInboxObjectID:  tt.inboxID,
					RelatesToOutboxObjectID: tt.outboxID,
					RelatesToInboxObject:    tt.relatedInbox,
					RelatesToOutboxObject:   tt.relatedOutbox,
				},
			}
			for typeName, object := range objects {
				// A nil want also refuses a nil pointer in the interface.
				if got := object.RelatesToAnyboxObject(); got != tt.want {
					t.Errorf("want: %s.RelatesToAnyboxObject() returns %T(%p); got: %T(%p)",
						typeName, tt.want, tt.want, got, got)
				}
			}
		})
	}
}

func TestOutgoingActivityAnyboxObject(t *testing.T) {
	id := int64(1)
	inbox, outbox := &InboxObject{ID: id}, &OutboxObject{ID: id}

	tests := []struct {
		name     string
		activity OutgoingActivity
		want     AnyboxObject
	}{
		{"outbox object", OutgoingActivity{OutboxObjectID: &id, OutboxObject: outbox}, outbox},
		{"inbox object", OutgoingActivity{InboxObjectID: &id, InboxObject: inbox}, inbox},
		{
			"outbox ID comes first",
			OutgoingActivity{OutboxObjectID: &id, OutboxObject: outbox, InboxObjectID: &id, InboxObject: inbox},
			outbox,
		},
		{"outbox object not loaded", OutgoingActivity{OutboxObjectID: &id}, nil},
		{"inbox object not loaded", OutgoingActivity{InboxObjectID: &id}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.activity.AnyboxObject(); got != tt.want {
				t.Errorf("want: OutgoingActivity.AnyboxObject() returns %T(%p); got: %T(%p)",
					tt.want, tt.want, got, got)
			}
		})
	}
}

func TestOutgoingActivityAnyboxObjectWithoutIDPanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("want: OutgoingActivity.AnyboxObject() panics without an ID; got: no panic")
		}
	}()
	(&OutgoingActivity{}).AnyboxObject()
}

func TestUploadIsImage(t *testing.T) {
	tests := []struct {
		contentType string
		want        bool
	}{
		{"image/png", true},
		{"image/svg+xml", true},
		{"video/mp4", false},
		{"application/octet-stream", false},
		{"", false},
	}
	for _, tt := range tests {
		t.Run(tt.contentType, func(t *testing.T) {
			upload := &Upload{ContentType: tt.contentType}
			if got := upload.IsImage(); got != tt.want {
				t.Errorf("want: Upload{ContentType: %q}.IsImage() returns %v; got: %v", tt.contentType, tt.want, got)
			}
		})
	}
}

func TestWebmentionAsFacepileItem(t *testing.T) {
	const (
		source = "https://blog.example/post"
		photo  = "https://blog.example/me.png"
	)
	author := map[string]any{
		"type": []any{"h-card"},
		"properties": map[string]any{
			"name":  []any{"Ann"},
			"photo": []any{photo},
		},
	}
	entry := map[string]any{
		"type":       []any{"h-entry"},
		"properties": map[string]any{"author": []any{author}},
	}
	face := &webmention.Webmention{ActorIconURL: photo, ActorName: "Ann", URL: source}

	tests := []struct {
		name         string
		microformats map[string]any
		want         *webmention.Webmention
	}{
		{"nil microformats", nil, nil},
		{"empty microformats", map[string]any{}, nil},
		{"no items", map[string]any{"rels": map[string]any{}}, nil},
		{"items is not a list", map[string]any{"items": "x"}, nil},
		{"item is not an object", map[string]any{"items": []any{"x"}}, nil},
		{
			"h-entry without author",
			map[string]any{"items": []any{map[string]any{
				"type":       []any{"h-entry"},
				"properties": map[string]any{},
			}}},
			nil,
		},
		{"h-entry", map[string]any{"items": []any{entry}}, face},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := &Webmention{ID: 1, Source: source, SourceMicroformats: tt.microformats}
			got := m.AsFacepileItem()
			// ReceivedAt is the time of the call.
			ignore := cmpopts.IgnoreFields(webmention.Webmention{}, "ReceivedAt")
			if diff := cmp.Diff(tt.want, got, ignore); diff != "" {
				t.Errorf("Webmention.AsFacepileItem() returned diff (-want,+got):\n%s", diff)
			}
		})
	}
}

func TestActorBaseActorMethods(t *testing.T) {
	handle := "@zoe@remote.test"
	object := ActorObject{"id": "https://other.example/u", "type": "Service"}
	actor := &Actor{
		APIDColumn:   "https://Remote.TEST:8443/users/zoe",
		ActorObject:  object,
		APTypeColumn: "Person",
		HandleColumn: &handle,
	}

	tests := []struct {
		method string
		got    any
		want   any
	}{
		{"APID", actor.APID(), "https://Remote.TEST:8443/users/zoe"},
		{"APType", actor.APType(), "Person"},
		{"Handle", actor.Handle(), handle},
		{"Server", actor.Server(), "remote.test"},
		{"IsFromDB", actor.IsFromDB(), true},
		{"APActor", actor.APActor(), RawObject(object)},
	}
	for _, tt := range tests {
		t.Run(tt.method, func(t *testing.T) {
			if diff := cmp.Diff(tt.want, tt.got); diff != "" {
				t.Errorf("Actor.%s() returned diff (-want,+got):\n%s", tt.method, diff)
			}
		})
	}
}

func TestActorServerWithoutHost(t *testing.T) {
	tests := []struct {
		name string
		apID string
	}{
		{"no authority", "urn:actor:zoe"},
		{"does not parse", "https://[remote.test/users/zoe"},
		{"empty", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			actor := &Actor{APIDColumn: tt.apID}
			if got := actor.Server(); got != "" {
				t.Errorf("want: Actor{APIDColumn: %q}.Server() returns %q; got: %q", tt.apID, "", got)
			}
		})
	}
}

func TestSavedObjectsReadTheColumns(t *testing.T) {
	// Each value of the object differs from its column.
	data := ObjectData{
		"id":        "https://object.example/id",
		"type":      "Question",
		"context":   "https://object.example/context",
		"published": "2001-01-01T00:00:00Z",
		"object":    "https://object.example/object",
		"actor":     "https://object.example/actor",
	}
	apContext, activityObject := "https://column.example/context", "https://column.example/object"
	published := time.Date(2024, time.January, 2, 3, 4, 5, 0, time.UTC)
	ogMeta := []map[string]any{{"url": "https://column.example/og"}}
	const (
		apID    = "https://column.example/id"
		actorID = "https://column.example/actor"
	)
	inbox := &InboxObject{
		APTypeColumn:             "Note",
		APIDColumn:               apID,
		APActorIDColumn:          actorID,
		APContextColumn:          &apContext,
		APPublishedAtColumn:      published,
		ObjectData:               data,
		ActivityObjectAPIDColumn: &activityObject,
		VisibilityColumn:         VisibilityDirect,
		OGMetaColumn:             ogMeta,
	}
	outbox := &OutboxObject{
		APTypeColumn:             "Note",
		APIDColumn:               apID,
		APContextColumn:          &apContext,
		APPublishedAtColumn:      published,
		ObjectData:               data,
		ActivityObjectAPIDColumn: &activityObject,
		VisibilityColumn:         VisibilityDirect,
		OGMetaColumn:             ogMeta,
	}

	tests := []struct {
		name       string
		object     BaseObject
		fromInbox  bool
		fromOutbox bool
	}{
		{"InboxObject", inbox, true, false},
		{"OutboxObject", outbox, false, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o := tt.object
			apType, err := o.APType()
			if err != nil {
				t.Errorf("want: %s.APType() returns no error; got: %v", tt.name, err)
			}
			gotID, err := o.APID()
			if err != nil {
				t.Errorf("want: %s.APID() returns no error; got: %v", tt.name, err)
			}
			gotContext, err := o.APContext()
			if err != nil {
				t.Errorf("want: %s.APContext() returns no error; got: %v", tt.name, err)
			}
			gotPublished, ok, err := o.APPublishedAt()
			if err != nil {
				t.Errorf("want: %s.APPublishedAt() returns no error; got: %v", tt.name, err)
			}
			gotActivityObject, err := o.ActivityObjectAPID()
			if err != nil {
				t.Errorf("want: %s.ActivityObjectAPID() returns no error; got: %v", tt.name, err)
			}

			values := []struct {
				method    string
				want, got any
			}{
				{"APType", "Note", apType},
				{"APID", apID, gotID},
				{"APContext", &apContext, gotContext},
				{"APPublishedAt", published, gotPublished},
				{"APPublishedAt (found)", true, ok},
				{"ActivityObjectAPID", &activityObject, gotActivityObject},
				{"Visibility", VisibilityDirect, o.Visibility()},
				{"OGMeta", ogMeta, o.OGMeta()},
				{"APObject", RawObject(data), o.APObject()},
				{"IsFromDB", true, o.IsFromDB()},
				{"IsFromInbox", tt.fromInbox, o.IsFromInbox()},
				{"IsFromOutbox", tt.fromOutbox, o.IsFromOutbox()},
			}
			for _, v := range values {
				if diff := cmp.Diff(v.want, v.got); diff != "" {
					t.Errorf("%s.%s() returned diff (-want,+got):\n%s", tt.name, v.method, diff)
				}
			}
		})
	}

	t.Run("InboxObject actor ID", func(t *testing.T) {
		got, err := inbox.APActorID()
		if err != nil {
			t.Fatalf("want: InboxObject.APActorID() returns no error; got: %v", err)
		}
		if got != actorID {
			t.Errorf("want: InboxObject.APActorID() returns %q; got: %q", actorID, got)
		}
	})
}

func TestOneActorOrNil(t *testing.T) {
	tests := []struct {
		name string
		// objects are the actors in the database, all with the handle remoteActorHandle.
		objects []RawObject
		// wantFirst tells if the result is the actor of the first object. Else it is nil.
		wantFirst bool
		wantErr   bool
	}{
		{name: "no actor"},
		{name: "one actor", objects: []RawObject{remoteActorObject(nil)}, wantFirst: true},
		{
			// The handle column has no unique index, so two actors can have one handle.
			name: "two actors",
			objects: []RawObject{
				remoteActorObject(nil),
				remoteActorObject(RawObject{"id": "https://remote.test/users/alice2"}),
			},
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			testdb.Open(t)
			s := newTestSession(t)
			var saved []*Actor
			for _, object := range tt.objects {
				actor := savedActor(t, object, 0)
				insertAndCommit(t, s, actor)
				saved = append(saved, actor)
			}

			got, err := oneActorOrNil(s.Query(context.Background(),
				selectActor+"WHERE actor.handle = ?", remoteActorHandle))

			if tt.wantErr {
				if err == nil {
					t.Errorf("want: oneActorOrNil() returns an error; got: nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("want: oneActorOrNil() returns no error; got: %v", err)
			}
			var want *Actor
			if tt.wantFirst {
				want = saved[0]
			}
			if diff := cmp.Diff(want, got); diff != "" {
				t.Errorf("oneActorOrNil() returned diff (-want,+got):\n%s", diff)
			}
		})
	}
}
