// Translated from app/utils/facepile.py.

package app

import (
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/nevkontakte/microblog.go/internal/datetime"
	"github.com/nevkontakte/microblog.go/internal/media"
	"github.com/nevkontakte/microblog.go/internal/urlcheck"
)

// Face is one avatar of a facepile: an actor or a page that liked, shared or answered an
// object.
type Face struct {
	// APActorID is the ID of the actor, or nil for a face from a Webmention.
	APActorID *string
	// URL is the URL that the face links to.
	URL string
	// Name is the handle of the actor, or the name in the microformats of the page.
	Name string
	// PictureURL is the URL of the avatar.
	PictureURL string
	// CreatedAt is the time when the server saved the object or the Webmention.
	CreatedAt time.Time
}

// FaceFromInboxObject returns the face of the actor of like, an object of the inbox. The
// query of like must load its actor: the function panics without it. It returns an error
// when the actor has no profile URL or a bad icon.
func FaceFromInboxObject(like *InboxObject) (*Face, error) {
	actor := like.Actor()
	apActorID := actor.APID()
	actorURL, err := actor.URL()
	if err != nil {
		return nil, fmt.Errorf("get the URL of the actor %s for a face: %w", apActorID, err)
	}
	name := actor.Handle()
	pictureURL, err := actor.ResizedIconURL()
	if err != nil {
		return nil, fmt.Errorf("get the icon of the actor %s for a face: %w", apActorID, err)
	}
	return &Face{
		APActorID:  &apActorID,
		URL:        actorURL,
		Name:       name,
		PictureURL: pictureURL,
		CreatedAt:  like.CreatedAt,
	}, nil
}

// FaceFromWebmention returns the face of the source page of webmention. It reads the
// first h-card, or the author of the first h-entry, of the SourceMicroformats of
// webmention. It returns nil, nil when the page has no such item, and also when the item
// lacks a name or a photo. In the last case, it logs an error.
//
// It returns an error when an item has no type, or when an h-entry has no author. It
// returns an error when SourceMicroformats is nil.
func FaceFromWebmention(webmention *Webmention) (*Face, error) {
	if webmention.SourceMicroformats == nil {
		// BUG(port): as in the original, a NULL source_microformats gives a 500.
		return nil, fmt.Errorf("read the microformats of webmention id=%d for a face: they are NULL",
			webmention.ID)
	}
	var items []any
	if value, present := webmention.SourceMicroformats["items"]; present {
		list, ok := value.([]any)
		if !ok {
			return nil, fmt.Errorf("read the items of webmention id=%d for a face: not a list",
				webmention.ID)
		}
		items = list
	}
	failure := fmt.Sprintf("Failed to build Face for webmention id=%d", webmention.ID)
	for _, rawItem := range items {
		item, ok := rawItem.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("read an item of webmention id=%d for a face: not an object",
				webmention.ID)
		}
		itemType, ok := item["type"].([]any)
		if !ok || len(itemType) == 0 {
			// BUG(port): as in the original, an item without a type gives a 500.
			return nil, fmt.Errorf("read the type of an item of webmention id=%d for a face: "+
				"no type", webmention.ID)
		}
		if itemType[0] == "h-card" {
			// A missing or bad value gives a nil map or slice, which the length checks find.
			props, _ := item["properties"].(map[string]any)
			faceURL := webmention.Source
			if RawObject(props).Truthy("url") {
				urls, _ := props["url"].([]any)
				if len(urls) == 0 {
					slog.Error(failure, "err", errors.New("url of h-card is not a list"))
					break
				}
				rawURL, ok := urls[0].(string)
				if !ok {
					slog.Error(failure, "err", errors.New("url of h-card is not a string"))
					break
				}
				absURL, err := urlcheck.MakeAbsNonEmpty(rawURL, webmention.Source)
				if err != nil {
					slog.Error(failure, "err", fmt.Errorf("url of h-card: %w", err))
					break
				}
				faceURL = absURL
			}
			names, _ := props["name"].([]any)
			if len(names) == 0 {
				slog.Error(failure, "err", errors.New("h-card has no name"))
				break
			}
			name, ok := names[0].(string)
			if !ok {
				slog.Error(failure, "err", errors.New("name of h-card is not a string"))
				break
			}
			photos, _ := props["photo"].([]any)
			if len(photos) == 0 {
				slog.Error(failure, "err", errors.New("h-card has no photo"))
				break
			}
			photo, ok := photos[0].(string)
			if !ok {
				slog.Error(failure, "err", errors.New("photo of h-card is not a string"))
				break
			}
			pictureURL, err := urlcheck.MakeAbsNonEmpty(photo, webmention.Source)
			if err != nil {
				slog.Error(failure, "err", fmt.Errorf("photo of h-card: %w", err))
				break
			}
			return &Face{
				APActorID:  nil,
				URL:        faceURL,
				Name:       name,
				PictureURL: media.ResizedMediaURL(pictureURL, media.SizeIcon),
				CreatedAt:  webmention.CreatedAt,
			}, nil
		} else if itemType[0] == "h-entry" {
			props, _ := item["properties"].(map[string]any)
			authors, _ := props["author"].([]any)
			if len(authors) == 0 {
				// BUG(port): as in the original, an h-entry without an author gives a 500.
				return nil, fmt.Errorf("read the author of the h-entry of webmention id=%d: "+
					"no author", webmention.ID)
			}
			// An author that is a plain string gives a nil map, so the face has no name.
			author, _ := authors[0].(map[string]any)
			authorProps, _ := author["properties"].(map[string]any)
			names, _ := authorProps["name"].([]any)
			if len(names) == 0 {
				slog.Error(failure, "err", errors.New("author has no name"))
				break
			}
			name, ok := names[0].(string)
			if !ok {
				slog.Error(failure, "err", errors.New("name of author is not a string"))
				break
			}
			photos, _ := authorProps["photo"].([]any)
			if len(photos) == 0 {
				slog.Error(failure, "err", errors.New("author has no photo"))
				break
			}
			photo, ok := photos[0].(string)
			if !ok {
				slog.Error(failure, "err", errors.New("photo of author is not a string"))
				break
			}
			pictureURL, err := urlcheck.MakeAbsNonEmpty(photo, webmention.Source)
			if err != nil {
				slog.Error(failure, "err", fmt.Errorf("photo of author: %w", err))
				break
			}
			return &Face{
				APActorID:  nil,
				URL:        webmention.Source,
				Name:       name,
				PictureURL: media.ResizedMediaURL(pictureURL, media.SizeIcon),
				CreatedAt:  webmention.CreatedAt,
			}, nil
		}
	}

	return nil, nil
}

