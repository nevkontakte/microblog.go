// Translated from app/templates/utils.html.

package templates

import (
	"fmt"

	"github.com/nevkontakte/microblog.go/internal/app"
)

// AttachmentKind is how a page shows an attachment.
type AttachmentKind string

const (
	// AttachmentImage is shown as an image.
	AttachmentImage AttachmentKind = "image"
	// AttachmentVideo is shown as a video player.
	AttachmentVideo AttachmentKind = "video"
	// AttachmentAudio is shown as an audio player.
	AttachmentAudio AttachmentKind = "audio"
	// AttachmentLink is a link of the type "Link", shown as its URL.
	AttachmentLink AttachmentKind = "link"
	// AttachmentFile is any other file, shown as a link with its name.
	AttachmentFile AttachmentKind = "file"
)

// AttachmentOrientation is the shape of an attachment. It is part of a CSS class.
type AttachmentOrientation string

const (
	// OrientationPortrait is an attachment that is higher than it is wide.
	OrientationPortrait AttachmentOrientation = "portrait"
	// OrientationLandscape is an attachment that is at least as wide as it is high.
	OrientationLandscape AttachmentOrientation = "landscape"
	// OrientationUnknown is an attachment without a width, or with the width 0.
	OrientationUnknown AttachmentOrientation = "unknown"
)

// AttachmentItem is one attachment of an object, as the template "attachments" shows it.
// NewAttachmentItems makes it.
type AttachmentItem struct {
	app.Attachment

	// Kind is how the page shows the attachment.
	Kind AttachmentKind
	// Orientation is the shape that the width and the height give.
	Orientation AttachmentOrientation
	// Sensitive is true when the object is sensitive and the attachment is an image or a
	// video. Then the page hides it behind a button.
	Sensitive bool
	// Inlined is true when the content of the object already shows an image with the URL of
	// the attachment.
	Inlined bool
	// Name is the name of the attachment, or "" when it has none.
	Name string
	// ProxiedURL is the URL of the file through the media proxy, or "None" when the
	// attachment has none, as a link.
	ProxiedURL string
	// ImageURL is the source of the image: the resized URL, or else ProxiedURL.
	ImageURL string
}

// NewAttachmentItems returns the attachments of object for the template "attachments". It
// leaves out the attachments of the type "PropertyValue". The result is empty when object
// has no other attachment. It returns the errors of Attachments, Sensitive and
// InlinedImages of object, where the original reads these values, and an error when an
// attachment has a width other than 0 and no height.
func NewAttachmentItems(object app.BaseObject) ([]AttachmentItem, error) {
	attachments, err := object.Attachments()
	if err != nil {
		return nil, fmt.Errorf("read the attachments to show: %w", err)
	}
	// The original reads the sensitive flag only for an object with an attachment, and the
	// inlined images only for an object with an image. Read them at the same points, so
	// that a bad value fails the same pages.
	var inlinedImages map[string]struct{}
	items := []AttachmentItem{}
	for _, attachment := range attachments {
		if attachment.Type == "PropertyValue" {
			continue
		}
		item := AttachmentItem{Attachment: attachment, Orientation: OrientationUnknown}

		switch {
		case attachment.Type == "Image" || hasMediaType(attachment, "image"):
			item.Kind = AttachmentImage
		case attachment.Type == "Video" || hasMediaType(attachment, "video"):
			item.Kind = AttachmentVideo
		case attachment.Type == "Audio" || hasMediaType(attachment, "audio"):
			item.Kind = AttachmentAudio
		case attachment.Type == "Link":
			item.Kind = AttachmentLink
		default:
			item.Kind = AttachmentFile
		}

		if attachment.Width != nil && *attachment.Width != 0 {
			// BUG(port): the original compares the width with None here, and the page fails.
			if attachment.Height == nil {
				return nil, fmt.Errorf(
					"find the orientation of the attachment %s: it has a width and no height",
					attachment.URL)
			}
			item.Orientation = OrientationLandscape
			if *attachment.Width < *attachment.Height {
				item.Orientation = OrientationPortrait
			}
		}

		sensitive, err := object.Sensitive()
		if err != nil {
			return nil, fmt.Errorf("read the sensitive flag for the attachments: %w", err)
		}
		item.Sensitive = sensitive &&
			(item.Kind == AttachmentImage || item.Kind == AttachmentVideo)
		if item.Kind == AttachmentImage {
			if inlinedImages == nil {
				inlinedImages, err = object.InlinedImages()
				if err != nil {
					return nil, fmt.Errorf("read the inlined images for the attachments: %w", err)
				}
			}
			_, item.Inlined = inlinedImages[attachment.URL]
		}
		if attachment.Name != nil {
			item.Name = *attachment.Name
		}

		// BUG(port): the original writes "None" for an attachment without a proxied URL. A
		// remote object can send a null "proxiedUrl" for an image or a video.
		item.ProxiedURL = "None"
		if attachment.ProxiedURL != nil {
			item.ProxiedURL = *attachment.ProxiedURL
		}
		item.ImageURL = item.ProxiedURL
		if attachment.ResizedURL != nil && *attachment.ResizedURL != "" {
			item.ImageURL = *attachment.ResizedURL
		}

		items = append(items, item)
	}
	return items, nil
}

// PORT STATUS: confidence=high todos=0
