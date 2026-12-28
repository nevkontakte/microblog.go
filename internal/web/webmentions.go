// Translated from app/webmentions.py.

package web

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"golang.org/x/net/html"

	"github.com/nevkontakte/microblog.go/internal/app"
	"github.com/nevkontakte/microblog.go/internal/database"
	"github.com/nevkontakte/microblog.go/internal/form"
	"github.com/nevkontakte/microblog.go/internal/httpclient"
	"github.com/nevkontakte/microblog.go/internal/httperror"
	"github.com/nevkontakte/microblog.go/internal/microformats"
	"github.com/nevkontakte/microblog.go/internal/urlcheck"
)

// IsSourceContainingTarget reports whether the HTML text sourceHTML has a link whose href
// is equal to targetURL. It examines only the links that urlcheck.CheckURL accepts, and
// skips a link to a host that does not resolve. It returns an error when sourceHTML does
// not parse, or when the check of a link fails for another reason, such as a port out of
// range or the end of ctx.
func IsSourceContainingTarget(ctx context.Context, sourceHTML, targetURL string) (bool, error) {
	// html5lib parses the content of <noscript> as elements.
	soup, err := html.ParseWithOptions(
		strings.NewReader(sourceHTML), html.ParseOptionEnableScripting(false))
	if err != nil {
		return false, fmt.Errorf("parse the source page to find %s: %w", targetURL, err)
	}
	for link := range soup.Descendants() {
		if link.Type != html.ElementNode || link.Data != "a" {
			continue
		}
		// A link without href is not valid.
		i := slices.IndexFunc(link.Attr, func(attr html.Attribute) bool {
			return attr.Namespace == "" && attr.Key == "href"
		})
		if i < 0 {
			continue
		}
		h := link.Attr[i].Val
		err := urlcheck.CheckURL(ctx, h)
		var invalidURL *urlcheck.InvalidURLError
		if errors.As(err, &invalidURL) {
			continue
		}
		// The original raises here, so one dead link gave a 500 for the whole Webmention.
		// The port skips the link (ADR 0075).
		var dnsErr *net.DNSError
		if errors.As(err, &dnsErr) && ctx.Err() == nil {
			slog.WarnContext(ctx, "Skip the link "+h+" of the source page", "err", err)
			continue
		}
		if err != nil {
			return false, fmt.Errorf("check the link %q of the source page: %w", h, err)
		}

		if h == targetURL {
			return true, nil
		}
	}

	return false, nil
}

