// Tests of app/outgoing_activities.py, translated in outgoing_activities.go. The tests
// whose comment names a test are the tests of tests/test_process_outgoing_activities.py.

package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/nevkontakte/microblog.go/internal/database"
	"github.com/nevkontakte/microblog.go/internal/testserver"
)

// The URLs that receive the deliveries. The proxy refuses https, so they are http.
const (
	deliveryInboxURL        = "http://remote.test/users/alice/inbox"
	deliveryInboxRoute      = "remote.test/users/alice/inbox"
	deliveryWebmentionURL   = "http://remote.test/webmention"
	deliveryWebmentionRoute = "remote.test/webmention"
)

// openDeliveries sets up an instance that can sign and send a delivery, and saves a Follow
// of the remote actor in the outbox, which is the object of the deliveries.
func openDeliveries(t testing.TB) (*database.Session, *OutboxObject) {
	t.Helper()
	s, _ := openBoxes(t)
	setHTTPSig(t)
	follow := outboxRow(localActivity("Follow", "follow", remoteActorID))
	insertAndCommit(t, s, follow)
	return s, follow
}

// processNext fetches the next delivery, which must exist, and processes it.
func processNext(t testing.TB, s *database.Session) {
	t.Helper()
	ctx := context.Background()
	next, err := FetchNextOutgoingActivity(ctx, s)
	if err != nil {
		t.Fatalf("want: FetchNextOutgoingActivity() returns no error; got: %v", err)
	}
	if next == nil {
		t.Fatalf("want: FetchNextOutgoingActivity() returns a delivery; got: nil")
	}
	if err := ProcessNextOutgoingActivity(ctx, s, next); err != nil {
		t.Fatalf("want: ProcessNextOutgoingActivity() returns no error; got: %v", err)
	}
}

// committedDelivery reads the delivery id in a new session, so it sees only committed
// values.
func committedDelivery(t testing.TB, id int64) *OutgoingActivity {
	t.Helper()
	delivery := &OutgoingActivity{}
	err := newTestSession(t).QueryRow(context.Background(), outgoingActivityDest(delivery),
		selectOutgoingActivity+"WHERE outgoing_activity.id = ?", id)
	if err != nil {
		t.Fatalf("want: QueryRow() of the delivery %d returns no error; got: %v", id, err)
	}
	return delivery
}

// deliveryResult is the part of a processed delivery that the tests compare.
type deliveryResult struct {
	IsSent    bool
	IsErrored bool
	Tries     int64
	// StatusCode is 0 and Response is "" where the row has NULL.
	StatusCode int64
	Response   string
	HasError   bool
}

// checkResult compares the committed delivery id with want.
func checkResult(t testing.TB, id int64, want deliveryResult) {
	t.Helper()
	row := committedDelivery(t, id)
	got := deliveryResult{
		IsSent: row.IsSent, IsErrored: row.IsErrored, Tries: row.Tries, HasError: row.Error != nil,
	}
	if row.LastStatusCode != nil {
		got.StatusCode = *row.LastStatusCode
	}
	if row.LastResponse != nil {
		got.Response = *row.LastResponse
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("ProcessNextOutgoingActivity() result returned diff (-want,+got):\n%s", diff)
	}
}

// checkBetween checks that got, a time that the call returned or stored, is in the range
// from earliest to latest. The range has a margin of one microsecond at its start, because
// the database drops the nanoseconds.
func checkBetween(t testing.TB, call string, got *time.Time, earliest, latest time.Time) {
	t.Helper()
	if got == nil || got.Before(earliest.Add(-time.Microsecond)) || got.After(latest) {
		t.Errorf("want: %s gives a time from %v to %v; got: %v", call, earliest, latest, got)
	}
}

