package templates_test

import (
	"maps"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/nevkontakte/microblog.go/internal/app"
	"github.com/nevkontakte/microblog.go/internal/templates"
)

// The URLs of the files are on this server, so the media proxy keeps them as they are.
const (
	imageURL = localURL + "/image.png"
	videoURL = localURL + "/video.mp4"
)

// noteWith gives a Note of a remote actor with the other properties of its ActivityPub
// object from properties.
func noteWith(t testing.TB, properties app.RawObject) app.BaseObject {
	t.Helper()
	raw := app.RawObject{"id": remoteObjectID, "type": "Note", "attributedTo": remoteActorID}
	maps.Copy(raw, properties)
	object, err := app.NewRemoteObject(raw, remoteActor(t, remoteActorID, nil))
	if err != nil {
		t.Fatalf("want: app.NewRemoteObject(%v) returns no error; got: %v", raw, err)
	}
	return object
}

// attachmentItems returns the items of a Note with the properties properties.
func attachmentItems(t testing.TB, properties app.RawObject) []templates.AttachmentItem {
	t.Helper()
	items, err := templates.NewAttachmentItems(noteWith(t, properties))
	if err != nil {
		t.Fatalf("want: templates.NewAttachmentItems(%v) returns no error; got: %v",
			properties, err)
	}
	return items
}

// attachmentItem returns the item of a Note with the properties properties and with the
// one attachment attachment.
func attachmentItem(
	t testing.TB, properties app.RawObject, attachment map[string]any,
) templates.AttachmentItem {
	t.Helper()
	all := app.RawObject{"attachment": []any{attachment}}
	maps.Copy(all, properties)
	items := attachmentItems(t, all)
	if len(items) != 1 {
		t.Fatalf("want: templates.NewAttachmentItems(%v) returns 1 item; got: %+v", all, items)
	}
	return items[0]
}

func TestNewAttachmentItems(t *testing.T) {
	setConfig(t)
	const (
		linkURL = "https://remote.example/page"
		name    = "A cat"
	)
	properties := app.RawObject{"attachment": []any{
		map[string]any{
			"type": "Document", "mediaType": "image/png", "url": imageURL, "name": name,
		},
		map[string]any{"type": "Document", "mediaType": "video/mp4", "url": videoURL},
		map[string]any{"type": "Link", "href": linkURL},
	}}
	proxiedImageURL, resizedImageURL := imageURL, imageURL+"/740"
	proxiedVideoURL := videoURL
	imageType, videoType, imageName := "image/png", "video/mp4", name

	got := attachmentItems(t, properties)

	want := []templates.AttachmentItem{
		{
			Attachment: app.Attachment{
				Type: "Document", MediaType: &imageType, Name: &imageName, URL: imageURL,
				ProxiedURL: &proxiedImageURL, ResizedURL: &resizedImageURL,
			},
			Kind:        templates.AttachmentImage,
			Orientation: templates.OrientationUnknown,
			Name:        name,
			ProxiedURL:  imageURL,
			ImageURL:    resizedImageURL,
		},
		{
			Attachment: app.Attachment{
				Type: "Document", MediaType: &videoType, URL: videoURL,
				ProxiedURL: &proxiedVideoURL,
			},
			Kind:        templates.AttachmentVideo,
			Orientation: templates.OrientationUnknown,
			ProxiedURL:  videoURL,
			ImageURL:    videoURL,
		},
		{
			Attachment:  app.Attachment{Type: "Link", URL: linkURL},
			Kind:        templates.AttachmentLink,
			Orientation: templates.OrientationUnknown,
			// The original writes "None" for an attachment without a proxied URL.
			ProxiedURL: "None",
			ImageURL:   "None",
		},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("templates.NewAttachmentItems(%v) returned diff (-want,+got):\n%s",
			properties, diff)
	}
}

