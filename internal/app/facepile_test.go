// Tests of app/utils/facepile.py, translated in facepile.go.

package app

import (
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/nevkontakte/microblog.go/internal/media"
)

// The page that sends the Webmentions of the tests, and the time when the server saved
// them.
const webmentionSource = "https://blog.test/posts/1"

var webmentionCreatedAt = time.Date(2024, time.June, 1, 12, 0, 0, 0, time.UTC)

// mention returns a Webmention whose source page has the microformats items.
func mention(items ...any) *Webmention {
	return &Webmention{
		ID:                 7,
		CreatedAt:          webmentionCreatedAt,
		Source:             webmentionSource,
		SourceMicroformats: map[string]any{"items": items},
		Target:             mediaBaseURL + "/o/1",
	}
}

// mfItem returns a microformats item of the type kind with the properties.
func mfItem(kind string, properties map[string]any) map[string]any {
	return map[string]any{"type": []any{kind}, "properties": properties}
}

// hCard returns an h-card with a relative URL and a relative photo.
func hCard() map[string]any {
	return mfItem("h-card", map[string]any{
		"name": []any{"Bob"}, "url": []any{"/about"}, "photo": []any{"/bob.png"},
	})
}

// webmentionFace returns the face of the webmention of mention that links to target.
func webmentionFace(target string) *Face {
	return &Face{
		URL:        target,
		Name:       "Bob",
		PictureURL: media.ResizedMediaURL("https://blog.test/bob.png", media.SizeIcon),
		CreatedAt:  webmentionCreatedAt,
	}
}

func TestFaceFromWebmention(t *testing.T) {
	setMediaConfig(t)
	noURL := hCard()
	delete(noURL["properties"].(map[string]any), "url")
	noPhoto := hCard()
	delete(noPhoto["properties"].(map[string]any), "photo")
	tests := []struct {
		name    string
		in      *Webmention
		want    *Face
		wantErr bool
	}{
		{"h-card", mention(hCard()), webmentionFace("https://blog.test/about"), false},
		{"h-card without a URL", mention(noURL), webmentionFace(webmentionSource), false},
		{
			"author of an h-entry",
			mention(mfItem("h-entry", map[string]any{"author": []any{hCard()}})),
			webmentionFace(webmentionSource),
			false,
		},
		{"h-card without a photo", mention(noPhoto), nil, false},
		{"no h-card and no h-entry", mention(mfItem("h-feed", nil)), nil, false},
		{"item without a type", mention(map[string]any{}), nil, true},
		{"h-entry without an author", mention(mfItem("h-entry", nil)), nil, true},
		{"NULL microformats", &Webmention{ID: 7, Source: webmentionSource}, nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := FaceFromWebmention(tt.in)
			if (err != nil) != tt.wantErr {
				t.Fatalf("want: FaceFromWebmention() returns an error: %v; got: %v", tt.wantErr, err)
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("FaceFromWebmention() returned diff (-want,+got):\n%s", diff)
			}
		})
	}
}

