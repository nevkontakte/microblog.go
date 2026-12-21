package app

import (
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/nevkontakte/microblog.go/internal/config"
	"github.com/nevkontakte/microblog.go/internal/media"
)

// mediaBaseURL is the base URL of the server in the tests of the attachments. The media
// proxy leaves a URL that starts with it as it is.
const mediaBaseURL = "https://me.example"

// setMediaConfig sets the configuration that the media proxy needs for the test, and
// restores it when the test ends.
func setMediaConfig(t testing.TB) {
	t.Helper()
	oldCfg, oldBase := config.Cfg, config.BaseURL
	t.Cleanup(func() { config.Cfg, config.BaseURL = oldCfg, oldBase })
	config.Cfg = &config.Config{Secret: "s3cret"}
	config.BaseURL = mediaBaseURL
}

// idActor is a BaseActor that knows only its ID and its followers collection. The
// embedded nil interface makes any other method panic.
type idActor struct {
	BaseActor
	id        string
	followers string
}

func (a idActor) APID() string                  { return a.id }
func (a idActor) FollowersCollectionID() string { return a.followers }

func TestObjectDataIsFrom(t *testing.T) {
	o := ObjectData{}
	if o.IsFromDB() || o.IsFromInbox() || o.IsFromOutbox() {
		t.Errorf("want: ObjectData.IsFromDB, IsFromInbox and IsFromOutbox return false; got: %v, %v, %v", o.IsFromDB(), o.IsFromInbox(), o.IsFromOutbox())
	}
}

func TestObjectDataAPType(t *testing.T) {
	tests := []struct {
		name    string
		obj     ObjectData
		want    string
		wantErr bool
	}{
		{"string", ObjectData{"type": "Note"}, "Note", false},
		{"list takes the first", ObjectData{"type": []any{"Note", "Other"}}, "Note", false},
		{"missing", ObjectData{}, "", true},
		{"empty list", ObjectData{"type": []any{}}, "", true},
		{"not a string", ObjectData{"type": 5.0}, "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.obj.APType()
			if (err != nil) != tt.wantErr {
				t.Fatalf("want: ObjectData(%v).APType() returns an error: %v; got: %v", tt.obj, tt.wantErr, err)
			}
			if got != tt.want {
				t.Errorf("want: ObjectData(%v).APType() returns %q; got: %q", tt.obj, tt.want, got)
			}
		})
	}
}

func TestObjectDataAPID(t *testing.T) {
	tests := []struct {
		name    string
		obj     ObjectData
		want    string
		wantErr bool
	}{
		{"string", ObjectData{"id": "https://a.example/1"}, "https://a.example/1", false},
		{"object with an id", ObjectData{"id": map[string]any{"id": "https://a.example/2"}}, "https://a.example/2", false},
		{"missing", ObjectData{}, "", true},
		{"not a string", ObjectData{"id": 5.0}, "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.obj.APID()
			if (err != nil) != tt.wantErr {
				t.Fatalf("want: ObjectData(%v).APID() returns an error: %v; got: %v", tt.obj, tt.wantErr, err)
			}
			if got != tt.want {
				t.Errorf("want: ObjectData(%v).APID() returns %q; got: %q", tt.obj, tt.want, got)
			}
		})
	}
}

func TestObjectDataAPActorID(t *testing.T) {
	tests := []struct {
		name    string
		obj     ObjectData
		want    string
		wantErr bool
	}{
		{"attributedTo", ObjectData{"attributedTo": "https://a.example/u"}, "https://a.example/u", false},
		{"actor", ObjectData{"actor": "https://b.example/u"}, "https://b.example/u", false},
		{"no actor", ObjectData{"type": "Note"}, "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.obj.APActorID()
			if (err != nil) != tt.wantErr {
				t.Fatalf("want: ObjectData(%v).APActorID() returns an error: %v; got: %v", tt.obj, tt.wantErr, err)
			}
			if got != tt.want {
				t.Errorf("want: ObjectData(%v).APActorID() returns %q; got: %q", tt.obj, tt.want, got)
			}
		})
	}
}

func TestObjectDataAPPublishedAt(t *testing.T) {
	published := time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)
	created := time.Date(2023, 5, 6, 7, 8, 9, 0, time.UTC)
	tests := []struct {
		name    string
		obj     ObjectData
		want    time.Time
		wantOK  bool
		wantErr bool
	}{
		{"published", ObjectData{"published": "2024-01-02T03:04:05Z"}, published, true, false},
		{"published with an offset", ObjectData{"published": "2024-01-02T04:04:05+01:00"}, published, true, false},
		{"created", ObjectData{"created": "2023-05-06T07:08:09Z"}, created, true, false},
		{"published wins over created", ObjectData{"published": "2024-01-02T03:04:05Z", "created": "2023-05-06T07:08:09Z"}, published, true, false},
		{"missing", ObjectData{}, time.Time{}, false, false},
		{"invalid published", ObjectData{"published": "yesterday"}, time.Time{}, false, true},
		{"published is not a string", ObjectData{"published": 5.0}, time.Time{}, false, true},
		{"invalid created", ObjectData{"created": "yesterday"}, time.Time{}, false, true},
		{"created is not a string", ObjectData{"created": 5.0}, time.Time{}, false, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok, err := tt.obj.APPublishedAt()
			if (err != nil) != tt.wantErr {
				t.Fatalf("want: ObjectData(%v).APPublishedAt() returns an error: %v; got: %v", tt.obj, tt.wantErr, err)
			}
			if ok != tt.wantOK {
				t.Errorf("want: ObjectData(%v).APPublishedAt() reports a time: %v; got: %v", tt.obj, tt.wantOK, ok)
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("ObjectData(%v).APPublishedAt() returned diff (-want,+got):\n%s", tt.obj, diff)
			}
		})
	}
}