// test_new_outgoing_activity
func TestNewOutgoingActivity(t *testing.T) {
	s, follow := openDeliveries(t)
	ctx := context.Background()

	got, err := NewOutgoingActivity(ctx, s, deliveryInboxURL, NewOutgoingActivityOptions{
		OutboxObjectID: &follow.ID,
	})
	if err != nil {
		t.Fatalf("want: NewOutgoingActivity(%q) returns no error; got: %v", deliveryInboxURL, err)
	}
	if err := s.Commit(ctx); err != nil {
		t.Fatalf("want: Session.Commit() of the delivery returns no error; got: %v", err)
	}

	checkCommitted(t,
		"SELECT id || ' ' || recipient || ' ' || outbox_object_id FROM outgoing_activity",
		fmt.Sprintf("%d %s %d", got.ID, deliveryInboxURL, follow.ID))
}

// test_process_next_outgoing_activity__no_next_activity
func TestFetchNextOutgoingActivityWithoutDeliveries(t *testing.T) {
	s, _ := openBoxes(t)

	got, err := FetchNextOutgoingActivity(context.Background(), s)
	if err != nil {
		t.Fatalf("want: FetchNextOutgoingActivity() returns no error; got: %v", err)
	}
	if got != nil {
		t.Errorf("want: FetchNextOutgoingActivity() returns nil; got: %+v", got)
	}
}

// test_process_next_outgoing_activity__server_200
func TestProcessNextOutgoingActivityServer200(t *testing.T) {
	s, follow := openDeliveries(t)
	proxy := testserver.NewProxy(t, map[string]testserver.Response{
		deliveryInboxRoute: {Status: http.StatusNoContent},
	})
	delivery := &OutgoingActivity{Recipient: deliveryInboxURL, OutboxObjectID: &follow.ID}
	insertAndCommit(t, s, delivery)

	processNext(t, s)

	if diff := cmp.Diff([]string{deliveryInboxURL}, proxy.Requests()); diff != "" {
		t.Errorf("ProcessNextOutgoingActivity() requests returned diff (-want,+got):\n%s", diff)
	}
	checkResult(t, delivery.ID, deliveryResult{IsSent: true, Tries: 1, StatusCode: 204})
}

// test_process_next_outgoing_activity__webmention
func TestProcessNextOutgoingActivityWebmention(t *testing.T) {
	s, follow := openDeliveries(t)
	proxy := testserver.NewProxy(t, map[string]testserver.Response{
		deliveryWebmentionRoute: {Status: http.StatusNoContent},
	})
	delivery := &OutgoingActivity{
		Recipient: deliveryWebmentionURL, OutboxObjectID: &follow.ID,
		WebmentionTarget: new("http://remote.test/post"),
	}
	insertAndCommit(t, s, delivery)

	processNext(t, s)

	if diff := cmp.Diff([]string{deliveryWebmentionURL}, proxy.Requests()); diff != "" {
		t.Errorf("ProcessNextOutgoingActivity() requests returned diff (-want,+got):\n%s", diff)
	}
	checkResult(t, delivery.ID, deliveryResult{IsSent: true, Tries: 1, StatusCode: 204})
}

// test_process_next_outgoing_activity__error_500
func TestProcessNextOutgoingActivityError500(t *testing.T) {
	s, follow := openDeliveries(t)
	proxy := testserver.NewProxy(t, map[string]testserver.Response{
		deliveryInboxRoute: {Status: http.StatusInternalServerError, Body: "oops"},
	})
	delivery := &OutgoingActivity{Recipient: deliveryInboxURL, OutboxObjectID: &follow.ID}
	insertAndCommit(t, s, delivery)

	processNext(t, s)

	if diff := cmp.Diff([]string{deliveryInboxURL}, proxy.Requests()); diff != "" {
		t.Errorf("ProcessNextOutgoingActivity() requests returned diff (-want,+got):\n%s", diff)
	}
	checkResult(t, delivery.ID, deliveryResult{
		Tries: 1, StatusCode: 500, Response: "oops", HasError: true,
	})
}

