// Translated from app/incoming_activities.py.

package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"slices"
	"time"

	"github.com/nevkontakte/microblog.go/internal/database"
	"github.com/nevkontakte/microblog.go/internal/datetime"
	"github.com/nevkontakte/microblog.go/internal/workers"
)

// incomingMaxRetries is the maximum number of tries of a received activity.
const incomingMaxRetries = 8

// selectIncomingActivity reads all the columns of a received activity. A query adds its
// WHERE clause, and scans a row into incomingActivityDest.
const selectIncomingActivity = `SELECT incoming_activity.id, incoming_activity.created_at,
	incoming_activity.webmention_source, incoming_activity.sent_by_ap_actor_id,
	incoming_activity.ap_id, incoming_activity.ap_object, incoming_activity.tries,
	incoming_activity.next_try, incoming_activity.last_try, incoming_activity.is_processed,
	incoming_activity.is_errored, incoming_activity.error
	FROM incoming_activity
`

// incomingActivityDest gives the scan destinations of a selectIncomingActivity row, which
// set the fields of a.
func incomingActivityDest(a *IncomingActivity) []any {
	return []any{
		&a.ID, database.Time(&a.CreatedAt), &a.WebmentionSource, &a.SentByAPActorID, &a.APID,
		database.JSON(&a.APObject), &a.Tries, database.NullTime(&a.NextTry),
		database.NullTime(&a.LastTry), &a.IsProcessed, &a.IsErrored, &a.Error,
	}
}

// NewAPIncomingActivity puts the ActivityPub object rawObject into the queue of the
// incoming worker, commits and returns the new row. httpsigInfo is the result of the check
// of the request that delivered the object. Its SignedByAPActorID becomes the sender of
// the row.
//
// The APID of the row is the "id" of rawObject. When rawObject has no "id", or is an actor,
// the APID is the hash of the JSON-LD document. Such an object without "@context" is
// dropped: the function then returns nil and no error.
//
// It returns an error when rawObject has an "id" but no "type" or an empty list of types.
// It also returns an error when the "id" is not usable or the hash fails, and the errors
// of the database.
func NewAPIncomingActivity(
	ctx context.Context, dbSession *database.Session, httpsigInfo HTTPSigInfo,
	rawObject RawObject,
) (*IncomingActivity, error) {
	_, hasID := rawObject["id"]
	isActor := false
	if hasID {
		// BUG(port): an object with an "id" and no "type", or an empty list of types,
		// makes the original fail with a 500.
		rawType, ok := rawObject["type"]
		if !ok {
			return nil, fmt.Errorf("no type in the received object %v", rawObject)
		}
		types := AsList(rawType)
		if len(types) == 0 {
			return nil, fmt.Errorf("empty type list in the received object %v", rawObject)
		}
		// A first type that is not a string is not an actor, as in the original.
		apType, isString := types[0].(string)
		isActor = isString && slices.Contains(ActorTypes, apType)
	}

	var apID string
	if !hasID || isActor {
		if _, ok := rawObject["@context"]; !ok {
			slog.WarnContext(ctx, fmt.Sprintf("Dropping invalid object: %v", rawObject))
			return nil, nil
		}
		// This is a transient object, Build the JSON LD hash as the ID
		hash, err := docHash(rawObject)
		if err != nil {
			return nil, fmt.Errorf("hash the transient object: %w", err)
		}
		apID = hash
	} else {
		id, err := GetID(rawObject)
		if err != nil {
			return nil, fmt.Errorf("get the ID of the received object: %w", err)
		}
		apID = id
	}

	// The original has the comment "TODO(ts): dedup first".

	incomingActivity := &IncomingActivity{
		SentByAPActorID: httpsigInfo.SignedByAPActorID,
		APID:            &apID,
		APObject:        rawObject,
	}
	if err := dbSession.Insert(ctx, incomingActivity); err != nil {
		return nil, fmt.Errorf("insert the incoming activity %s: %w", apID, err)
	}
	if err := dbSession.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit the incoming activity %s: %w", apID, err)
	}
	err := dbSession.QueryRow(ctx, incomingActivityDest(incomingActivity),
		selectIncomingActivity+"WHERE incoming_activity.id = ?", incomingActivity.ID)
	if err != nil {
		return nil, fmt.Errorf("refresh the incoming activity %d: %w", incomingActivity.ID, err)
	}
	return incomingActivity, nil
}