func TestObjectDataAPContext(t *testing.T) {
	tests := []struct {
		name    string
		obj     ObjectData
		want    *string
		wantErr bool
	}{
		{"context", ObjectData{"context": "https://a.example/ctx"}, new("https://a.example/ctx"), false},
		{"conversation", ObjectData{"conversation": "https://a.example/conv"}, new("https://a.example/conv"), false},
		{"context wins over conversation", ObjectData{"context": "c", "conversation": "v"}, new("c"), false},
		{"empty context falls back to conversation", ObjectData{"context": "", "conversation": "v"}, new("v"), false},
		{"neither", ObjectData{}, nil, false},
		{"null conversation", ObjectData{"conversation": nil}, nil, false},
		{"context is not a string", ObjectData{"context": map[string]any{"id": "c"}}, nil, true},
		{"conversation is not a string", ObjectData{"conversation": 5.0}, nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.obj.APContext()
			if (err != nil) != tt.wantErr {
				t.Fatalf("want: ObjectData(%v).APContext() returns an error: %v; got: %v", tt.obj, tt.wantErr, err)
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("ObjectData(%v).APContext() returned diff (-want,+got):\n%s", tt.obj, diff)
			}
		})
	}
}

func TestObjectDataSensitive(t *testing.T) {
	tests := []struct {
		name    string
		obj     ObjectData
		want    bool
		wantErr bool
	}{
		{"missing", ObjectData{}, false, false},
		{"null", ObjectData{"sensitive": nil}, false, false},
		{"true", ObjectData{"sensitive": true}, true, false},
		{"false", ObjectData{"sensitive": false}, false, false},
		{"not a boolean", ObjectData{"sensitive": "true"}, false, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.obj.Sensitive()
			if (err != nil) != tt.wantErr {
				t.Fatalf("want: ObjectData(%v).Sensitive() returns an error: %v; got: %v", tt.obj, tt.wantErr, err)
			}
			if got != tt.want {
				t.Errorf("want: ObjectData(%v).Sensitive() returns %v; got: %v", tt.obj, tt.want, got)
			}
		})
	}
}

func TestObjectDataTags(t *testing.T) {
	tag1 := map[string]any{"type": "Hashtag", "name": "#go"}
	tag2 := map[string]any{"type": "Mention", "name": "@a@b.example"}
	tests := []struct {
		name    string
		obj     ObjectData
		want    []RawObject
		wantErr bool
	}{
		{"missing", ObjectData{}, nil, false},
		{"empty list", ObjectData{"tag": []any{}}, []RawObject{}, false},
		{"one object", ObjectData{"tag": tag1}, []RawObject{tag1}, false},
		{"list", ObjectData{"tag": []any{tag1, RawObject(tag2)}}, []RawObject{tag1, tag2}, false},
		{"tag is a link string", ObjectData{"tag": []any{"https://a.example/tag"}}, nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.obj.Tags()
			if (err != nil) != tt.wantErr {
				t.Fatalf("want: ObjectData(%v).Tags() returns an error: %v; got: %v", tt.obj, tt.wantErr, err)
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("ObjectData(%v).Tags() returned diff (-want,+got):\n%s", tt.obj, diff)
			}
		})
	}
}

func TestObjectDataContent(t *testing.T) {
	tests := []struct {
		name    string
		obj     ObjectData
		want    *string
		wantErr bool
	}{
		{"missing", ObjectData{}, nil, false},
		{"empty", ObjectData{"content": ""}, nil, false},
		{"null", ObjectData{"content": nil}, nil, false},
		{"html is kept", ObjectData{"content": "<p>hi *there*</p>"}, new("<p>hi *there*</p>"), false},
		{"html media type is kept", ObjectData{"content": "<p>hi</p>", "mediaType": "text/html"}, new("<p>hi</p>"), false},
		{"markdown is converted", ObjectData{"content": "**hi**", "mediaType": "text/markdown"}, new("<p><strong>hi</strong></p>\n"), false},
		{"not a string", ObjectData{"content": 5.0}, nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.obj.Content()
			if (err != nil) != tt.wantErr {
				t.Fatalf("want: ObjectData(%v).Content() returns an error: %v; got: %v", tt.obj, tt.wantErr, err)
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("ObjectData(%v).Content() returned diff (-want,+got):\n%s", tt.obj, diff)
			}
		})
	}
}