// test_process_next_outgoing_activity__errored
func TestProcessNextOutgoingActivityErrored(t *testing.T) {
	s, follow := openDeliveries(t)
	proxy := testserver.NewProxy(t, map[string]testserver.Response{
		deliveryInboxRoute: {Status: http.StatusInternalServerError, Body: "oops"},
	})
	delivery := &OutgoingActivity{
		Recipient: deliveryInboxURL, OutboxObjectID: &follow.ID, Tries: maxRetries - 1,
	}
	insertAndCommit(t, s, delivery)

	processNext(t, s)

	if diff := cmp.Diff([]string{deliveryInboxURL}, proxy.Requests()); diff != "" {
		t.Errorf("ProcessNextOutgoingActivity() requests returned diff (-want,+got):\n%s", diff)
	}
	checkResult(t, delivery.ID, deliveryResult{
		IsErrored: true, Tries: maxRetries, StatusCode: 500, Response: "oops", HasError: true,
	})
	// And it is skipped from processing.
	got, err := FetchNextOutgoingActivity(context.Background(), s)
	if err != nil {
		t.Fatalf("want: FetchNextOutgoingActivity() returns no error; got: %v", err)
	}
	if got != nil {
		t.Errorf("want: FetchNextOutgoingActivity() skips the errored delivery; got: %+v", got)
	}
}

// test_process_next_outgoing_activity__connect_error
func TestProcessNextOutgoingActivityConnectError(t *testing.T) {
	s, follow := openDeliveries(t)
	proxy := testserver.NewProxy(t, map[string]testserver.Response{
		deliveryInboxRoute: {Status: testserver.StatusAbort},
	})
	delivery := &OutgoingActivity{Recipient: deliveryInboxURL, OutboxObjectID: &follow.ID}
	insertAndCommit(t, s, delivery)

	processNext(t, s)

	if diff := cmp.Diff([]string{deliveryInboxURL}, proxy.Requests()); diff != "" {
		t.Errorf("ProcessNextOutgoingActivity() requests returned diff (-want,+got):\n%s", diff)
	}
	checkResult(t, delivery.ID, deliveryResult{Tries: 1, HasError: true})
}

func TestProcessNextOutgoingActivityStatus(t *testing.T) {
	tests := []struct {
		name       string
		status     int
		retryAfter string
		// wantErrored is true when there is no other try. Else wantWait is the time from
		// the try to the next one.
		wantErrored bool
		wantWait    time.Duration
	}{
		{name: "429 with Retry-After", status: 429, retryAfter: "120", wantWait: 2 * time.Minute},
		{name: "429 without Retry-After", status: 429, wantWait: 2 * time.Second},
		{name: "401", status: 401, wantWait: 2 * time.Second},
		{name: "other 4xx", status: 403, wantErrored: true},
		{name: "5xx", status: 502, wantWait: 2 * time.Second},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, follow := openDeliveries(t)
			response := testserver.Response{Status: tt.status, Body: "no"}
			if tt.retryAfter != "" {
				response.Header = http.Header{"Retry-After": {tt.retryAfter}}
			}
			testserver.NewProxy(t, map[string]testserver.Response{deliveryInboxRoute: response})
			delivery := &OutgoingActivity{Recipient: deliveryInboxURL, OutboxObjectID: &follow.ID}
			insertAndCommit(t, s, delivery)

			before := time.Now()
			processNext(t, s)
			after := time.Now()

			checkResult(t, delivery.ID, deliveryResult{
				IsErrored: tt.wantErrored, Tries: 1, StatusCode: int64(tt.status), Response: "no",
				HasError: true,
			})
			got := committedDelivery(t, delivery.ID).NextTry
			if tt.wantErrored {
				if got != nil {
					t.Errorf("want: ProcessNextOutgoingActivity() sets no next try for %d; got: %v",
						tt.status, got)
				}
				return
			}
			checkBetween(t, "ProcessNextOutgoingActivity()", got,
				before.Add(tt.wantWait), after.Add(tt.wantWait))
		})
	}
}

