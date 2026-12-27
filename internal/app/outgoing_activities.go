// Translated from app/outgoing_activities.py.

package app

import (
	"context"
	"errors"
	"fmt"

	"github.com/nevkontakte/microblog.go/internal/database"
)

// NewOutgoingActivityOptions gives the activity that a new OutgoingActivity delivers. Set
// exactly one of OutboxObjectID and InboxObjectID.
type NewOutgoingActivityOptions struct {
	// OutboxObjectID is the ID of the OutboxObject to deliver, or nil.
	OutboxObjectID *int64
	// InboxObjectID is the ID of the InboxObject to forward, or nil.
	InboxObjectID *int64
	// WebmentionTarget is the URL that receives a Webmention for the outbox object, or
	// nil. The outbox object is the source of the Webmention.
	WebmentionTarget *string
}

// NewOutgoingActivity adds a delivery of an activity to recipient, and returns the new row
// with the values of the database. recipient is the URL of an inbox, or the target of a
// Webmention. It flushes the session, and does not commit.
//
// It returns an error when opts references no activity or both activities, or when
// opts.WebmentionTarget is set without opts.OutboxObjectID, and the errors of the
// database.
func NewOutgoingActivity(
	ctx context.Context, dbSession *database.Session, recipient string,
	opts NewOutgoingActivityOptions,
) (*OutgoingActivity, error) {
	if opts.OutboxObjectID == nil && opts.InboxObjectID == nil {
		return nil, errors.New("Must reference at least one inbox/outbox activity")
	}
	if opts.WebmentionTarget != nil && *opts.WebmentionTarget != "" && opts.OutboxObjectID == nil {
		return nil, errors.New("Webmentions must reference an outbox activity")
	}
	if opts.OutboxObjectID != nil && *opts.OutboxObjectID != 0 &&
		opts.InboxObjectID != nil && *opts.InboxObjectID != 0 {
		return nil, errors.New("Cannot reference both inbox/outbox activities")
	}

	outgoingActivity := &OutgoingActivity{
		Recipient:        recipient,
		OutboxObjectID:   opts.OutboxObjectID,
		InboxObjectID:    opts.InboxObjectID,
		WebmentionTarget: opts.WebmentionTarget,
	}

	if err := dbSession.Insert(ctx, outgoingActivity); err != nil {
		return nil, fmt.Errorf("insert the delivery to %s: %w", recipient, err)
	}
	// The refresh of the original.
	refreshed := &OutgoingActivity{}
	err := dbSession.QueryRow(ctx, outgoingActivityDest(refreshed),
		selectOutgoingActivity+"WHERE outgoing_activity.id = ?", outgoingActivity.ID)
	if err != nil {
		return nil, fmt.Errorf("reload the delivery %d: %w", outgoingActivity.ID, err)
	}
	return refreshed, nil
}

// PORT STATUS: confidence=medium todos=0
