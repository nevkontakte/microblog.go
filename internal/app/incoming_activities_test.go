// Tests of app/incoming_activities.py, translated in incoming_activities.go.

package app

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/nevkontakte/microblog.go/internal/database"
	"github.com/nevkontakte/microblog.go/internal/database/testdb"
)

// openIncoming makes an empty database and a session of it.
func openIncoming(t testing.TB) *database.Session {
	t.Helper()
	testdb.Open(t)
	return newTestSession(t)
}

// committedIncoming reads the received activity id in a new session, so it sees only
// committed values.
func committedIncoming(t testing.TB, id int64) *IncomingActivity {
	t.Helper()
	row := &IncomingActivity{}
	err := newTestSession(t).QueryRow(context.Background(), incomingActivityDest(row),
		selectIncomingActivity+"WHERE incoming_activity.id = ?", id)
	if err != nil {
		t.Fatalf("want: QueryRow() of the incoming activity %d returns no error; got: %v", id, err)
	}
	return row
}

// encodeObject returns object as JSON. A test compares two objects as JSON, because a
// nested object can be a RawObject, as in ASExtendedCtx, and is a map[string]any after a
// load from the database.
func encodeObject(t testing.TB, object RawObject) string {
	t.Helper()
	encoded, err := json.Marshal(object)
	if err != nil {
		t.Fatalf("want: json.Marshal(%v) returns no error; got: %v", object, err)
	}
	return string(encoded)
}

func TestNewAPIncomingActivity(t *testing.T) {
	const noteID = "https://remote.test/notes/1"
	tests := []struct {
		name   string
		object RawObject
		// wantID is the APID of the row. It is empty when wantHash is true or no row is made.
		wantID      string
		wantHash    bool
		wantDropped bool
		wantErr     bool
	}{
		{
			name:        "no id and no @context",
			object:      RawObject{"type": "Note", "content": "Hello"},
			wantDropped: true,
		},
		{
			name:     "no id",
			object:   RawObject{"@context": ASExtendedCtx, "type": "Note", "content": "Hello"},
			wantHash: true,
		},
		{
			name:     "actor with an id",
			object:   RawObject{"@context": ASExtendedCtx, "type": "Person", "id": remoteActorID},
			wantHash: true,
		},
		{name: "note with an id", object: RawObject{"type": "Note", "id": noteID}, wantID: noteID},
		{
			name:   "first type is not a string",
			object: RawObject{"type": []any{float64(5), "Person"}, "id": noteID},
			wantID: noteID,
		},
		{name: "no type", object: RawObject{"id": noteID}, wantErr: true},
		{name: "empty type list", object: RawObject{"type": []any{}, "id": noteID}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := openIncoming(t)
			setCapturedContexts(t)
			wantID := tt.wantID
			if tt.wantHash {
				hash, err := docHash(tt.object)
				if err != nil {
					t.Fatalf("want: docHash() returns no error; got: %v", err)
				}
				wantID = hash
			}

			got, err := NewAPIncomingActivity(context.Background(), s,
				HTTPSigInfo{SignedByAPActorID: new(bobID)}, tt.object)

			if (err != nil) != tt.wantErr {
				t.Fatalf("want: NewAPIncomingActivity() returns an error: %v; got: %v", tt.wantErr, err)
			}
			if tt.wantErr || tt.wantDropped {
				if got != nil {
					t.Errorf("want: NewAPIncomingActivity() returns nil; got: %+v", got)
				}
				checkCommitted(t, "SELECT id FROM incoming_activity")
				return
			}
			if got == nil {
				t.Fatalf("want: NewAPIncomingActivity() returns a row; got: nil")
			}
			row := committedIncoming(t, got.ID)
			if diff := cmp.Diff(new(bobID), row.SentByAPActorID); diff != "" {
				t.Errorf("NewAPIncomingActivity() sender returned diff (-want,+got):\n%s", diff)
			}
			if diff := cmp.Diff(&wantID, row.APID); diff != "" {
				t.Errorf("NewAPIncomingActivity() ap_id returned diff (-want,+got):\n%s", diff)
			}
			if diff := cmp.Diff(encodeObject(t, tt.object), encodeObject(t, row.APObject)); diff != "" {
				t.Errorf("NewAPIncomingActivity() ap_object returned diff (-want,+got):\n%s", diff)
			}
		})
	}
}

