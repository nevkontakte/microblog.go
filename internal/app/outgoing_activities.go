// Translated from app/outgoing_activities.py.

package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/nevkontakte/microblog.go/internal/config"
	"github.com/nevkontakte/microblog.go/internal/database"
	"github.com/nevkontakte/microblog.go/internal/datetime"
	"github.com/nevkontakte/microblog.go/internal/httpclient"
	"github.com/nevkontakte/microblog.go/internal/key"
	"github.com/nevkontakte/microblog.go/internal/urlcheck"
	"github.com/nevkontakte/microblog.go/internal/workers"
)

// maxRetries is the number of tries after which a delivery is errored.
const maxRetries = 16

// ldSigCache holds the payloads that have an LD signature, by their "id".
//
// TODO(port): global state from the original (_LD_SIG_CACHE), for a change after parity.
var ldSigCache = NewTTLCache[string, RawObject](5, 5*time.Minute, time.Now)

// outgoingKey is the key of the local actor that makes the LD signatures (k in the
// original). InitOutgoingActivities sets it.
//
// TODO(port): global state from the original (k), for a change after parity.
var outgoingKey *key.Key

// InitOutgoingActivities loads the key of the local actor from config.KeyPath. Call it
// after config.Init. It returns an error when the key file cannot be read or parsed.
func InitOutgoingActivities() error {
	k := key.NewKey(config.ID, config.ID+"#main-key")
	privkeyPEM, err := os.ReadFile(config.KeyPath)
	if err != nil {
		return fmt.Errorf("read the key file %s for the outgoing activities: %w", config.KeyPath, err)
	}
	if err := k.Load(string(privkeyPEM)); err != nil {
		return fmt.Errorf("load the private key of %s for the outgoing activities: %w", config.KeyPath, err)
	}
	outgoingKey = k
	return nil
}

// isLocalActorUpdated reports whether the local actor was updated, i.e. updated via the
// config file. It keeps the hash of the actor in the file data/local_actor_hash.dat, and
// writes it when the file does not exist or holds another hash. The first run returns
// false.
//
// It returns the errors of ActorHash and of the file.
func isLocalActorUpdated(ctx context.Context) (bool, error) {
	actorHash, err := ActorHash(LocalActor)
	if err != nil {
		return false, fmt.Errorf("hash the local actor: %w", err)
	}
	actorHashCache := filepath.Join(config.RootDir, "data", "local_actor_hash.dat")

	if _, err := os.Stat(actorHashCache); errors.Is(err, fs.ErrNotExist) {
		slog.InfoContext(ctx, "Initializing local actor hash cache")
		if err := os.WriteFile(actorHashCache, actorHash, 0o666); err != nil {
			return false, fmt.Errorf("initialize the hash cache of the local actor: %w", err)
		}
		return false, nil
	} else if err != nil {
		return false, fmt.Errorf("stat the hash cache of the local actor: %w", err)
	}

	previousActorHash, err := os.ReadFile(actorHashCache)
	if err != nil {
		return false, fmt.Errorf("read the hash cache of the local actor: %w", err)
	}
	if string(previousActorHash) == string(actorHash) {
		slog.InfoContext(ctx, "Local actor hasn't been updated")
		return false, nil
	}

	if err := os.WriteFile(actorHashCache, actorHash, 0o666); err != nil {
		return false, fmt.Errorf("write the hash cache of the local actor: %w", err)
	}
	slog.InfoContext(ctx, "Local actor has been updated")
	return true, nil
}

