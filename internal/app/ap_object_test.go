package app

import (
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
)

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

// RemoteObjectFromRawObject is not tested here. It compares the actor of the object with
// LocalActor first, and the unit tests have no local actor.