func TestNewAttachmentItemsKind(t *testing.T) {
	setConfig(t)
	tests := []struct {
		attachmentType, mediaType string
		want                      templates.AttachmentKind
	}{
		{attachmentType: "Image", want: templates.AttachmentImage},
		{attachmentType: "Document", mediaType: "image/png", want: templates.AttachmentImage},
		{attachmentType: "Video", want: templates.AttachmentVideo},
		{attachmentType: "Document", mediaType: "video/mp4", want: templates.AttachmentVideo},
		{attachmentType: "Audio", want: templates.AttachmentAudio},
		{attachmentType: "Document", mediaType: "audio/mpeg", want: templates.AttachmentAudio},
		{
			attachmentType: "Document",
			mediaType:      "application/pdf",
			want:           templates.AttachmentFile,
		},
	}
	for _, tt := range tests {
		t.Run(tt.attachmentType+" "+tt.mediaType, func(t *testing.T) {
			attachment := map[string]any{"type": tt.attachmentType, "url": localURL + "/file"}
			if tt.mediaType != "" {
				attachment["mediaType"] = tt.mediaType
			}

			got := attachmentItem(t, nil, attachment).Kind

			if got != tt.want {
				t.Errorf("want: templates.NewAttachmentItems(%v) gives the kind %q; got: %q",
					attachment, tt.want, got)
			}
		})
	}
}

func TestNewAttachmentItemsOrientation(t *testing.T) {
	setConfig(t)
	// A size is a float64, as encoding/json gives a number.
	tests := []struct {
		name string
		size map[string]any
		want templates.AttachmentOrientation
	}{
		{
			name: "higher than wide",
			size: map[string]any{"width": 1.0, "height": 2.0},
			want: templates.OrientationPortrait,
		},
		{
			name: "wider than high",
			size: map[string]any{"width": 2.0, "height": 1.0},
			want: templates.OrientationLandscape,
		},
		{
			name: "square",
			size: map[string]any{"width": 2.0, "height": 2.0},
			want: templates.OrientationLandscape,
		},
		{
			name: "the width 0 without a height",
			size: map[string]any{"width": 0.0},
			want: templates.OrientationUnknown,
		},
		{
			name: "a height without a width",
			size: map[string]any{"height": 2.0},
			want: templates.OrientationUnknown,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			attachment := map[string]any{"type": "Image", "url": imageURL}
			maps.Copy(attachment, tt.size)

			got := attachmentItem(t, nil, attachment).Orientation

			if got != tt.want {
				t.Errorf("want: templates.NewAttachmentItems(%v) gives the orientation %q; got: %q",
					attachment, tt.want, got)
			}
		})
	}
}

func TestNewAttachmentItemsSensitive(t *testing.T) {
	setConfig(t)
	tests := []struct {
		attachmentType string
		want           bool
	}{
		{attachmentType: "Image", want: true},
		{attachmentType: "Video", want: true},
		{attachmentType: "Audio"},
		{attachmentType: "Document"},
	}
	for _, tt := range tests {
		t.Run(tt.attachmentType, func(t *testing.T) {
			attachment := map[string]any{"type": tt.attachmentType, "url": localURL + "/file"}

			got := attachmentItem(t, app.RawObject{"sensitive": true}, attachment).Sensitive

			if got != tt.want {
				t.Errorf("want: templates.NewAttachmentItems(%v) of a sensitive object gives "+
					"Sensitive %t; got: %t", attachment, tt.want, got)
			}
		})
	}
}

func TestNewAttachmentItemsInlined(t *testing.T) {
	setConfig(t)
	content := `<p><img src="` + imageURL + `"><img src="` + videoURL + `"></p>`
	tests := []struct {
		name, attachmentType, url string
		want                      bool
	}{
		{name: "an image in the content", attachmentType: "Image", url: imageURL, want: true},
		{name: "another image", attachmentType: "Image", url: localURL + "/other.png"},
		{name: "a video with the URL of an image", attachmentType: "Video", url: videoURL},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			attachment := map[string]any{"type": tt.attachmentType, "url": tt.url}

			got := attachmentItem(t, app.RawObject{"content": content}, attachment).Inlined

			if got != tt.want {
				t.Errorf("want: templates.NewAttachmentItems(%v) with the content %q gives "+
					"Inlined %t; got: %t", attachment, content, tt.want, got)
			}
		})
	}
}

