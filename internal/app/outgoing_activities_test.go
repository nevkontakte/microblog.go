// Tests of app/outgoing_activities.py, translated in outgoing_activities.go. The tests
// whose comment names a test are the tests of tests/test_process_outgoing_activities.py.

package app

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/nevkontakte/microblog.go/internal/database"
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
		wantNil  bool
	}{
		{name: "seconds", value: " 120 ", wantWait: 2 * time.Minute},
		{name: "date with GMT", value: "Wed, 21 Oct 2015 07:28:00 GMT", wantDate: date},
		{name: "date with a numeric zone", value: "Wed, 21 Oct 2015 09:28:00 +0200", wantDate: date},
		{name: "date with UT", value: "Wed, 21 Oct 2015 07:28:00 UT", wantDate: date},
		{name: "date with UTC", value: "Wed, 21 Oct 2015 07:28:00 UTC", wantDate: date},
		{name: "date with no zone", value: "Wed, 21 Oct 2015 07:28:00", wantDate: date},
		{name: "large number that is not an integer", value: "99999999999999999999x", wantNil: true},
		{name: "garbage", value: "soon", wantNil: true},
		{name: "wait longer than maxRetryAfter", value: "999999999999", wantWait: maxRetryAfter},
		{name: "integer too large for an int", value: "99999999999999999999", wantWait: maxRetryAfter},
		{
			name: "time before the year 1", value: "-99999999999999999999",
			wantDate: time.Date(1, time.January, 1, 0, 0, 0, 0, time.UTC),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			before := time.Now()
			got := parseRetryAfter(tt.value)
			after := time.Now()

			call := fmt.Sprintf("parseRetryAfter(%q)", tt.value)
			switch {
			case tt.wantNil:
				if got != nil {
					t.Errorf("want: %s returns nil; got: %v", call, got)
				}
			case tt.wantWait != 0:
				checkBetween(t, call, got, before.Add(tt.wantWait), after.Add(tt.wantWait))
			default:
				// The function adds a whole number of seconds to the time of a second look at
				// the clock, so the result can be late by the fraction and the time between.
				checkBetween(t, call, got, tt.wantDate, tt.wantDate.Add(time.Second+after.Sub(before)))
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