// incomingExpBackoff returns the time of the next try after the try number tries. The
// delay is 2 s after the first try. Each subsequent try doubles the delay.
func incomingExpBackoff(tries int64) time.Time {
	backoff := 2 * (1 << (tries - 1)) * time.Second
	return datetime.Now().Add(backoff)
}

// setIncomingNextTry plans the next try of the received activity incomingActivity, at
// nextTry, or with incomingExpBackoff when nextTry is nil. When the tries reach
// incomingMaxRetries, it sets IsErrored and no next try. It does not write to the
// database. It panics when the activity has no tries.
func setIncomingNextTry(incomingActivity *IncomingActivity, nextTry *time.Time) {
	if incomingActivity.Tries == 0 {
		panic("Should never happen")
	}

	if incomingActivity.Tries >= incomingMaxRetries {
		incomingActivity.IsErrored = true
		incomingActivity.NextTry = nil
		return
	}
	if nextTry == nil {
		backoff := incomingExpBackoff(incomingActivity.Tries)
		nextTry = &backoff
	}
	incomingActivity.NextTry = nextTry
}

// FetchNextIncomingActivity returns the next received activity to process. Of the due
// activities without IsProcessed and IsErrored, it has the earliest next try. The function
// returns nil and no error when no activity is due. It returns the errors of the database.
func FetchNextIncomingActivity(
	ctx context.Context, dbSession *database.Session,
) (*IncomingActivity, error) {
	const where = `WHERE incoming_activity.next_try <= ?
		AND incoming_activity.is_errored IS 0 AND incoming_activity.is_processed IS 0`
	now := datetime.Now()
	var qCount int
	err := dbSession.QueryRow(ctx, []any{&qCount},
		"SELECT count(incoming_activity.id) FROM incoming_activity "+where, now)
	if err != nil {
		return nil, fmt.Errorf("count the incoming activities that are due: %w", err)
	}
	if qCount > 0 {
		slog.InfoContext(ctx, fmt.Sprintf("%d incoming activities ready to process", qCount))
	}
	if qCount == 0 {
		// logger.debug("No activities to process")
		return nil, nil
	}

	nextActivity := &IncomingActivity{}
	err = dbSession.QueryRow(ctx, incomingActivityDest(nextActivity),
		selectIncomingActivity+where+" ORDER BY incoming_activity.next_try ASC LIMIT 1", now)
	if err != nil {
		return nil, fmt.Errorf("query the next incoming activity: %w", err)
	}
	return nextActivity, nil
}