// setSigning gives the test the LD signature key of the local actor, an empty cache of
// signed payloads and the captured JSON-LD contexts. Call it after openDeliveries, which
// makes the key file.
func setSigning(t testing.TB) {
	t.Helper()
	setCapturedContexts(t)
	oldKey, oldCache := outgoingKey, ldSigCache
	t.Cleanup(func() { outgoingKey, ldSigCache = oldKey, oldCache })
	ldSigCache = NewTTLCache[string, RawObject](5, 5*time.Minute, time.Now)
	if err := InitOutgoingActivities(); err != nil {
		t.Fatalf("want: InitOutgoingActivities() returns no error; got: %v", err)
	}
}

// deliverBody queues a delivery of object to the path /inbox of srv, processes it and
// returns the body that srv got.
func deliverBody(
	t testing.TB, s *database.Session, srv *testserver.Server, object *OutboxObject,
) string {
	t.Helper()
	insertAndCommit(t, s, &OutgoingActivity{Recipient: srv.URL("/inbox"), OutboxObjectID: &object.ID})
	processNext(t, s)

	bodies := srv.Bodies()
	if len(bodies) == 0 {
		t.Fatalf("want: ProcessNextOutgoingActivity() sends a request; got: none")
	}
	return bodies[len(bodies)-1]
}

// newInbox starts a server that accepts each delivery to its path /inbox.
func newInbox(t testing.TB) *testserver.Server {
	t.Helper()
	return testserver.New(t, map[string]testserver.Response{"/inbox": {Status: http.StatusNoContent}})
}

// decodeBody returns the JSON object of the body of a delivery.
func decodeBody(t testing.TB, body string) RawObject {
	t.Helper()
	var payload RawObject
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		t.Fatalf("want: json.Unmarshal(%s) returns no error; got: %v", body, err)
	}
	return payload
}

func TestProcessNextOutgoingActivitySignsAPublicCreate(t *testing.T) {
	s, _ := openDeliveries(t)
	setSigning(t)
	setKeyCache(t)
	keyCache.Put(outgoingKey.KeyID(), outgoingKey)
	note := saveLocalNote(t, s)

	payload := decodeBody(t, deliverBody(t, s, newInbox(t), note))

	signature, ok := asObject(payload["signature"])
	if !ok || signature["type"] != "RsaSignature2017" {
		t.Fatalf("want: ProcessNextOutgoingActivity() sends an RsaSignature2017 signature; got: %v",
			payload["signature"])
	}
	verified, err := VerifySignature(context.Background(), s, payload)
	if err != nil {
		t.Fatalf("want: VerifySignature() of the delivery returns no error; got: %v", err)
	}
	if !verified {
		t.Errorf("want: VerifySignature() of the delivery returns true; got: false")
	}
}

func TestProcessNextOutgoingActivityReusesTheSignedPayload(t *testing.T) {
	s, _ := openDeliveries(t)
	setSigning(t)
	note := saveLocalNote(t, s)
	inbox := newInbox(t)

	first := deliverBody(t, s, inbox, note)
	// A new signature of the same object in the same second has the same bytes, so change
	// the object to see that the payload comes from the cache.
	note.ObjectData["content"] = "<p>Changed</p>"
	if err := s.Update(context.Background(), note, "ap_object"); err != nil {
		t.Fatalf("want: Session.Update() of the note returns no error; got: %v", err)
	}
	second := deliverBody(t, s, inbox, note)

	if diff := cmp.Diff(first, second); diff != "" {
		t.Errorf("ProcessNextOutgoingActivity() second body returned diff (-want,+got):\n%s", diff)
	}
}

func TestProcessNextOutgoingActivityDoesNotSignANonPublicCreate(t *testing.T) {
	s, _ := openDeliveries(t)
	setSigning(t)
	note := outboxRow(noteObject(localNoteID, mediaBaseURL, localThreadID, nil))
	note.VisibilityColumn = VisibilityUnlisted
	insertAndCommit(t, s, note)

	payload := decodeBody(t, deliverBody(t, s, newInbox(t), note))

	if payload["type"] != "Create" || payload["signature"] != nil {
		t.Errorf("want: ProcessNextOutgoingActivity() sends a Create without a signature; got: %v",
			payload)
	}
}