// NewAttachmentItems reads a value of the object only where the original reads it, so a
// bad value that the page does not need is not an error.
func TestNewAttachmentItemsErrors(t *testing.T) {
	setConfig(t)
	image := []any{map[string]any{"type": "Image", "url": imageURL}}
	file := []any{map[string]any{"type": "Document", "url": localURL + "/file"}}
	tests := []struct {
		name       string
		properties app.RawObject
		wantError  bool
	}{
		{
			name: "a width without a height",
			properties: app.RawObject{"attachment": []any{
				map[string]any{"type": "Image", "url": imageURL, "width": 1.0},
			}},
			wantError: true,
		},
		{
			name:       "a bad sensitive flag with an attachment",
			properties: app.RawObject{"sensitive": "yes", "attachment": file},
			wantError:  true,
		},
		{
			name:       "a bad sensitive flag without an attachment",
			properties: app.RawObject{"sensitive": "yes"},
		},
		{
			name:       "a bad content with an image",
			properties: app.RawObject{"content": 1.0, "attachment": image},
			wantError:  true,
		},
		{
			name:       "a bad content without an image",
			properties: app.RawObject{"content": 1.0, "attachment": file},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			object := noteWith(t, tt.properties)

			got, err := templates.NewAttachmentItems(object)

			if (err != nil) != tt.wantError {
				t.Errorf("want: templates.NewAttachmentItems(%v) returns an error: %t; "+
					"got: %+v, %v", tt.properties, tt.wantError, got, err)
			}
		})
	}
}

func TestAttachments(t *testing.T) {
	const (
		wrapper = `<div class="attachment-wrapper"> ` +
			`<label for="https://me.example/image.png" class="label-btn ` +
			`show-hide-sensitive-btn">show/hide sensitive content</label> <div> ` +
			`<div class="sensitive-attachment"> ` +
			`<input class="sensitive-attachment-state" type="checkbox" ` +
			`id="https://me.example/image.png" aria-hidden="true"> ` +
			`<div class="sensitive-attachment-box attachment-orientation-portrait"> ` +
			`<div></div>`
		plainStart = `<div class="attachment-item attachment-orientation-portrait">`
		image      = `<a class="media-link" href="https://me.example/image.png" ` +
			`target="_blank"> ` +
			`<img src="https://me.example/image.png/740" title="A cat" alt="A cat" ` +
			`class="attachment u-photo"> </a>`
	)
	tests := []struct {
		name      string
		sensitive bool
		want      []string
		notWant   []string
	}{
		{
			name:      "a sensitive image",
			sensitive: true,
			want:      []string{wrapper + " " + image + " </div> </div> </div> </div>"},
			notWant:   []string{"attachment-item"},
		},
		{
			name:    "an image",
			want:    []string{plainStart + " " + image + " </div>"},
			notWant: []string{"sensitive"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setConfig(t)
			items := []templates.AttachmentItem{{
				Kind:        templates.AttachmentImage,
				Orientation: templates.OrientationPortrait,
				Sensitive:   tt.sensitive,
				Name:        "A cat",
				ProxiedURL:  imageURL,
				ImageURL:    imageURL + "/740",
			}}

			got := renderPart(t, "attachments", items)

			checkFragments(t, `Templates.Render("attachments")`, got, tt.want, tt.notWant)
		})
	}
}

func TestOGMeta(t *testing.T) {
	const text = `<div> <a href="https://remote.example/page">A page</a> ` +
		`<small>Remote</small> </div>`
	tests := []struct {
		name string
		// image is the "image" of the entry: a string or nil.
		image   any
		want    []string
		notWant []string
	}{
		{
			name:  "with an image",
			image: imageURL,
			want: []string{
				`<div> <img src="https://me.example/image.png"> </div> ` + text,
			},
		},
		{
			name:    "without an image",
			want:    []string{`<div class="activity-og-meta"> ` + text},
			notWant: []string{"<img"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setConfig(t)
			entry := map[string]any{
				"url": "https://remote.example/page", "title": "A page",
				"site_name": "Remote", "image": tt.image,
			}

			got := renderPart(t, "og_meta", entry)

			checkFragments(t, `Templates.Render("og_meta")`, got, tt.want, tt.notWant)
		})
	}
}