// MergeFaces returns the 10 newest faces, the newest first. Faces with the same time keep
// their order. It does not change faces.
func MergeFaces(faces []*Face) []*Face {
	sorted := slices.Clone(faces)
	slices.SortStableFunc(sorted, func(a, b *Face) int {
		return b.CreatedAt.Compare(a.CreatedAt)
	})
	return sorted[:min(10, len(sorted))]
}

// parseFace returns the face of the first h-card in items, the authors of an h-entry of
// webmention. It returns nil, nil when items has no h-card, and also when the h-card
// lacks a name or a photo. In the last case, it logs an error. It returns an error when
// an item is not an object with a type.
func parseFace(webmention *Webmention, items []any) (*Face, error) {
	failure := fmt.Sprintf("Failed to build Face for webmention id=%d", webmention.ID)
	for _, rawItem := range items {
		item, ok := rawItem.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("parse the author of webmention id=%d: not an object",
				webmention.ID)
		}
		itemType, ok := item["type"].([]any)
		if !ok || len(itemType) == 0 {
			return nil, fmt.Errorf("parse the author of webmention id=%d: no type",
				webmention.ID)
		}
		if itemType[0] == "h-card" {
			// A missing or bad value gives a nil map or slice, which the length checks find.
			props, _ := item["properties"].(map[string]any)
			faceURL := webmention.Source
			if RawObject(props).Truthy("url") {
				urls, _ := props["url"].([]any)
				if len(urls) == 0 {
					slog.Error(failure, "err", errors.New("url of h-card is not a list"))
					break
				}
				rawURL, ok := urls[0].(string)
				if !ok {
					slog.Error(failure, "err", errors.New("url of h-card is not a string"))
					break
				}
				absURL, err := urlcheck.MakeAbsNonEmpty(rawURL, webmention.Source)
				if err != nil {
					slog.Error(failure, "err", fmt.Errorf("url of h-card: %w", err))
					break
				}
				faceURL = absURL
			}
			names, _ := props["name"].([]any)
			if len(names) == 0 {
				slog.Error(failure, "err", errors.New("h-card has no name"))
				break
			}
			name, ok := names[0].(string)
			if !ok {
				slog.Error(failure, "err", errors.New("name of h-card is not a string"))
				break
			}
			photos, _ := props["photo"].([]any)
			if len(photos) == 0 {
				slog.Error(failure, "err", errors.New("h-card has no photo"))
				break
			}
			photo, ok := photos[0].(string)
			if !ok {
				slog.Error(failure, "err", errors.New("photo of h-card is not a string"))
				break
			}
			pictureURL, err := urlcheck.MakeAbsNonEmpty(photo, webmention.Source)
			if err != nil {
				slog.Error(failure, "err", fmt.Errorf("photo of h-card: %w", err))
				break
			}
			return &Face{
				APActorID:  nil,
				URL:        faceURL,
				Name:       name,
				PictureURL: media.ResizedMediaURL(pictureURL, media.SizeIcon),
				CreatedAt:  webmention.CreatedAt,
			}, nil
		}
	}

	return nil, nil
}

