// Translated from app/outgoing_activities.py.

package app

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/nevkontakte/microblog.go/internal/database"
	"github.com/nevkontakte/microblog.go/internal/datetime"
)

// maxRetries is the number of tries after which a delivery is errored.
const maxRetries = 16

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

// parseRetryAfter returns the time that the value of a Retry-After header names. The value
// is a number of seconds, such as "120", or a date, such as
// "Wed, 21 Oct 2015 07:28:00 GMT". It returns nil and no error when the value is neither.
//
// It returns an error when the time is outside the years 1 to 9999, and when the number
// does not fit in an int.
func parseRetryAfter(retryAfter string) (*time.Time, error) {
	// Retry-After: 120
	// BUG(port): a number so large that the time is out of range raises OverflowError in an
	// except clause of the caller, so it stops the worker.
	trimmed := strings.TrimSpace(retryAfter)
	seconds, err := strconv.Atoi(trimmed)
	// Atoi reports ErrRange before it reads the rest of the string, so test that the value is
	// an integer at all.
	if _, isInt := new(big.Int).SetString(trimmed, 10); isInt && errors.Is(err, strconv.ErrRange) {
		return nil, fmt.Errorf("parse the Retry-After %q: %w", retryAfter, err)
	}
	if err != nil {
		// Retry-After: Wed, 21 Oct 2015 07:28:00 GMT
		date, err := http.ParseTime(retryAfter)
		if err != nil {
			date, err = time.Parse(time.RFC1123Z, retryAfter)
		}
		// parsedate_tz also reads a date with no zone, or with "UT" or "UTC", as UTC.
		for _, zone := range []string{"", " UT", " UTC"} {
			if err == nil {
				break
			}
			date, err = time.Parse("Mon, 02 Jan 2006 15:04:05"+zone, retryAfter)
		}
		if err != nil {
			return nil, nil
		}

		// int() of the original truncates the difference toward zero.
		seconds = int(float64(date.Unix()) - float64(time.Now().UnixNano())/float64(time.Second))
	}

	// A time.Duration holds only 292 years, so the sum uses Unix seconds. The limits are
	// those of the datetime of Python.
	now := datetime.Now()
	earliest := time.Date(1, time.January, 1, 0, 0, 0, 0, time.UTC).Unix() - now.Unix()
	latest := time.Date(9999, time.December, 31, 23, 59, 59, 0, time.UTC).Unix() - now.Unix()
	if int64(seconds) < earliest || int64(seconds) > latest {
		return nil, fmt.Errorf("add the Retry-After %q to now: date value out of range", retryAfter)
	}
	nextTry := time.Unix(now.Unix()+int64(seconds), int64(now.Nanosecond())).UTC()
	return &nextTry, nil
}

// expBackoff returns the time of the next try after tries tries: 2 s after the first one,
// and twice the last wait after each further one. tries is at least 1.
func expBackoff(tries int64) time.Time {
	backoff := 2 * (1 << (tries - 1)) * time.Second
	return datetime.Now().Add(backoff)
}

// setNextTry plans the next try of outgoingActivity, at nextTry, or with expBackoff when
// nextTry is nil. When the tries reach maxRetries, it sets IsErrored and no next try. It
// does not write to the database. It panics when outgoingActivity has no tries.
func setNextTry(outgoingActivity *OutgoingActivity, nextTry *time.Time) {
	if outgoingActivity.Tries == 0 {
		panic("Should never happen")
	}

	if outgoingActivity.Tries >= maxRetries {
		outgoingActivity.IsErrored = true
		outgoingActivity.NextTry = nil
	} else {
		if nextTry == nil {
			backoff := expBackoff(outgoingActivity.Tries)
			nextTry = &backoff
		}
		outgoingActivity.NextTry = nextTry
	}
}

// PORT STATUS: confidence=medium todos=0
