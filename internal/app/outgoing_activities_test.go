// Tests of app/outgoing_activities.py, translated in outgoing_activities.go. The tests
// whose comment names a test are the tests of tests/test_process_outgoing_activities.py.

package app

import (
	"context"
	"fmt"
	"testing"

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