// The expected values of the dates and of the values that are not a time come from
// email.utils.mktime_tz(email.utils.parsedate_tz(value)) in Python.
func TestParseRetryAfter(t *testing.T) {
	date := time.Date(2015, time.October, 21, 7, 28, 0, 0, time.UTC)
	tests := []struct {
		name  string
		value string
		// wantWait is the time from the call to the result, for a number of seconds.
		wantWait time.Duration
		// wantDate is the time of the result, for a date.
		wantDate time.Time
		// wantErr is a part of the text of the error. When wantWait, wantDate and wantErr
		// are all zero, the result is nil.
		wantErr string
	}{
		{name: "seconds", value: " 120 ", wantWait: 2 * time.Minute},
		{name: "date with GMT", value: "Wed, 21 Oct 2015 07:28:00 GMT", wantDate: date},
		{name: "date with a numeric zone", value: "Wed, 21 Oct 2015 09:28:00 +0200", wantDate: date},
		{name: "date with UT", value: "Wed, 21 Oct 2015 07:28:00 UT", wantDate: date},
		{name: "date with UTC", value: "Wed, 21 Oct 2015 07:28:00 UTC", wantDate: date},
		{name: "date with no zone", value: "Wed, 21 Oct 2015 07:28:00", wantDate: date},
		{name: "large number that is not an integer", value: "99999999999999999999x"},
		{name: "garbage", value: "soon"},
		{
			name: "integer too large for an int", value: "99999999999999999999",
			wantErr: "value out of range",
		},
		{
			name: "time after the year 9999", value: "999999999999",
			wantErr: "date value out of range",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			before := time.Now()
			got, err := parseRetryAfter(tt.value)
			after := time.Now()

			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Errorf("want: parseRetryAfter(%q) returns an error with %q; got: %v",
						tt.value, tt.wantErr, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("want: parseRetryAfter(%q) returns no error; got: %v", tt.value, err)
			}
			call := fmt.Sprintf("parseRetryAfter(%q)", tt.value)
			switch {
			case tt.wantWait != 0:
				checkBetween(t, call, got, before.Add(tt.wantWait), after.Add(tt.wantWait))
			case !tt.wantDate.IsZero():
				// The function adds a whole number of seconds to the time of a second look at
				// the clock, so the result can be late by the fraction and the time between.
				checkBetween(t, call, got, tt.wantDate, tt.wantDate.Add(time.Second+after.Sub(before)))
			case got != nil:
				t.Errorf("want: %s returns nil; got: %v", call, got)
			}
		})
	}
}

func TestSetNextTry(t *testing.T) {
	given := time.Date(2030, time.January, 1, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		name    string
		tries   int64
		nextTry *time.Time
		// wantBackoff is the time from the call to the next try, when the call computes it.
		wantBackoff time.Duration
		// wantNextTry is the next try when wantBackoff is 0.
		wantNextTry *time.Time
		wantErrored bool
	}{
		{name: "backoff", tries: 3, wantBackoff: 8 * time.Second},
		{name: "given time", tries: 3, nextTry: &given, wantNextTry: &given},
		{name: "last try", tries: maxRetries, nextTry: &given, wantErrored: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			previous := given.Add(-time.Hour)
			delivery := &OutgoingActivity{Tries: tt.tries, NextTry: &previous}

			before := time.Now()
			setNextTry(delivery, tt.nextTry)
			after := time.Now()

			if delivery.IsErrored != tt.wantErrored {
				t.Errorf("want: setNextTry() with %d tries sets IsErrored %v; got: %v",
					tt.tries, tt.wantErrored, delivery.IsErrored)
			}
			if tt.wantBackoff != 0 {
				checkBetween(t, "setNextTry()", delivery.NextTry,
					before.Add(tt.wantBackoff), after.Add(tt.wantBackoff))
				return
			}
			if diff := cmp.Diff(tt.wantNextTry, delivery.NextTry); diff != "" {
				t.Errorf("setNextTry() NextTry returned diff (-want,+got):\n%s", diff)
			}
		})
	}
}