func TestSetIncomingNextTry(t *testing.T) {
	given := time.Date(2030, time.January, 1, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		name    string
		tries   int64
		nextTry *time.Time
		// wantNextTry is the given next try. When it is nil and wantErrored is false, the
		// function computes a time after the call.
		wantNextTry *time.Time
		wantErrored bool
	}{
		{name: "backoff", tries: incomingMaxRetries - 1},
		{name: "given time", tries: 1, nextTry: &given, wantNextTry: &given},
		{name: "last try", tries: incomingMaxRetries, nextTry: &given, wantErrored: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			previous := given.Add(-time.Hour)
			row := &IncomingActivity{Tries: tt.tries, NextTry: &previous}

			before := time.Now()
			setIncomingNextTry(row, tt.nextTry)

			if row.IsErrored != tt.wantErrored {
				t.Errorf("want: setIncomingNextTry() with %d tries sets IsErrored %v; got: %v",
					tt.tries, tt.wantErrored, row.IsErrored)
			}
			if tt.wantErrored || tt.wantNextTry != nil {
				if diff := cmp.Diff(tt.wantNextTry, row.NextTry); diff != "" {
					t.Errorf("setIncomingNextTry() NextTry returned diff (-want,+got):\n%s", diff)
				}
				return
			}
			if row.NextTry == nil || !row.NextTry.After(before) {
				t.Errorf("want: setIncomingNextTry() sets a next try after %v; got: %v",
					before, row.NextTry)
			}
		})
	}
}

func TestSetIncomingNextTryWithoutTries(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Errorf("want: setIncomingNextTry() with 0 tries panics; got: no panic")
		}
	}()

	setIncomingNextTry(&IncomingActivity{}, nil)
}

func TestFetchNextIncomingActivityWithoutDueRows(t *testing.T) {
	tests := []struct {
		name string
		rows []*IncomingActivity
	}{
		{name: "empty queue"},
		{
			name: "row that is not due",
			rows: []*IncomingActivity{{NextTry: new(time.Now().UTC().Add(time.Hour))}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := openIncoming(t)
			for _, row := range tt.rows {
				insertAndCommit(t, s, row)
			}

			got, err := FetchNextIncomingActivity(context.Background(), s)
			if err != nil {
				t.Fatalf("want: FetchNextIncomingActivity() returns no error; got: %v", err)
			}
			if got != nil {
				t.Errorf("want: FetchNextIncomingActivity() returns nil; got: %+v", got)
			}
		})
	}
}

func TestFetchNextIncomingActivity(t *testing.T) {
	s := openIncoming(t)
	ctx := context.Background()
	now := time.Now().UTC()
	// The rows that the function skips are due before the other rows.
	early := now.Add(-3 * time.Hour)
	insertAndCommit(t, s, &IncomingActivity{NextTry: &early, IsProcessed: true})
	insertAndCommit(t, s, &IncomingActivity{NextTry: &early, IsErrored: true})
	withoutNextTry := &IncomingActivity{}
	insertAndCommit(t, s, withoutNextTry)
	// Insert gives a nil next_try its default, so set NULL after it.
	withoutNextTry.NextTry = nil
	if err := s.Update(ctx, withoutNextTry, "next_try"); err != nil {
		t.Fatalf("want: Session.Update() of next_try returns no error; got: %v", err)
	}
	insertAndCommit(t, s, &IncomingActivity{NextTry: new(now.Add(-time.Hour))})
	want := &IncomingActivity{NextTry: new(now.Add(-2 * time.Hour))}
	insertAndCommit(t, s, want)

	got, err := FetchNextIncomingActivity(ctx, s)
	if err != nil {
		t.Fatalf("want: FetchNextIncomingActivity() returns no error; got: %v", err)
	}
	if got == nil || got.ID != want.ID {
		t.Errorf("want: FetchNextIncomingActivity() returns the row %d; got: %+v", want.ID, got)
	}
}

// queueIncoming saves a due received activity of sender and fetches it.
func queueIncoming(
	t testing.TB, s *database.Session, sender *string, object RawObject,
) *IncomingActivity {
	t.Helper()
	insertAndCommit(t, s, &IncomingActivity{
		SentByAPActorID: sender, APObject: object, NextTry: new(time.Now().UTC().Add(-time.Hour)),
	})
	row, err := FetchNextIncomingActivity(context.Background(), s)
	if err != nil {
		t.Fatalf("want: FetchNextIncomingActivity() returns no error; got: %v", err)
	}
	if row == nil {
		t.Fatalf("want: FetchNextIncomingActivity() returns a row; got: nil")
	}
	return row
}