func TestObjectDataSummaryAndName(t *testing.T) {
	methods := []struct {
		name string
		key  string
		call func(ObjectData) (*string, error)
	}{
		{"Summary", "summary", ObjectData.Summary},
		{"Name", "name", ObjectData.Name},
	}
	for _, m := range methods {
		tests := []struct {
			name    string
			obj     ObjectData
			want    *string
			wantErr bool
		}{
			{"missing", ObjectData{}, nil, false},
			{"null", ObjectData{m.key: nil}, nil, false},
			{"string", ObjectData{m.key: "text"}, new("text"), false},
			{"empty string is kept", ObjectData{m.key: ""}, new(""), false},
			{"not a string", ObjectData{m.key: 5.0}, nil, true},
		}
		for _, tt := range tests {
			t.Run(m.name+" "+tt.name, func(t *testing.T) {
				got, err := m.call(tt.obj)
				if (err != nil) != tt.wantErr {
					t.Fatalf("want: ObjectData(%v).%s() returns an error: %v; got: %v", tt.obj, m.name, tt.wantErr, err)
				}
				if diff := cmp.Diff(tt.want, got); diff != "" {
					t.Errorf("ObjectData(%v).%s() returned diff (-want,+got):\n%s", tt.obj, m.name, diff)
				}
			})
		}
	}
}

func TestObjectDataPermalinkID(t *testing.T) {
	tests := []struct {
		name    string
		obj     ObjectData
		want    string
		wantErr bool
	}{
		// printf 'https://a.example/1' | md5sum
		{"md5 of the ID", ObjectData{"id": "https://a.example/1"}, "permalink-d184f307538b5cdcc3a4c54414449ea6", false},
		{"no ID", ObjectData{}, "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.obj.PermalinkID()
			if (err != nil) != tt.wantErr {
				t.Fatalf("want: ObjectData(%v).PermalinkID() returns an error: %v; got: %v", tt.obj, tt.wantErr, err)
			}
			if got != tt.want {
				t.Errorf("want: ObjectData(%v).PermalinkID() returns %q; got: %q", tt.obj, tt.want, got)
			}
		})
	}
}

func TestObjectDataActivityObjectAPID(t *testing.T) {
	tests := []struct {
		name    string
		obj     ObjectData
		want    *string
		wantErr bool
	}{
		{"no object", ObjectData{"type": "Create"}, nil, false},
		{"string", ObjectData{"object": "https://a.example/1"}, new("https://a.example/1"), false},
		{"object", ObjectData{"object": map[string]any{"id": "https://a.example/2"}}, new("https://a.example/2"), false},
		{"object without an ID", ObjectData{"object": map[string]any{}}, nil, true},
		{"not an ID", ObjectData{"object": 5.0}, nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.obj.ActivityObjectAPID()
			if (err != nil) != tt.wantErr {
				t.Fatalf("want: ObjectData(%v).ActivityObjectAPID() returns an error: %v; got: %v", tt.obj, tt.wantErr, err)
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("ObjectData(%v).ActivityObjectAPID() returned diff (-want,+got):\n%s", tt.obj, diff)
			}
		})
	}
}

func TestObjectDataInReplyTo(t *testing.T) {
	tests := []struct {
		name    string
		obj     ObjectData
		want    *string
		wantErr bool
	}{
		{"missing", ObjectData{}, nil, false},
		{"null", ObjectData{"inReplyTo": nil}, nil, false},
		{"string", ObjectData{"inReplyTo": "https://a.example/1"}, new("https://a.example/1"), false},
		{"not a string", ObjectData{"inReplyTo": map[string]any{"id": "https://a.example/1"}}, nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.obj.InReplyTo()
			if (err != nil) != tt.wantErr {
				t.Fatalf("want: ObjectData(%v).InReplyTo() returns an error: %v; got: %v", tt.obj, tt.wantErr, err)
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("ObjectData(%v).InReplyTo() returned diff (-want,+got):\n%s", tt.obj, diff)
			}
		})
	}
}

func TestObjectDataIsLocalReply(t *testing.T) {
	setLocalActorID(t)
	tests := []struct {
		name    string
		obj     ObjectData
		want    bool
		wantErr bool
	}{
		{"reply to a local object", ObjectData{"inReplyTo": localActorID + "o/1", "content": "hi"}, true, false},
		{"vote without a content", ObjectData{"inReplyTo": localActorID + "o/1", "name": "Yes"}, false, false},
		{"reply to a remote object", ObjectData{"inReplyTo": "https://a.example/1", "content": "hi"}, false, false},
		{"no inReplyTo", ObjectData{"content": "hi"}, false, false},
		{"empty inReplyTo", ObjectData{"inReplyTo": "", "content": "hi"}, false, false},
		{"inReplyTo is not a string", ObjectData{"inReplyTo": 5.0}, false, true},
		{"content is not a string", ObjectData{"inReplyTo": localActorID + "o/1", "content": 5.0}, false, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.obj.IsLocalReply()
			if (err != nil) != tt.wantErr {
				t.Fatalf("want: ObjectData(%v).IsLocalReply() returns an error: %v; got: %v", tt.obj, tt.wantErr, err)
			}
			if got != tt.want {
				t.Errorf("want: ObjectData(%v).IsLocalReply() returns %v; got: %v", tt.obj, tt.want, got)
			}
		})
	}
}