// ProcessNextIncomingActivity saves the object of nextActivity, a result of
// FetchNextIncomingActivity, to the inbox. It records the result in the row and commits.
// It first commits the new number of tries. A row without an object or a sender only gets
// the new number of tries.
//
// A failed save is not an error of this function: it rolls back, and the row gets the
// error, and another try or IsErrored. A save that takes more than 60 s, and a panic of
// the save, count as a failed save.
//
// It returns an error when the caller cancels ctx during the save. It also returns the
// errors of the database.
func ProcessNextIncomingActivity(
	ctx context.Context, dbSession *database.Session, nextActivity *IncomingActivity,
) error {
	sentBy := "None"
	if nextActivity.SentByAPActorID != nil {
		sentBy = *nextActivity.SentByAPActorID
	}
	slog.InfoContext(ctx, fmt.Sprintf("incoming_activity=%v/%s", nextActivity.APObject, sentBy))

	nextActivity.Tries++
	lastTry := datetime.Now()
	nextActivity.LastTry = &lastTry
	if err := dbSession.Update(ctx, nextActivity, "tries", "last_try"); err != nil {
		return fmt.Errorf("update the tries of the incoming activity %d: %w", nextActivity.ID, err)
	}
	if err := dbSession.Commit(ctx); err != nil {
		return fmt.Errorf("commit the tries of the incoming activity %d: %w", nextActivity.ID, err)
	}

	// The columns that the result of the save changes.
	var changed []string
	// BUG(port): a row without an object or a sender keeps its next try. So the worker
	// takes it again after each pause, and the later rows wait.
	if len(nextActivity.APObject) > 0 && nextActivity.SentByAPActorID != nil &&
		*nextActivity.SentByAPActorID != "" {
		saveCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
		defer cancel()

		// The try block of the original. It is a function literal because recover needs
		// a deferred call that covers the save only. The begin_nested of the original has
		// no Go form, because each except block rolls back the whole transaction. On
		// success, SaveToInbox commits, or the commit at the end does it for a dropped
		// activity.
		var panicStack []byte
		err := func() (err error) {
			defer func() {
				if r := recover(); r != nil {
					panicStack = debug.Stack()
					err = fmt.Errorf("panic: %v", r)
				}
			}()

			err = SaveToInbox(saveCtx, dbSession, nextActivity.APObject, *nextActivity.SentByAPActorID)
			if err != nil {
				return fmt.Errorf("save the activity to the inbox: %w", err)
			}
			return nil
		}()

		switch {
		// A cancellation goes back unchanged (rulebook §2, "Cancellation").
		case err != nil && ctx.Err() != nil:
			return err
		case err != nil:
			// The two except blocks of the original differ only in the log line.
			if errors.Is(saveCtx.Err(), context.DeadlineExceeded) {
				slog.ErrorContext(ctx, "Activity took too long to process")
			} else {
				slog.ErrorContext(ctx, "Failed", "err", err)
			}
			dbSession.Rollback(ctx)
			refreshErr := dbSession.QueryRow(ctx, incomingActivityDest(nextActivity),
				selectIncomingActivity+"WHERE incoming_activity.id = ?", nextActivity.ID)
			if refreshErr != nil {
				return fmt.Errorf("refresh the incoming activity %d after the failure: %w",
					nextActivity.ID, refreshErr)
			}
			errorText := err.Error()
			if panicStack != nil {
				errorText += "\n" + string(panicStack)
			}
			nextActivity.Error = &errorText
			setIncomingNextTry(nextActivity, nil)
			changed = []string{"error", "is_errored", "next_try"}
		default:
			slog.InfoContext(ctx, "Success")
			nextActivity.IsProcessed = true
			changed = []string{"is_processed"}
		}
	}

	// The original has the comment "FIXME: webmention support".

	if err := dbSession.Update(ctx, nextActivity, changed...); err != nil {
		return fmt.Errorf("update the result of the incoming activity %d: %w", nextActivity.ID, err)
	}
	if err := dbSession.Commit(ctx); err != nil {
		return fmt.Errorf("commit the result of the incoming activity %d: %w", nextActivity.ID, err)
	}
	return nil
}

// IncomingActivityWorker processes the received activities of the incoming queue.
type IncomingActivityWorker struct {
	workers.BaseWorker
}

var _ workers.Worker[IncomingActivity] = (*IncomingActivityWorker)(nil)

// ProcessMessage implements workers.Worker with ProcessNextIncomingActivity.
func (w *IncomingActivityWorker) ProcessMessage(
	ctx context.Context, dbSession *database.Session, nextActivity *IncomingActivity,
) error {
	if err := ProcessNextIncomingActivity(ctx, dbSession, nextActivity); err != nil {
		return fmt.Errorf("process the incoming activity %d: %w", nextActivity.ID, err)
	}
	return nil
}

// GetNextMessage implements workers.Worker with FetchNextIncomingActivity.
func (w *IncomingActivityWorker) GetNextMessage(
	ctx context.Context, dbSession *database.Session,
) (*IncomingActivity, error) {
	nextActivity, err := FetchNextIncomingActivity(ctx, dbSession)
	if err != nil {
		return nil, fmt.Errorf("fetch the next incoming activity: %w", err)
	}
	return nextActivity, nil
}

// LoopIncomingActivities runs an IncomingActivityWorker until the caller cancels ctx or
// the worker fails. It returns the errors of workers.RunForever.
func LoopIncomingActivities(ctx context.Context) error {
	if err := workers.RunForever[IncomingActivity](ctx, &IncomingActivityWorker{}); err != nil {
		return fmt.Errorf("run the worker of the incoming activities: %w", err)
	}
	return nil
}

// PORT STATUS: confidence=medium todos=0