func TestProcessNextIncomingActivity(t *testing.T) {
	tests := []struct {
		name   string
		sender *string
		object RawObject
		// wantError is the start of the error text of the row. It is empty for a row without
		// an error, which also keeps its next try.
		wantError     string
		wantProcessed bool
	}{
		{name: "no sender", object: RawObject{"type": "Note"}},
		{
			name:      "failed save",
			sender:    new(remoteActorID),
			object:    RawObject{"content": "no type"},
			wantError: "save the activity to the inbox: ",
		},
		{
			name:          "dropped activity",
			sender:        new(remoteActorID),
			object:        RawObject{"type": "Person", "id": bobID},
			wantProcessed: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := openIncoming(t)
			next := queueIncoming(t, s, tt.sender, tt.object)
			queuedNextTry := *next.NextTry

			before := time.Now()
			if err := ProcessNextIncomingActivity(context.Background(), s, next); err != nil {
				t.Fatalf("want: ProcessNextIncomingActivity() returns no error; got: %v", err)
			}

			row := committedIncoming(t, next.ID)
			if row.Tries != 1 || row.IsProcessed != tt.wantProcessed || row.IsErrored {
				t.Errorf("want: ProcessNextIncomingActivity() stores tries 1, processed %v, "+
					"errored false; got: %d, %v, %v",
					tt.wantProcessed, row.Tries, row.IsProcessed, row.IsErrored)
			}
			// The database drops the nanoseconds.
			if row.LastTry == nil || row.LastTry.Before(before.Add(-time.Microsecond)) {
				t.Errorf("want: ProcessNextIncomingActivity() stores a last try from %v; got: %v",
					before, row.LastTry)
			}
			if tt.wantError == "" {
				if row.Error != nil {
					t.Errorf("want: ProcessNextIncomingActivity() stores no error; got: %q", *row.Error)
				}
				if row.NextTry == nil || !row.NextTry.Equal(queuedNextTry.Truncate(time.Microsecond)) {
					t.Errorf("want: ProcessNextIncomingActivity() keeps the next try %v; got: %v",
						queuedNextTry, row.NextTry)
				}
				return
			}
			if row.Error == nil || !strings.HasPrefix(*row.Error, tt.wantError) {
				got := "NULL"
				if row.Error != nil {
					got = *row.Error
				}
				t.Errorf("want: ProcessNextIncomingActivity() stores an error that starts with %q; got: %q",
					tt.wantError, got)
			}
			if row.NextTry == nil || !row.NextTry.After(before) {
				t.Errorf("want: ProcessNextIncomingActivity() stores a next try after %v; got: %v",
					before, row.NextTry)
			}
		})
	}
}

// cancelOnWarning is a log handler that calls cancel at a warning.
type cancelOnWarning struct {
	slog.Handler
	cancel context.CancelFunc
}

// Enabled implements slog.Handler.
func (h cancelOnWarning) Enabled(_ context.Context, level slog.Level) bool {
	return level == slog.LevelWarn
}

// Handle implements slog.Handler.
func (h cancelOnWarning) Handle(context.Context, slog.Record) error {
	h.cancel()
	return nil
}

func TestProcessNextIncomingActivityCancelledDuringSave(t *testing.T) {
	s := openIncoming(t)
	// The save drops this actor payload with a warning, so the handler cancels ctx during
	// the save, with no network.
	next := queueIncoming(t, s, new(remoteActorID), RawObject{"type": "Person", "id": bobID})
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	// SetDefault also redirects the log package, and does not undo that.
	oldLogger, oldOutput, oldFlags := slog.Default(), log.Writer(), log.Flags()
	t.Cleanup(func() {
		slog.SetDefault(oldLogger)
		log.SetOutput(oldOutput)
		log.SetFlags(oldFlags)
	})
	slog.SetDefault(slog.New(cancelOnWarning{Handler: slog.DiscardHandler, cancel: cancel}))

	err := ProcessNextIncomingActivity(ctx, s, next)

	if !errors.Is(err, context.Canceled) {
		t.Errorf("want: ProcessNextIncomingActivity() returns context.Canceled; got: %v", err)
	}
	row := committedIncoming(t, next.ID)
	if row.Tries != 1 || row.IsProcessed || row.IsErrored || row.Error != nil {
		t.Errorf("want: ProcessNextIncomingActivity() stores only the try; got: %+v", row)
	}
}