// TestObjectDataIsInReplyToFromInbox tests only the cases that do not compare with the ID
// of the local actor: LocalActor is not set in the unit tests.
func TestObjectDataIsInReplyToFromInbox(t *testing.T) {
	tests := []struct {
		name    string
		obj     ObjectData
		want    bool
		wantErr bool
	}{
		{"no inReplyTo", ObjectData{}, false, false},
		{"empty inReplyTo", ObjectData{"inReplyTo": ""}, false, false},
		{"inReplyTo is not a string", ObjectData{"inReplyTo": 5.0}, false, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.obj.IsInReplyToFromInbox()
			if (err != nil) != tt.wantErr {
				t.Fatalf("want: ObjectData(%v).IsInReplyToFromInbox() returns an error: %v; got: %v", tt.obj, tt.wantErr, err)
			}
			if got != tt.want {
				t.Errorf("want: ObjectData(%v).IsInReplyToFromInbox() returns %v; got: %v", tt.obj, tt.want, got)
			}
		})
	}
}

func TestObjectDataHasLDSignature(t *testing.T) {
	tests := []struct {
		name string
		obj  ObjectData
		want bool
	}{
		{"missing", ObjectData{}, false},
		{"null", ObjectData{"signature": nil}, false},
		{"empty", ObjectData{"signature": map[string]any{}}, false},
		{"present", ObjectData{"signature": map[string]any{"type": "RsaSignature2017"}}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.obj.HasLDSignature(); got != tt.want {
				t.Errorf("want: ObjectData(%v).HasLDSignature() returns %v; got: %v", tt.obj, tt.want, got)
			}
		})
	}
}

func TestObjectDataInlinedImages(t *testing.T) {
	tests := []struct {
		name    string
		obj     ObjectData
		want    map[string]struct{}
		wantErr bool
	}{
		{"no content", ObjectData{}, map[string]struct{}{}, false},
		{"no image", ObjectData{"content": "<p>hi</p>"}, map[string]struct{}{}, false},
		{
			"two images",
			ObjectData{"content": `<p><img src="https://a.example/1.png"></p><img src="https://a.example/2.png">`},
			map[string]struct{}{"https://a.example/1.png": {}, "https://a.example/2.png": {}},
			false,
		},
		{
			"same image twice",
			ObjectData{"content": `<img src="https://a.example/1.png"><img src="https://a.example/1.png">`},
			map[string]struct{}{"https://a.example/1.png": {}},
			false,
		},
		{"image without src", ObjectData{"content": `<img alt="x">`}, map[string]struct{}{}, false},
		{"image with an empty src", ObjectData{"content": `<img src="">`}, map[string]struct{}{}, false},
		{
			"first of two src attributes",
			ObjectData{"content": `<img src="https://a.example/1.png" src="https://a.example/2.png">`},
			map[string]struct{}{"https://a.example/1.png": {}},
			false,
		},
		{
			"image in noscript",
			ObjectData{"content": `<noscript><img src="https://a.example/n.png"></noscript>`},
			map[string]struct{}{"https://a.example/n.png": {}},
			false,
		},
		{
			"image in markdown content",
			ObjectData{"content": "![alt](https://a.example/m.png)", "mediaType": "text/markdown"},
			map[string]struct{}{"https://a.example/m.png": {}},
			false,
		},
		{"content is not a string", ObjectData{"content": 5.0}, nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.obj.InlinedImages()
			if (err != nil) != tt.wantErr {
				t.Fatalf("want: ObjectData(%v).InlinedImages() returns an error: %v; got: %v", tt.obj, tt.wantErr, err)
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("ObjectData(%v).InlinedImages() returned diff (-want,+got):\n%s", tt.obj, diff)
			}
		})
	}
}