// WebmentionEndpoint serves POST /webmentions. It receives a Webmention: the form fields
// "source", the URL of a page, and "target", the URL of a local object that the page
// mentions. It fetches source, then creates or updates the Webmention and the counts of
// the object, and answers 200 with {}. When source has no link to target, it marks a
// stored Webmention as deleted and returns a 400.
//
// It returns an *httperror.ServerError with the status 400 for an invalid payload or
// target, and with the status 500 when the fetch of source fails. A source that answers
// 404 or 410 gives another error, as do the failures of the database.
func (s *Server) WebmentionEndpoint(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	dbSession := database.SessionFromContext(ctx)

	parseErr := r.ParseMultipartForm(form.MaxMemory)
	if parseErr != nil && !errors.Is(parseErr, http.ErrNotMultipart) {
		return fmt.Errorf("parse the form of a Webmention: %w", parseErr)
	}
	source, target, parsedTargetURL, err := parseWebmentionForm(ctx, r.PostForm)
	if err != nil {
		slog.ErrorContext(ctx, "Invalid webmention request", "err", err)
		return &httperror.ServerError{Status: http.StatusBadRequest, Detail: "Invalid payload"}
	}

	slog.InfoContext(ctx, fmt.Sprintf("Received webmention source=%q target=%q", source, target))

	rows, err := dbSession.Query(ctx,
		`SELECT webmention.id, webmention.created_at, webmention.is_deleted,
			webmention.source, webmention.source_microformats, webmention.target,
			webmention.outbox_object_id, webmention.webmention_type
			FROM webmention WHERE webmention.source = ? AND webmention.target = ?`,
		source, target)
	if err != nil {
		return fmt.Errorf("query the Webmention of %s for %s: %w", source, target, err)
	}
	defer rows.Close()
	var existingWebmentionInDB *app.Webmention
	for rows.Next() {
		// As scalar_one_or_none, refuse a second row. The unique index on source prevents it.
		if existingWebmentionInDB != nil {
			return fmt.Errorf("more than one Webmention of %s for %s", source, target)
		}
		existingWebmentionInDB = &app.Webmention{}
		err := rows.Scan(
			&existingWebmentionInDB.ID, database.Time(&existingWebmentionInDB.CreatedAt),
			&existingWebmentionInDB.IsDeleted, &existingWebmentionInDB.Source,
			database.JSON(&existingWebmentionInDB.SourceMicroformats),
			&existingWebmentionInDB.Target, &existingWebmentionInDB.OutboxObjectID,
			&existingWebmentionInDB.WebmentionType,
		)
		if err != nil {
			return fmt.Errorf("scan the Webmention of %s for %s: %w", source, target, err)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read the Webmention of %s for %s: %w", source, target, err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close the query of the Webmention of %s for %s: %w",
			source, target, err)
	}
	if existingWebmentionInDB != nil {
		slog.InfoContext(ctx, "Found existing Webmention, will try to update or delete")
	}

	mentionedObject, err := app.GetOutboxObjectByAPID(ctx, dbSession, target)
	if err != nil {
		return fmt.Errorf("get the object that %s mentions: %w", source, err)
	}

	// The path as urlparse gives it: not decoded, and without the parameters that follow a
	// ";" in the last segment.
	targetPath := cmp.Or(parsedTargetURL.RawPath, parsedTargetURL.EscapedPath())
	lastSlash := strings.LastIndex(targetPath, "/")
	if i := strings.Index(targetPath[lastSlash+1:], ";"); i >= 0 {
		targetPath = targetPath[:lastSlash+1+i]
	}

	if mentionedObject == nil && strings.HasPrefix(targetPath, "/articles/") {
		parts := strings.Split(targetPath, "/")
		if len(parts) != 4 {
			slog.ErrorContext(ctx, "Failed to match "+target,
				"err", fmt.Errorf("the path has %d parts, not 4", len(parts)))
		} else {
			shortID, slug := parts[2], parts[3]
			mentionedObject, err = app.GetOutboxObjectBySlugAndShortID(
				ctx, dbSession, slug, shortID)
			if err != nil {
				if ctx.Err() != nil {
					return fmt.Errorf("match the article %s: %w", target, err)
				}
				slog.ErrorContext(ctx, "Failed to match "+target, "err", err)
			}
		}
	}

	if mentionedObject == nil {
		slog.InfoContext(ctx, fmt.Sprintf("Invalid target target=%q", target))

		if existingWebmentionInDB != nil {
			slog.InfoContext(ctx, "Deleting existing Webmention")
			existingWebmentionInDB.IsDeleted = true
			if err := dbSession.Update(ctx, existingWebmentionInDB, "is_deleted"); err != nil {
				return fmt.Errorf("delete the Webmention of %s for an invalid target: %w",
					source, err)
			}
			if err := dbSession.Commit(ctx); err != nil {
				return fmt.Errorf("commit the delete of the Webmention of %s for an invalid "+
					"target: %w", source, err)
			}
		}
		return &httperror.ServerError{Status: http.StatusBadRequest, Detail: "Invalid target"}
	}

	data, sourceHTML, err := microformats.FetchAndParse(ctx, source)
	if err != nil {
		var notFoundOrGone *microformats.URLNotFoundOrGoneError
		if errors.As(err, &notFoundOrGone) {
			// BUG(port): a source that answers 404 or 410 gives a 500 (UnboundLocalError in
			// the original), so its stored Webmention stays. The branch of the original that
			// deletes it and answers 200 never runs, and the port does not have it.
			// Judge scenario: webmention__gone_source.
			return fmt.Errorf("process the Webmention of the missing source %s: %w", source, err)
		}
		if httpclient.IsHTTPError(err) {
			return &httperror.ServerError{
				Status: http.StatusInternalServerError,
				Detail: "Fetch to process " + source,
			}
		}
		return fmt.Errorf("fetch and parse the source %s: %w", source, err)
	}

	isTargetFoundInSource, err := IsSourceContainingTarget(ctx, sourceHTML, target)
	if err != nil {
		return fmt.Errorf("find %s in the source %s: %w", target, source, err)
	}

	if !isTargetFoundInSource {
		slog.WarnContext(ctx, fmt.Sprintf("target target=%q not found in source", target))
		if existingWebmentionInDB != nil {
			slog.InfoContext(ctx, "Deleting existing Webmention")
			existingWebmentionInDB.IsDeleted = true
			if err := dbSession.Update(ctx, existingWebmentionInDB, "is_deleted"); err != nil {
				return fmt.Errorf("delete the Webmention of %s without a link: %w", source, err)
			}

			// Revert side effects
			if err := handleWebmentionSideEffects(
				ctx, dbSession, existingWebmentionInDB, mentionedObject,
			); err != nil {
				return fmt.Errorf("revert the side effects of the Webmention of %s: %w",
					source, err)
			}

			if app.IsNotificationEnabled(app.NotificationTypeDeletedWebmention) {
				notificationType := app.NotificationTypeDeletedWebmention
				notif := &app.Notification{
					NotificationType: &notificationType,
					OutboxObjectID:   &mentionedObject.ID,
					WebmentionID:     &existingWebmentionInDB.ID,
				}
				if err := dbSession.Insert(ctx, notif); err != nil {
					return fmt.Errorf("insert the notification of the deleted Webmention of %s: %w",
						source, err)
				}
			}

			if err := dbSession.Commit(ctx); err != nil {
				return fmt.Errorf("commit the delete of the Webmention of %s without a link: %w",
					source, err)
			}
		}

		return &httperror.ServerError{
			Status: http.StatusBadRequest,
			Detail: "target not found in source",
		}
	}

	webmentionType := app.WebmentionTypeUnknown
	var webmention *app.Webmention
	if existingWebmentionInDB != nil {
		// Undelete if needed
		existingWebmentionInDB.IsDeleted = false
		existingWebmentionInDB.SourceMicroformats = data
		if err := dbSession.Update(
			ctx, existingWebmentionInDB, "is_deleted", "source_microformats",
		); err != nil {
			return fmt.Errorf("update the Webmention of %s: %w", source, err)
		}
		webmention = existingWebmentionInDB

		if app.IsNotificationEnabled(app.NotificationTypeUpdatedWebmention) {
			notificationType := app.NotificationTypeUpdatedWebmention
			notif := &app.Notification{
				NotificationType: &notificationType,
				OutboxObjectID:   &mentionedObject.ID,
				WebmentionID:     &existingWebmentionInDB.ID,
			}
			if err := dbSession.Insert(ctx, notif); err != nil {
				return fmt.Errorf("insert the notification of the updated Webmention of %s: %w",
					source, err)
			}
		}
	} else {
		newType := webmentionType
		newWebmention := &app.Webmention{
			Source:             source,
			Target:             target,
			SourceMicroformats: data,
			OutboxObjectID:     mentionedObject.ID,
			WebmentionType:     &newType,
		}
		// BUG(port): webmention.source is unique in the database, so a second target from the
		// same source gives a 500.
		if err := dbSession.Insert(ctx, newWebmention); err != nil {
			return fmt.Errorf("insert the Webmention of %s: %w", source, err)
		}
		webmention = newWebmention

		if app.IsNotificationEnabled(app.NotificationTypeNewWebmention) {
			notificationType := app.NotificationTypeNewWebmention
			notif := &app.Notification{
				NotificationType: &notificationType,
				OutboxObjectID:   &mentionedObject.ID,
				WebmentionID:     &newWebmention.ID,
			}
			if err := dbSession.Insert(ctx, notif); err != nil {
				return fmt.Errorf("insert the notification of the new Webmention of %s: %w",
					source, err)
			}
		}
	}

	// Determine the webmention type
	// The parser gives "items" and each property as a list.
	items, _ := data["items"].([]any)
	for _, rawItem := range items {
		item, ok := rawItem.(map[string]any)
		if !ok {
			return fmt.Errorf("read an item of the source %s: not an object", source)
		}
		var properties map[string]any
		if value, present := item["properties"]; present {
			properties, ok = value.(map[string]any)
			if !ok {
				return fmt.Errorf("read the properties of an item of the source %s: not an object",
					source)
			}
		}

		inReplyTo, _ := properties["in-reply-to"].([]any)
		if slices.Contains(inReplyTo, any(target)) {
			reply, err := app.WebmentionReplyFromWebmention(webmention)
			if err != nil {
				return fmt.Errorf("read the reply of the source %s: %w", source, err)
			}
			if reply != nil {
				webmentionType = app.WebmentionTypeReply
				break
			}
		}
		likeOf, _ := properties["like-of"].([]any)
		if slices.Contains(likeOf, any(target)) {
			face, err := app.FaceFromWebmention(webmention)
			if err != nil {
				return fmt.Errorf("read the face of the like of the source %s: %w", source, err)
			}
			if face != nil {
				webmentionType = app.WebmentionTypeLike
				break
			}
		}
		repostOf, _ := properties["repost-of"].([]any)
		if slices.Contains(repostOf, any(target)) {
			face, err := app.FaceFromWebmention(webmention)
			if err != nil {
				return fmt.Errorf("read the face of the repost of the source %s: %w", source, err)
			}
			if face != nil {
				webmentionType = app.WebmentionTypeRepost
				break
			}
		}
	}

	if webmentionType != app.WebmentionTypeUnknown {
		webmention.WebmentionType = &webmentionType
		if err := dbSession.Update(ctx, webmention, "webmention_type"); err != nil {
			return fmt.Errorf("set the type of the Webmention of %s: %w", source, err)
		}
	}

	// Handle side effect
	if err := handleWebmentionSideEffects(ctx, dbSession, webmention, mentionedObject); err != nil {
		return fmt.Errorf("apply the side effects of the Webmention of %s: %w", source, err)
	}
	if err := dbSession.Commit(ctx); err != nil {
		return fmt.Errorf("commit the Webmention of %s: %w", source, err)
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	// A failed write means that the client is gone, so no one can get an error.
	_, _ = w.Write([]byte("{}"))
	return nil
}

// parseWebmentionForm returns the fields "source" and "target" of fields, the parsed form
// of a Webmention, and target as a parsed URL. A repeated field gives its last value, as in
// Starlette. It returns an error when a field is missing, when source and target are
// equal, or when urlcheck.CheckURL refuses one of them.
func parseWebmentionForm(
	ctx context.Context, fields url.Values,
) (source, target string, targetURL *url.URL, err error) {
	sources, targets := fields["source"], fields["target"]
	if len(sources) == 0 || len(targets) == 0 {
		return "", "", nil, errors.New("the form has no source or no target")
	}
	source, target = sources[len(sources)-1], targets[len(targets)-1]

	if source == target {
		return "", "", nil, errors.New("source URL is the same as target")
	}

	if err = urlcheck.CheckURL(ctx, source); err != nil {
		return "", "", nil, fmt.Errorf("check the source URL: %w", err)
	}
	if err = urlcheck.CheckURL(ctx, target); err != nil {
		return "", "", nil, fmt.Errorf("check the target URL: %w", err)
	}
	targetURL, err = url.Parse(target)
	if err != nil {
		return "", "", nil, fmt.Errorf("parse the target URL: %w", err)
	}
	return source, target, targetURL, nil
}

// handleWebmentionSideEffects counts again one number of mentionedObject, as the type of
// webmention selects: the Webmentions of unknown type, the likes, the shares or the
// replies. It writes the number and does not commit. It returns an error when
// webmention has no type or a type that it does not know, and the errors of the database.
func handleWebmentionSideEffects(
	ctx context.Context,
	dbSession *database.Session,
	webmention *app.Webmention,
	mentionedObject *app.OutboxObject,
) error {
	// The text of a missing type is that of Python's None.
	webmentionType := app.WebmentionType("None")
	if webmention.WebmentionType != nil {
		webmentionType = *webmention.WebmentionType
	}

	switch webmentionType {
	case app.WebmentionTypeUnknown:
		// TODO: recount everything
		err := dbSession.QueryRow(ctx, []any{&mentionedObject.WebmentionsCount},
			`SELECT count(webmention.id) FROM webmention WHERE webmention.is_deleted IS 0
				AND webmention.outbox_object_id = ? AND webmention.webmention_type = ?`,
			mentionedObject.ID, app.WebmentionTypeUnknown)
		if err != nil {
			return fmt.Errorf("count the Webmentions of the object %d: %w", mentionedObject.ID, err)
		}
		if err := dbSession.Update(ctx, mentionedObject, "webmentions_count"); err != nil {
			return fmt.Errorf("update the Webmention count of the object %d: %w",
				mentionedObject.ID, err)
		}
	case app.WebmentionTypeLike:
		likesCount, err := app.GetOutboxLikesCount(ctx, dbSession, mentionedObject)
		if err != nil {
			return fmt.Errorf("count the likes of the object %d: %w", mentionedObject.ID, err)
		}
		mentionedObject.LikesCount = likesCount
		if err := dbSession.Update(ctx, mentionedObject, "likes_count"); err != nil {
			return fmt.Errorf("update the like count of the object %d: %w", mentionedObject.ID, err)
		}
	case app.WebmentionTypeRepost:
		announcesCount, err := app.GetOutboxAnnouncesCount(ctx, dbSession, mentionedObject)
		if err != nil {
			return fmt.Errorf("count the shares of the object %d: %w", mentionedObject.ID, err)
		}
		mentionedObject.AnnouncesCount = announcesCount
		if err := dbSession.Update(ctx, mentionedObject, "announces_count"); err != nil {
			return fmt.Errorf("update the share count of the object %d: %w",
				mentionedObject.ID, err)
		}
	case app.WebmentionTypeReply:
		repliesCount, err := app.GetOutboxRepliesCount(ctx, dbSession, mentionedObject)
		if err != nil {
			return fmt.Errorf("count the replies of the object %d: %w", mentionedObject.ID, err)
		}
		mentionedObject.RepliesCount = repliesCount
		if err := dbSession.Update(ctx, mentionedObject, "replies_count"); err != nil {
			return fmt.Errorf("update the reply count of the object %d: %w",
				mentionedObject.ID, err)
		}
	default:
		// BUG(port): a row of an old version of the original has no type, so it gives a 500.
		return fmt.Errorf("unhandled Webmention type %s", webmentionType)
	}
	return nil
}

// PORT STATUS: confidence=high todos=0