// sendActorUpdateIfNeeded sends an Update of the local actor to all known recipients when
// isLocalActorUpdated reports a change, and commits. The process for the update is here
// because in production the original can have multiple uvicorn workers, and this worker
// always runs in a single process.
//
// It returns the errors of isLocalActorUpdated, of the new outbox object and of the
// database.
func sendActorUpdateIfNeeded(ctx context.Context, dbSession *database.Session) error {
	updated, err := isLocalActorUpdated(ctx)
	if err != nil {
		return fmt.Errorf("check for an update of the local actor: %w", err)
	}
	if !updated {
		return nil
	}

	slog.InfoContext(ctx, "Will send an Update for the local actor")

	updateActivityID := AllocateOutboxID()
	updateActivity := RawObject{
		"@context": ASExtendedCtx,
		"id":       OutboxObjectID(updateActivityID),
		"type":     "Update",
		"to":       []any{ASPublic},
		"actor":    config.ID,
		"object":   RemoveContext(LocalActor.APActor()),
	}
	outboxObject, err := SaveOutboxObject(
		ctx, dbSession, updateActivityID, updateActivity, SaveOutboxObjectOptions{})
	if err != nil {
		return fmt.Errorf("save the Update of the local actor: %w", err)
	}

	// Send the update to the followers collection and all the actor we have ever
	// contacted
	recipients, err := ComputeAllKnownRecipients(ctx, dbSession)
	if err != nil {
		return fmt.Errorf("compute the recipients of the Update of the local actor: %w", err)
	}
	// The order of the inserts is the order of delivery, so it is sorted.
	for _, rcp := range slices.Sorted(maps.Keys(recipients)) {
		_, err := NewOutgoingActivity(ctx, dbSession, rcp, NewOutgoingActivityOptions{
			OutboxObjectID: &outboxObject.ID,
		})
		if err != nil {
			return fmt.Errorf("queue the Update of the local actor for %s: %w", rcp, err)
		}
	}

	if err := dbSession.Commit(ctx); err != nil {
		return fmt.Errorf("commit the Update of the local actor: %w", err)
	}
	return nil
}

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

// selectOutgoingActivity reads all the columns of a delivery. A query adds its WHERE
// clause, and scans a row into outgoingActivityDest.
const selectOutgoingActivity = `SELECT outgoing_activity.id, outgoing_activity.created_at,
	outgoing_activity.recipient, outgoing_activity.outbox_object_id,
	outgoing_activity.inbox_object_id, outgoing_activity.webmention_target,
	outgoing_activity.tries, outgoing_activity.next_try, outgoing_activity.last_try,
	outgoing_activity.last_status_code, outgoing_activity.last_response,
	outgoing_activity.is_sent, outgoing_activity.is_errored, outgoing_activity.error
	FROM outgoing_activity
`