func TestObjectDataAttachments(t *testing.T) {
	setMediaConfig(t)
	const (
		imageURL = mediaBaseURL + "/uploads/a.png"
		pdfURL   = mediaBaseURL + "/uploads/a.pdf"
		videoURL = mediaBaseURL + "/uploads/v.mp4"
		hlsURL   = mediaBaseURL + "/uploads/v.m3u8"
	)
	note := func(attachment any) ObjectData {
		return ObjectData{"type": "Note", "attachment": attachment}
	}
	tests := []struct {
		name    string
		obj     ObjectData
		want    []Attachment
		wantErr bool
	}{
		{"no attachment", ObjectData{"type": "Note"}, []Attachment{}, false},
		{
			"image",
			note([]any{map[string]any{
				"type": "Image", "mediaType": "image/png", "url": imageURL, "name": "alt text", "width": 10.0, "height": 20.0,
			}}),
			[]Attachment{{
				Type: "Image", MediaType: new("image/png"), Name: new("alt text"), URL: imageURL,
				ProxiedURL: new(imageURL), ResizedURL: new(imageURL + "/740"), Width: new(10), Height: new(20),
			}},
			false,
		},
		{
			"document has no resized URL",
			note(map[string]any{"type": "Document", "mediaType": "application/pdf", "url": pdfURL}),
			[]Attachment{{Type: "Document", MediaType: new("application/pdf"), URL: pdfURL, ProxiedURL: new(pdfURL)}},
			false,
		},
		{
			"attachment without a media type has no resized URL",
			note([]any{map[string]any{"type": "Image", "url": imageURL}}),
			[]Attachment{{Type: "Image", URL: imageURL, ProxiedURL: new(imageURL)}},
			false,
		},
		{
			"PropertyValue is skipped",
			note([]any{
				map[string]any{"type": "PropertyValue", "name": "Website", "value": "x"},
				map[string]any{"type": "Document", "mediaType": "application/pdf", "url": pdfURL},
			}),
			[]Attachment{{Type: "Document", MediaType: new("application/pdf"), URL: pdfURL, ProxiedURL: new(pdfURL)}},
			false,
		},
		{
			"link",
			note([]any{map[string]any{"type": "Link", "href": "https://a.example/page"}}),
			[]Attachment{{Type: "Link", URL: "https://a.example/page"}},
			false,
		},
		{"link without an href", note([]any{map[string]any{"type": "Link"}}), nil, true},
		{"attachment without a url", note([]any{map[string]any{"type": "Image"}}), nil, true},
		{"attachment is a link string", note([]any{"https://a.example/1.png"}), nil, true},
		{"object without a type", ObjectData{"attachment": []any{}}, nil, true},
		{
			"video links of a non-video are ignored",
			ObjectData{"type": "Note", "url": []any{map[string]any{"type": "Link", "mediaType": "video/mp4", "href": videoURL}}},
			[]Attachment{},
			false,
		},
		{
			"video link of a Video",
			ObjectData{"type": "Video", "url": []any{
				map[string]any{"type": "Link", "mediaType": "text/html", "href": "https://a.example/watch"},
				"https://a.example/plain-string",
				map[string]any{"type": "Link", "mediaType": "video/mp4", "href": videoURL},
				map[string]any{"type": "Link", "mediaType": "video/webm", "href": mediaBaseURL + "/uploads/v.webm"},
			}},
			[]Attachment{{Type: "Video", MediaType: new("video/mp4"), URL: videoURL, ProxiedURL: new(videoURL)}},
			false,
		},
		{
			"HLS tag of a Video",
			ObjectData{"type": "Video", "url": []any{
				map[string]any{"type": "Link", "mediaType": "application/x-mpegURL", "href": hlsURL, "tag": []any{
					map[string]any{"type": "Infohash", "name": "abc"},
					map[string]any{"type": "Link", "mediaType": "video/mp4", "href": videoURL},
				}},
			}},
			[]Attachment{{Type: "Video", MediaType: new("video/mp4"), URL: videoURL, ProxiedURL: new(videoURL)}},
			false,
		},
		{
			"HLS link without a video tag",
			ObjectData{"type": "Video", "url": []any{
				map[string]any{"type": "Link", "mediaType": "application/x-mpegURL", "href": hlsURL, "tag": []any{
					map[string]any{"type": "Link", "mediaType": "image/jpeg", "href": mediaBaseURL + "/uploads/i.jpg"},
				}},
			}},
			[]Attachment{},
			false,
		},
		{
			"attachments come before the video links",
			ObjectData{
				"type":       "Video",
				"attachment": []any{map[string]any{"type": "Document", "mediaType": "application/pdf", "url": pdfURL}},
				"url":        []any{map[string]any{"type": "Link", "mediaType": "video/mp4", "href": videoURL}},
			},
			[]Attachment{
				{Type: "Document", MediaType: new("application/pdf"), URL: pdfURL, ProxiedURL: new(pdfURL)},
				{Type: "Video", MediaType: new("video/mp4"), URL: videoURL, ProxiedURL: new(videoURL)},
			},
			false,
		},
		{
			"video link without an href",
			ObjectData{"type": "Video", "url": []any{map[string]any{"type": "Link", "mediaType": "video/mp4"}}},
			nil,
			true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.obj.Attachments()
			if (err != nil) != tt.wantErr {
				t.Fatalf("want: ObjectData(%v).Attachments() returns an error: %v; got: %v", tt.obj, tt.wantErr, err)
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("ObjectData(%v).Attachments() returned diff (-want,+got):\n%s", tt.obj, diff)
			}
		})
	}
}