// WebmentionReply is a reply to an object of the local actor that came as a Webmention.
type WebmentionReply struct {
	// Face is the author of the reply. It is never nil.
	Face *Face
	// Content is the HTML text of the reply, as the source page has it. It is not
	// sanitized.
	Content string
	// URL is the absolute URL of the reply.
	URL string
	// PublishedAt is the time of the reply in UTC, or the time when the server saved the
	// Webmention when the page gives none.
	PublishedAt time.Time
	// InReplyTo is the URL of the object that the reply answers.
	InReplyTo string
	// WebmentionID is the ID of the Webmention in the database.
	WebmentionID int64
}

// WebmentionReplyFromWebmention returns the reply that the first h-entry of the
// SourceMicroformats of webmention holds. It returns nil, nil when the page has no
// h-entry, when the h-entry has no author with a face, and also when the h-entry lacks a
// value or has a bad one. In the last two cases, it logs the failure.
//
// It returns an error when an item has no type. It returns an error when SourceMicroformats is
// nil.
func WebmentionReplyFromWebmention(webmention *Webmention) (*WebmentionReply, error) {
	if webmention.SourceMicroformats == nil {
		// BUG(port): as in the original, a NULL source_microformats gives a 500.
		return nil, fmt.Errorf("read the microformats of webmention id=%d for a reply: they are NULL",
			webmention.ID)
	}
	// TODO(port): after parity, give Webmention a typed form of its microformats, so that
	// each caller does not parse the untyped maps again.
	var items []any
	if value, present := webmention.SourceMicroformats["items"]; present {
		list, ok := value.([]any)
		if !ok {
			return nil, fmt.Errorf("read the items of webmention id=%d for a reply: not a list",
				webmention.ID)
		}
		items = list
	}
	failure := fmt.Sprintf("Failed to build Face for webmention id=%d", webmention.ID)
	for _, rawItem := range items {
		item, ok := rawItem.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("read an item of webmention id=%d for a reply: not an object",
				webmention.ID)
		}
		itemType, ok := item["type"].([]any)
		if !ok || len(itemType) == 0 {
			// BUG(port): as in the original, an item without a type gives a 500.
			return nil, fmt.Errorf("read the type of an item of webmention id=%d for a reply: "+
				"no type", webmention.ID)
		}
		if itemType[0] == "h-entry" {
			props, ok := item["properties"].(map[string]any)
			if !ok {
				slog.Error(failure, "err", errors.New("h-entry has no properties"))
				break
			}
			var authors []any
			if value, present := props["author"]; present {
				list, ok := value.([]any)
				if !ok {
					slog.Error(failure, "err", errors.New("author of h-entry is not a list"))
					break
				}
				authors = list
			}
			face, err := parseFace(webmention, authors)
			if err != nil {
				slog.Error(failure, "err", fmt.Errorf("face of the reply: %w", err))
				break
			}
			if face == nil {
				slog.Info(fmt.Sprintf("Failed to build WebmentionReply/Face for webmention id=%d",
					webmention.ID))
				break
			}

			publishedAt := webmention.CreatedAt
			if value, present := props["published"]; present {
				published, _ := value.([]any)
				if len(published) == 0 {
					slog.Error(failure, "err", errors.New("published of h-entry is empty"))
					break
				}
				isodate, ok := published[0].(string)
				if !ok {
					slog.Error(failure, "err", errors.New("published of h-entry is not a string"))
					break
				}
				parsed, err := datetime.ParseIsoformat(isodate)
				if err != nil {
					slog.Error(failure, "err", fmt.Errorf("published of h-entry: %w", err))
					break
				}
				publishedAt = parsed.UTC()
			}

			contents, _ := props["content"].([]any)
			if len(contents) == 0 {
				slog.Error(failure, "err", errors.New("h-entry has no content"))
				break
			}
			// A content that is a plain string gives a nil map, so it has no "html".
			content, _ := contents[0].(map[string]any)
			html, ok := content["html"].(string)
			if !ok {
				slog.Error(failure, "err", errors.New("content of h-entry has no HTML"))
				break
			}
			urls, _ := props["url"].([]any)
			if len(urls) == 0 {
				slog.Error(failure, "err", errors.New("h-entry has no url"))
				break
			}
			rawURL, ok := urls[0].(string)
			if !ok {
				slog.Error(failure, "err", errors.New("url of h-entry is not a string"))
				break
			}
			replyURL, err := urlcheck.MakeAbsNonEmpty(rawURL, webmention.Source)
			if err != nil {
				slog.Error(failure, "err", fmt.Errorf("url of h-entry: %w", err))
				break
			}
			return &WebmentionReply{
				Face:         face,
				Content:      html,
				URL:          replyURL,
				PublishedAt:  publishedAt,
				InReplyTo:    webmention.Target,
				WebmentionID: webmention.ID,
			}, nil
		}
	}

	return nil, nil
}

// PORT STATUS: confidence=high todos=1