// outgoingActivityDest gives the scan destinations of a selectOutgoingActivity row, which
// set the fields of a.
func outgoingActivityDest(a *OutgoingActivity) []any {
	return []any{
		&a.ID, database.Time(&a.CreatedAt), &a.Recipient, &a.OutboxObjectID, &a.InboxObjectID,
		&a.WebmentionTarget, &a.Tries, database.NullTime(&a.NextTry),
		database.NullTime(&a.LastTry), &a.LastStatusCode, &a.LastResponse, &a.IsSent,
		&a.IsErrored, &a.Error,
	}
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

// FetchNextOutgoingActivity returns the delivery with the earliest next try that is due,
// is not sent and is not errored, with its OutboxObject or InboxObject. It returns nil and
// no error when no delivery is due. It returns the errors of the database.
func FetchNextOutgoingActivity(
	ctx context.Context, dbSession *database.Session,
) (*OutgoingActivity, error) {
	now := datetime.Now()
	var qCount int
	err := dbSession.QueryRow(ctx, []any{&qCount},
		`SELECT count(outgoing_activity.id) FROM outgoing_activity
			WHERE outgoing_activity.next_try <= ? AND outgoing_activity.is_errored IS 0
			AND outgoing_activity.is_sent IS 0`, now)
	if err != nil {
		return nil, fmt.Errorf("count the deliveries that are due: %w", err)
	}
	if qCount > 0 {
		slog.InfoContext(ctx, fmt.Sprintf("%d outgoing activities ready to process", qCount))
	}
	if qCount == 0 {
		// logger.debug("No activities to process")
		return nil, nil
	}

	nextActivity := &OutgoingActivity{}
	err = dbSession.QueryRow(ctx, outgoingActivityDest(nextActivity),
		selectOutgoingActivity+`WHERE outgoing_activity.next_try <= ?
			AND outgoing_activity.is_errored IS 0 AND outgoing_activity.is_sent IS 0
			ORDER BY outgoing_activity.next_try LIMIT 1`, now)
	if err != nil {
		return nil, fmt.Errorf("query the next delivery: %w", err)
	}
	// The joinedload of the original.
	if nextActivity.InboxObjectID != nil {
		inboxObjects, err := scanInboxObjects(dbSession.Query(ctx,
			selectInboxObject+"WHERE inbox.id = ?", *nextActivity.InboxObjectID))
		if err != nil {
			return nil, fmt.Errorf("load the inbox object of the delivery %d: %w", nextActivity.ID, err)
		}
		if len(inboxObjects) > 0 {
			nextActivity.InboxObject = inboxObjects[0]
		}
	}
	if nextActivity.OutboxObjectID != nil {
		outboxObjects, err := scanOutboxObjects(dbSession.Query(ctx,
			selectOutboxObject+"WHERE outbox.id = ?", *nextActivity.OutboxObjectID))
		if err != nil {
			return nil, fmt.Errorf("load the outbox object of the delivery %d: %w", nextActivity.ID, err)
		}
		if len(outboxObjects) > 0 {
			nextActivity.OutboxObject = outboxObjects[0]
		}
	}
	return nextActivity, nil
}

// ProcessNextOutgoingActivity sends nextActivity, a result of FetchNextOutgoingActivity,
// records the result in its row and commits. It sends a Webmention or a signed activity.
// A failed send is not an error of this function: the row gets the error, and another try
// or IsErrored. A panic of the send counts as a failed send.
//
// It returns an error when ctx is done during the send, when the Retry-After of the
// response is out of range (see parseRetryAfter), and the errors of the database.
func ProcessNextOutgoingActivity(
	ctx context.Context, dbSession *database.Session, nextActivity *OutgoingActivity,
) error {
	nextActivity.Tries++
	lastTry := datetime.Now()
	nextActivity.LastTry = &lastTry

	slog.InfoContext(ctx, fmt.Sprintf("recipient=%s", nextActivity.Recipient))

	// The try block of the original. It is a function literal because recover needs a
	// deferred call that covers the send only.
	var panicStack []byte
	resp, err := func() (resp *httpclient.Response, err error) {
		defer func() {
			if r := recover(); r != nil {
				panicStack = debug.Stack()
				err = fmt.Errorf("panic: %v", r)
			}
		}()

		if nextActivity.WebmentionTarget != nil && *nextActivity.WebmentionTarget != "" &&
			nextActivity.OutboxObject != nil {
			source, err := nextActivity.OutboxObject.URL()
			if err != nil {
				return nil, fmt.Errorf("read the source of the Webmention: %w", err)
			}
			webmentionPayload := url.Values{
				"source": {source},
				"target": {*nextActivity.WebmentionTarget},
			}
			slog.InfoContext(ctx, fmt.Sprintf("webmention_payload=%v", webmentionPayload))
			if err := urlcheck.CheckURL(ctx, nextActivity.Recipient); err != nil {
				return nil, fmt.Errorf("check the URL of the Webmention endpoint: %w", err)
			}
			client := httpclient.NewClient(5*time.Second, 0, false, true)
			defer client.CloseIdleConnections()
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, nextActivity.Recipient,
				strings.NewReader(webmentionPayload.Encode()))
			if err != nil {
				return nil, fmt.Errorf("make the Webmention request for %s: %w", nextActivity.Recipient, err)
			}
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			resp, err = client.Do(req)
			if err != nil {
				return nil, fmt.Errorf("send the Webmention: %w", err)
			}
			if err := resp.RaiseForStatus(); err != nil {
				return nil, fmt.Errorf("check the status of the Webmention: %w", err)
			}
			return resp, nil
		}

		anyboxObject := nextActivity.AnyboxObject()
		if anyboxObject == nil {
			return nil, fmt.Errorf("the object of the delivery %d does not exist", nextActivity.ID)
		}
		payload, err := WrapObjectIfNeeded(anyboxObject.APObject())
		if err != nil {
			return nil, fmt.Errorf("make the payload of the delivery %d: %w", nextActivity.ID, err)
		}

		// Use LD sig if the activity may need to be forwarded by recipients
		if anyboxObject.IsFromOutbox() {
			switch payload["type"] {
			case "Create", "Update", "Delete":
				// But only if the object is public (to help with deniability/privacy)
				if nextActivity.OutboxObject.Visibility() == VisibilityPublic {
					payloadID, ok := payload["id"].(string)
					if !ok {
						return nil, fmt.Errorf("no string ID in the payload to sign: %v", payload)
					}

					if p, ok := ldSigCache.Get(payloadID); ok {
						payload = p
					} else {
						if err := GenerateSignature(payload, outgoingKey); err != nil {
							return nil, fmt.Errorf("sign the payload %s: %w", payloadID, err)
						}
						ldSigCache.Put(payloadID, payload)
					}
				}
			}
		}

		slog.InfoContext(ctx, fmt.Sprintf("payload=%v", payload))

		resp, err = Post(ctx, nextActivity.Recipient, payload)
		if err != nil {
			return nil, fmt.Errorf("deliver the activity: %w", err)
		}
		return resp, nil
	}()

	var httpError *httpclient.ClientError
	switch {
	case errors.As(err, &httpError):
		slog.ErrorContext(ctx, "Failed", "err", err)
		statusCode := int64(httpError.Response.StatusCode)
		nextActivity.LastStatusCode = &statusCode
		response := httpError.Response.Text()
		nextActivity.LastResponse = &response
		errorText := err.Error()
		nextActivity.Error = &errorText

		switch {
		case statusCode == 429 || statusCode == 503:
			var retryAfter *time.Time
			// httpx joins the values of a repeated header.
			retryAfterValue := strings.Join(httpError.Response.Header.Values("Retry-After"), ", ")
			if retryAfterValue != "" {
				parsed, err := parseRetryAfter(retryAfterValue)
				if err != nil {
					return fmt.Errorf("plan the retry of the delivery %d: %w", nextActivity.ID, err)
				}
				retryAfter = parsed
			}
			setNextTry(nextActivity, retryAfter)
		case statusCode == 401:
			setNextTry(nextActivity, nil)
		case 400 <= statusCode && statusCode < 500:
			slog.InfoContext(ctx, fmt.Sprintf("status_code=%d not retrying", statusCode))
			nextActivity.IsErrored = true
			nextActivity.NextTry = nil
		default:
			setNextTry(nextActivity, nil)
		}
	case err != nil:
		// A cancellation goes back unchanged (rulebook §2, "Cancellation").
		if ctx.Err() != nil {
			return err
		}
		slog.ErrorContext(ctx, "Failed", "err", err)
		errorText := err.Error()
		if panicStack != nil {
			errorText += "\n" + string(panicStack)
		}
		nextActivity.Error = &errorText
		setNextTry(nextActivity, nil)
	default:
		slog.InfoContext(ctx, "Success")
		nextActivity.IsSent = true
		statusCode := int64(resp.StatusCode)
		nextActivity.LastStatusCode = &statusCode
		response := resp.Text()
		nextActivity.LastResponse = &response
	}

	// One write after the send, so that no write transaction is open during the send.
	err = dbSession.Update(ctx, nextActivity, "tries", "last_try", "next_try",
		"last_status_code", "last_response", "is_sent", "is_errored", "error")
	if err != nil {
		return fmt.Errorf("update the delivery %d: %w", nextActivity.ID, err)
	}
	if err := dbSession.Commit(ctx); err != nil {
		return fmt.Errorf("commit the delivery %d: %w", nextActivity.ID, err)
	}
	return nil
}