func TestObjectDataAttachmentsProxiesRemoteURL(t *testing.T) {
	setMediaConfig(t)
	const remoteURL = "https://remote.example/a.png"
	obj := ObjectData{"type": "Note", "attachment": []any{map[string]any{"type": "Image", "mediaType": "image/png", "url": remoteURL}}}

	got, err := obj.Attachments()
	if err != nil {
		t.Fatalf("want: ObjectData(%v).Attachments() returns no error; got: %v", obj, err)
	}

	proxied := media.ProxiedMediaURL(remoteURL)
	if proxied == remoteURL {
		t.Fatalf("want: media.ProxiedMediaURL(%q) returns a proxy URL; got: the URL itself", remoteURL)
	}
	want := []Attachment{{
		Type: "Image", MediaType: new("image/png"), URL: remoteURL,
		ProxiedURL: new(proxied), ResizedURL: new(proxied + "/740"),
	}}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("ObjectData(%v).Attachments() returned diff (-want,+got):\n%s", obj, diff)
	}
}

func TestAttachmentMimetype(t *testing.T) {
	tests := []struct {
		name       string
		attachment Attachment
		want       string
	}{
		{"explicit media type", Attachment{MediaType: new("image/png"), URL: "https://a.example/x"}, "png"},
		{"explicit media type keeps its parameters", Attachment{MediaType: new("text/html; charset=utf-8"), URL: "https://a.example/x"}, "html; charset=utf-8"},
		{"guessed from the URL", Attachment{URL: "https://a.example/x.png"}, "png"},
		{"guessed type has no charset", Attachment{URL: "https://a.example/x.html"}, "html"},
		{"empty media type is guessed", Attachment{MediaType: new(""), URL: "https://a.example/x.png"}, "png"},
		{"query is not part of the extension", Attachment{URL: "https://a.example/x.png?size=large"}, "png"},
		{"unknown extension", Attachment{URL: "https://a.example/x.unknownext"}, "unknown"},
		{"no extension", Attachment{URL: "https://a.example/x"}, "unknown"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.attachment.Mimetype(); got != tt.want {
				t.Errorf("want: Attachment(%+v).Mimetype() returns %q; got: %q", tt.attachment, tt.want, got)
			}
		})
	}
}

func TestObjectDataURL(t *testing.T) {
	tests := []struct {
		name    string
		obj     ObjectData
		want    string
		wantErr bool
	}{
		{"string url", ObjectData{"id": "https://a.example/id", "url": "https://a.example/page"}, "https://a.example/page", false},
		{
			"link with a type Link",
			ObjectData{"id": "https://a.example/id", "url": []any{map[string]any{"type": "Link", "href": "https://a.example/link"}}},
			"https://a.example/link", false,
		},
		{
			"single link object",
			ObjectData{"id": "https://a.example/id", "url": map[string]any{"type": "Link", "href": "https://a.example/link"}},
			"https://a.example/link", false,
		},
		{
			"first text/html item",
			ObjectData{"id": "https://a.example/id", "url": []any{
				map[string]any{"mediaType": "image/png", "href": "https://a.example/image"},
				map[string]any{"mediaType": "text/html", "href": "https://a.example/html"},
			}},
			"https://a.example/html", false,
		},
		{
			"no usable item falls back to the ID",
			ObjectData{"id": "https://a.example/id", "url": []any{map[string]any{"mediaType": "image/png", "href": "https://a.example/image"}}},
			"https://a.example/id", false,
		},
		{"empty list falls back to the ID", ObjectData{"id": "https://a.example/id", "url": []any{}}, "https://a.example/id", false},
		{"empty string falls back to the ID", ObjectData{"id": "https://a.example/id", "url": ""}, "https://a.example/id", false},
		{"missing url falls back to the ID", ObjectData{"id": "https://a.example/id"}, "https://a.example/id", false},
		{"item is a string", ObjectData{"id": "https://a.example/id", "url": []any{5.0}}, "", true},
		{"item without a media type", ObjectData{"id": "https://a.example/id", "url": []any{map[string]any{"href": "https://a.example/x"}}}, "", true},
		{"link without an href", ObjectData{"id": "https://a.example/id", "url": []any{map[string]any{"type": "Link"}}}, "", true},
		{"html item without an href", ObjectData{"id": "https://a.example/id", "url": []any{map[string]any{"mediaType": "text/html"}}}, "", true},
		{"no url and no ID", ObjectData{}, "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.obj.URL()
			if (err != nil) != tt.wantErr {
				t.Fatalf("want: ObjectData(%v).URL() returns an error: %v; got: %v", tt.obj, tt.wantErr, err)
			}
			if got != tt.want {
				t.Errorf("want: ObjectData(%v).URL() returns %q; got: %q", tt.obj, tt.want, got)
			}
		})
	}
}

func TestObjectDataIsOneOfPoll(t *testing.T) {
	tests := []struct {
		name string
		obj  ObjectData
		want bool
	}{
		{"oneOf", ObjectData{"oneOf": []any{map[string]any{"name": "a"}}}, true},
		{"empty oneOf", ObjectData{"oneOf": []any{}}, false},
		{"anyOf", ObjectData{"anyOf": []any{map[string]any{"name": "a"}}}, false},
		{"not a poll", ObjectData{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.obj.IsOneOfPoll(); got != tt.want {
				t.Errorf("want: ObjectData(%v).IsOneOfPoll() returns %v; got: %v", tt.obj, tt.want, got)
			}
		})
	}
}