func TestWebmentionReplyFromWebmention(t *testing.T) {
	setMediaConfig(t)
	// entry returns a mention of a page with an h-entry that has the changes: a nil value
	// removes its property.
	entry := func(changes map[string]any) *Webmention {
		properties := map[string]any{
			"author":  []any{hCard()},
			"content": []any{map[string]any{"html": "<p>Hi</p>"}},
			"url":     []any{"/posts/1#reply"},
		}
		for name, value := range changes {
			if value == nil {
				delete(properties, name)
				continue
			}
			properties[name] = value
		}
		return mention(mfItem("h-entry", properties))
	}
	reply := func(publishedAt time.Time) *WebmentionReply {
		return &WebmentionReply{
			Face:         webmentionFace("https://blog.test/about"),
			Content:      "<p>Hi</p>",
			URL:          webmentionSource + "#reply",
			PublishedAt:  publishedAt,
			InReplyTo:    mediaBaseURL + "/o/1",
			WebmentionID: 7,
		}
	}
	tests := []struct {
		name    string
		in      *Webmention
		want    *WebmentionReply
		wantErr bool
	}{
		{"without a publication time", entry(nil), reply(webmentionCreatedAt), false},
		{
			"publication time in another zone",
			entry(map[string]any{"published": []any{"2024-05-01T12:00:00+02:00"}}),
			reply(time.Date(2024, time.May, 1, 10, 0, 0, 0, time.UTC)),
			false,
		},
		{"bad publication time", entry(map[string]any{"published": []any{"May"}}), nil, false},
		{"author is not a list", entry(map[string]any{"author": "Bob"}), nil, false},
		{"author without an h-card", entry(map[string]any{"author": []any{}}), nil, false},
		{"no content", entry(map[string]any{"content": nil}), nil, false},
		{"content without HTML", entry(map[string]any{"content": []any{"Hi"}}), nil, false},
		{"no URL", entry(map[string]any{"url": nil}), nil, false},
		{"no h-entry", mention(hCard()), nil, false},
		{"item without a type", mention(map[string]any{}), nil, true},
		{"NULL microformats", &Webmention{ID: 7, Source: webmentionSource}, nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := WebmentionReplyFromWebmention(tt.in)
			if (err != nil) != tt.wantErr {
				t.Fatalf("want: WebmentionReplyFromWebmention() returns an error: %v; got: %v",
					tt.wantErr, err)
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("WebmentionReplyFromWebmention() returned diff (-want,+got):\n%s", diff)
			}
		})
	}
}

func TestFaceFromInboxObject(t *testing.T) {
	setMediaConfig(t)
	actor := savedActor(t, remoteActorObject(nil), 0)

	got, err := FaceFromInboxObject(&InboxObject{CreatedAt: webmentionCreatedAt, ActorRelation: actor})
	if err != nil {
		t.Fatalf("want: FaceFromInboxObject() returns no error; got: %v", err)
	}
	apID := remoteActorID
	want := &Face{
		APActorID:  &apID,
		URL:        "https://remote.test/@alice",
		Name:       remoteActorHandle,
		PictureURL: media.ResizedMediaURL("https://remote.test/icon.png", media.SizeIcon),
		CreatedAt:  webmentionCreatedAt,
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("FaceFromInboxObject() returned diff (-want,+got):\n%s", diff)
	}
}

func TestFaceFromInboxObjectWithABadIcon(t *testing.T) {
	actor := savedActor(t, remoteActorObject(RawObject{"icon": "icon.png"}), 0)

	if got, err := FaceFromInboxObject(&InboxObject{ActorRelation: actor}); err == nil {
		t.Errorf("want: FaceFromInboxObject() with a bad icon returns an error; got: %+v", got)
	}
}

func TestMergeFaces(t *testing.T) {
	// face returns a face that was saved the given number of minutes after the others.
	face := func(name string, minutes int) *Face {
		return &Face{Name: name, CreatedAt: webmentionCreatedAt.Add(time.Duration(minutes) * time.Minute)}
	}
	var many []*Face
	for i := range 12 {
		many = append(many, face(string(rune('a'+i)), i))
	}
	tests := []struct {
		name string
		in   []*Face
		want []string
	}{
		{"empty", nil, []string{}},
		{
			// The original does not remove a face that is there twice.
			"newest first, same time in order",
			[]*Face{face("old", 0), face("b", 1), face("a", 1), face("a", 1), face("new", 2)},
			[]string{"new", "b", "a", "a", "old"},
		},
		{"at most 10", many, []string{"l", "k", "j", "i", "h", "g", "f", "e", "d", "c"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := []string{}
			for _, f := range MergeFaces(tt.in) {
				got = append(got, f.Name)
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("MergeFaces() returned names with diff (-want,+got):\n%s", diff)
			}
		})
	}
}