// OutgoingActivityWorker sends the deliveries of the outgoing queue.
type OutgoingActivityWorker struct{}

var _ workers.Worker[OutgoingActivity] = (*OutgoingActivityWorker)(nil)

// ProcessMessage implements workers.Worker with ProcessNextOutgoingActivity.
func (w *OutgoingActivityWorker) ProcessMessage(
	ctx context.Context, dbSession *database.Session, nextActivity *OutgoingActivity,
) error {
	if err := ProcessNextOutgoingActivity(ctx, dbSession, nextActivity); err != nil {
		return fmt.Errorf("process the delivery %d: %w", nextActivity.ID, err)
	}
	return nil
}

// GetNextMessage implements workers.Worker with FetchNextOutgoingActivity.
func (w *OutgoingActivityWorker) GetNextMessage(
	ctx context.Context, dbSession *database.Session,
) (*OutgoingActivity, error) {
	nextActivity, err := FetchNextOutgoingActivity(ctx, dbSession)
	if err != nil {
		return nil, fmt.Errorf("fetch the next delivery: %w", err)
	}
	return nextActivity, nil
}

// Startup implements workers.Worker. It sends the Update of the local actor when the actor
// changed.
func (w *OutgoingActivityWorker) Startup(ctx context.Context, dbSession *database.Session) error {
	if err := sendActorUpdateIfNeeded(ctx, dbSession); err != nil {
		return fmt.Errorf("send the Update of the local actor: %w", err)
	}
	return nil
}

// LoopOutgoingActivities runs an OutgoingActivityWorker until ctx is done or the worker
// fails. It returns the errors of workers.RunForever.
//
// TODO(port): the original names this function loop, and so does
// app/incoming_activities.py. Which names does the rulebook give to the two?
func LoopOutgoingActivities(ctx context.Context) error {
	if err := workers.RunForever[OutgoingActivity](ctx, &OutgoingActivityWorker{}); err != nil {
		return fmt.Errorf("run the worker of the outgoing activities: %w", err)
	}
	return nil
}

// PORT STATUS: confidence=medium todos=3