func TestObjectDataPollItems(t *testing.T) {
	yes := map[string]any{"name": "Yes"}
	no := map[string]any{"name": "No"}
	tests := []struct {
		name    string
		obj     ObjectData
		want    []RawObject
		wantErr bool
	}{
		{"oneOf", ObjectData{"oneOf": []any{yes, no}}, []RawObject{yes, no}, false},
		{"anyOf", ObjectData{"anyOf": []any{yes, no}}, []RawObject{yes, no}, false},
		{"oneOf wins over anyOf", ObjectData{"oneOf": []any{yes}, "anyOf": []any{no}}, []RawObject{yes}, false},
		{"empty oneOf falls back to anyOf", ObjectData{"oneOf": []any{}, "anyOf": []any{no}}, []RawObject{no}, false},
		{"neither", ObjectData{}, nil, false},
		{"empty list", ObjectData{"oneOf": []any{}}, nil, false},
		{"not a list", ObjectData{"oneOf": "Yes"}, nil, true},
		{"item is not an object", ObjectData{"oneOf": []any{"Yes"}}, nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.obj.PollItems()
			if (err != nil) != tt.wantErr {
				t.Fatalf("want: ObjectData(%v).PollItems() returns an error: %v; got: %v", tt.obj, tt.wantErr, err)
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("ObjectData(%v).PollItems() returned diff (-want,+got):\n%s", tt.obj, diff)
			}
		})
	}
}

func TestObjectDataPollEndTime(t *testing.T) {
	end := time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)
	tests := []struct {
		name    string
		obj     ObjectData
		want    *time.Time
		wantErr bool
	}{
		{"end time", ObjectData{"endTime": "2024-01-02T03:04:05Z"}, &end, false},
		{"missing", ObjectData{}, nil, false},
		{"empty", ObjectData{"endTime": ""}, nil, false},
		{"invalid", ObjectData{"endTime": "tomorrow"}, nil, true},
		{"not a string", ObjectData{"endTime": 5.0}, nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.obj.PollEndTime()
			if (err != nil) != tt.wantErr {
				t.Fatalf("want: ObjectData(%v).PollEndTime() returns an error: %v; got: %v", tt.obj, tt.wantErr, err)
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("ObjectData(%v).PollEndTime() returned diff (-want,+got):\n%s", tt.obj, diff)
			}
		})
	}
}

func TestObjectDataIsPollEnded(t *testing.T) {
	tests := []struct {
		name    string
		obj     ObjectData
		want    bool
		wantErr bool
	}{
		{"end time in the past", ObjectData{"endTime": "2000-01-01T00:00:00Z"}, true, false},
		{"end time in the future", ObjectData{"endTime": "2999-01-01T00:00:00Z"}, false, false},
		{"no end time", ObjectData{}, false, false},
		{"invalid end time", ObjectData{"endTime": "tomorrow"}, false, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.obj.IsPollEnded()
			if (err != nil) != tt.wantErr {
				t.Fatalf("want: ObjectData(%v).IsPollEnded() returns an error: %v; got: %v", tt.obj, tt.wantErr, err)
			}
			if got != tt.want {
				t.Errorf("want: ObjectData(%v).IsPollEnded() returns %v; got: %v", tt.obj, tt.want, got)
			}
		})
	}
}

func TestObjectDataPollVotersCount(t *testing.T) {
	item := func(totalItems any) map[string]any {
		return map[string]any{"name": "x", "replies": map[string]any{"type": "Collection", "totalItems": totalItems}}
	}
	tests := []struct {
		name    string
		obj     ObjectData
		want    *int
		wantErr bool
	}{
		{"Mastodon votersCount", ObjectData{"oneOf": []any{item(2.0), item(3.0)}, "votersCount": 4.0}, new(4), false},
		{"Pleroma sum of replies", ObjectData{"anyOf": []any{item(2.0), item(3.0)}}, new(5), false},
		{"zero votersCount falls back to the sum", ObjectData{"oneOf": []any{item(2.0)}, "votersCount": 0.0}, new(2), false},
		{"items without replies count nothing", ObjectData{"oneOf": []any{map[string]any{"name": "x"}, item(3.0)}}, new(3), false},
		{"replies without totalItems count nothing", ObjectData{"oneOf": []any{map[string]any{"replies": map[string]any{}}}}, new(0), false},
		{"no items", ObjectData{"votersCount": 4.0}, nil, false},
		{"empty items", ObjectData{"oneOf": []any{}, "votersCount": 4.0}, nil, false},
		{"votersCount is not an integer", ObjectData{"oneOf": []any{item(1.0)}, "votersCount": 1.5}, nil, true},
		{"votersCount is a string", ObjectData{"oneOf": []any{item(1.0)}, "votersCount": "4"}, nil, true},
		{"totalItems is a string", ObjectData{"oneOf": []any{item("2")}}, nil, true},
		{"totalItems is not an integer", ObjectData{"oneOf": []any{item(1.5)}}, nil, true},
		{"replies is not an object", ObjectData{"oneOf": []any{map[string]any{"replies": "x"}}}, nil, true},
		{"items are not a list", ObjectData{"oneOf": "x"}, nil, true},
		{"item is not an object", ObjectData{"oneOf": []any{"x"}}, nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.obj.PollVotersCount()
			if (err != nil) != tt.wantErr {
				t.Fatalf("want: ObjectData(%v).PollVotersCount() returns an error: %v; got: %v", tt.obj, tt.wantErr, err)
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("ObjectData(%v).PollVotersCount() returned diff (-want,+got):\n%s", tt.obj, diff)
			}
		})
	}
}

func TestNewRemoteObject(t *testing.T) {
	const actorID = "https://a.example/u"
	tests := []struct {
		name    string
		obj     RawObject
		actor   BaseActor
		wantErr bool
	}{
		{"attributedTo matches the actor", RawObject{"id": "https://a.example/1", "attributedTo": actorID}, idActor{id: actorID}, false},
		{"actor matches the actor", RawObject{"id": "https://a.example/1", "actor": actorID}, idActor{id: actorID}, false},
		{"actor differs", RawObject{"id": "https://a.example/1", "attributedTo": actorID}, idActor{id: "https://evil.example/u"}, true},
		{"object without an actor", RawObject{"id": "https://a.example/1"}, idActor{id: actorID}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := NewRemoteObject(tt.obj, tt.actor)
			if (err != nil) != tt.wantErr {
				t.Fatalf("want: NewRemoteObject(%v) returns an error: %v; got: %v", tt.obj, tt.wantErr, err)
			}
			if tt.wantErr {
				return
			}
			if diff := cmp.Diff(tt.obj, got.APObject()); diff != "" {
				t.Errorf("NewRemoteObject(%v).APObject() returned diff (-want,+got):\n%s", tt.obj, diff)
			}
			if got.Actor() != tt.actor {
				t.Errorf("want: NewRemoteObject(%v).Actor() returns %v; got: %v", tt.obj, tt.actor, got.Actor())
			}
		})
	}
}

func TestRemoteObjectProperties(t *testing.T) {
	const followers = "https://a.example/u/followers"
	actor := idActor{id: "https://a.example/u", followers: followers}
	tests := []struct {
		name           string
		to             any
		wantVisibility VisibilityEnum
	}{
		{"public", []any{ASPublic}, VisibilityPublic},
		{"followers only", []any{followers}, VisibilityFollowersOnly},
		{"direct", []any{"https://b.example/u"}, VisibilityDirect},
	}
	for _, tt := range tests {
		t.Run("Visibility "+tt.name, func(t *testing.T) {
			raw := RawObject{"id": "https://a.example/1", "type": "Note", "attributedTo": actor.id, "to": tt.to}
			obj, err := NewRemoteObject(raw, actor)
			if err != nil {
				t.Fatalf("want: NewRemoteObject(%v) returns no error; got: %v", raw, err)
			}
			if got := obj.Visibility(); got != tt.wantVisibility {
				t.Errorf("want: RemoteObject.Visibility() returns %q; got: %q", tt.wantVisibility, got)
			}
		})
	}

	t.Run("OGMeta is nil", func(t *testing.T) {
		raw := RawObject{"id": "https://a.example/1", "attributedTo": actor.id}
		obj, err := NewRemoteObject(raw, actor)
		if err != nil {
			t.Fatalf("want: NewRemoteObject(%v) returns no error; got: %v", raw, err)
		}
		if got := obj.OGMeta(); got != nil {
			t.Errorf("want: RemoteObject.OGMeta() returns nil; got: %v", got)
		}
	})

	t.Run("reads the properties of the object", func(t *testing.T) {
		raw := RawObject{"id": "https://a.example/1", "type": "Note", "attributedTo": actor.id}
		obj, err := NewRemoteObject(raw, actor)
		if err != nil {
			t.Fatalf("want: NewRemoteObject(%v) returns no error; got: %v", raw, err)
		}
		apType, err := obj.APType()
		if err != nil {
			t.Fatalf("want: RemoteObject.APType() returns no error; got: %v", err)
		}
		if apType != "Note" {
			t.Errorf("want: RemoteObject.APType() returns %q; got: %q", "Note", apType)
		}
		if obj.IsFromDB() || obj.IsFromInbox() || obj.IsFromOutbox() {
			t.Errorf("want: RemoteObject.IsFromDB, IsFromInbox and IsFromOutbox return false; got: %v, %v, %v", obj.IsFromDB(), obj.IsFromInbox(), obj.IsFromOutbox())
		}
	})
}

// RemoteObjectFromRawObject is not tested here. It compares the actor of the object with
// LocalActor first, and the unit tests have no local actor.
