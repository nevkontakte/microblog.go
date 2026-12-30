package templates_test

import (
	"context"
	"maps"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/nevkontakte/microblog.go/internal/app"
	"github.com/nevkontakte/microblog.go/internal/templates"
)

const (
	outboxObjectID = localURL + "/o/abc"
	questionID     = remoteActorID + "/question"
	// A permalink ID is the output of this Python, with i the ID of the object:
	// "permalink-" + hashlib.md5(i.encode()).hexdigest()
	outboxPermalinkID   = "permalink-22c67206b688ab5f30ef772d44bb3591"
	questionPermalinkID = "permalink-4721a778fb4a09f9abb2cf6903fc8876"

	openPollEnd  = "2100-01-02T03:04:05Z"
	endedPollEnd = "2000-01-02T03:04:05Z"
)

// setLocalActor sets app.LocalActor, the actor of each object of the outbox, for the test.
func setLocalActor(t testing.TB) {
	t.Helper()
	old := app.LocalActor
	t.Cleanup(func() { app.LocalActor = old })
	app.LocalActor = localActor(t, nil)
}

// outboxObject gives a public object of the outbox with the type apType, with the other
// properties of its ActivityPub object from properties.
func outboxObject(apType string, properties app.RawObject) *app.OutboxObject {
	raw := app.RawObject{"id": outboxObjectID, "type": apType, "content": "<p>Hello</p>"}
	maps.Copy(raw, properties)
	return &app.OutboxObject{
		PublicID:            "abc",
		APTypeColumn:        apType,
		APIDColumn:          outboxObjectID,
		ObjectData:          app.ObjectData(raw),
		APPublishedAtColumn: time.Date(2024, time.January, 2, 3, 4, 5, 6000, time.UTC),
		VisibilityColumn:    app.VisibilityPublic,
	}
}

// inboxQuestion gives a poll of the inbox with the answers "Yes", with 3 votes, and "No",
// with 1 vote. It ends at endTime.
func inboxQuestion(t testing.TB, endTime string) *app.InboxObject {
	t.Helper()
	answer := func(name string, votes float64) map[string]any {
		return map[string]any{
			"type": "Note", "name": name,
			"replies": map[string]any{"type": "Collection", "totalItems": votes},
		}
	}
	return &app.InboxObject{
		APTypeColumn: "Question",
		APIDColumn:   questionID,
		ObjectData: app.ObjectData{
			"id": questionID, "type": "Question", "content": "<p>Yes or no?</p>",
			"endTime": endTime, "oneOf": []any{answer("Yes", 3), answer("No", 1)},
		},
		APPublishedAtColumn: time.Date(2024, time.January, 2, 3, 4, 5, 6000, time.UTC),
		VisibilityColumn:    app.VisibilityUnlisted,
		ActorRelation:       savedBoxActor(t, nil),
	}
}

// Location also shows how pyString prints a value. Each latitude and longitude is the
// output of str(json.loads(s)) in Python, with s the number or the string in JSON.
func TestObjectBoxLocation(t *testing.T) {
	tests := []struct {
		name     string
		location map[string]any
		want     *templates.ObjectPlace
	}{
		{
			name: "a fraction and an integral number",
			location: map[string]any{
				"type": "Place", "name": "Paris", "latitude": 48.8566, "longitude": 2.0,
			},
			want: &templates.ObjectPlace{Name: "Paris", Latitude: "48.8566", Longitude: "2"},
		},
		{
			name: "a very small number and a string",
			location: map[string]any{
				"type": "Place", "latitude": 0.00001, "longitude": "48.50",
			},
			want: &templates.ObjectPlace{Latitude: "1e-05", Longitude: "48.50"},
		},
		{
			name:     "the latitude 0",
			location: map[string]any{"type": "Place", "latitude": 0.0, "longitude": 2.0},
		},
		{
			name:     "another type",
			location: map[string]any{"type": "Point", "latitude": 1.0, "longitude": 2.0},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			object := noteWith(t, app.RawObject{"location": tt.location})

			got := templates.Layout{}.ObjectBox(object).Location()

			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("ObjectBox.Location() of %v returned diff (-want,+got):\n%s",
					tt.location, diff)
			}
		})
	}
}

func TestObjectBoxPublishedAtISO(t *testing.T) {
	tests := []struct {
		name   string
		object func(t testing.TB) app.BaseObject
		want   string
	}{
		{
			name:   "a saved object",
			object: func(t testing.TB) app.BaseObject { return inboxQuestion(t, openPollEnd) },
			want:   "2024-01-02T03:04:05",
		},
		{
			// The output of this Python:
			// isoparse("2024-01-02T05:04:05.6+02:00").astimezone(timezone.utc)
			//     .replace(microsecond=0).isoformat()
			name: "a remote object",
			object: func(t testing.TB) app.BaseObject {
				return noteWith(t, app.RawObject{"published": "2024-01-02T05:04:05.6+02:00"})
			},
			want: "2024-01-02T03:04:05+00:00",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			box := templates.Layout{}.ObjectBox(tt.object(t))

			got, err := box.PublishedAtISO()
			if err != nil {
				t.Fatalf("want: ObjectBox.PublishedAtISO() returns no error; got: %v", err)
			}

			if got != tt.want {
				t.Errorf("want: ObjectBox.PublishedAtISO() returns %q; got: %q", tt.want, got)
			}
		})
	}
}

func TestObjectBoxPublishedAtISOWithoutADate(t *testing.T) {
	box := templates.Layout{}.ObjectBox(noteWith(t, nil))

	if got, err := box.PublishedAtISO(); err == nil {
		t.Errorf("want: ObjectBox.PublishedAtISO() of an object without a date returns an "+
			"error; got: %q", got)
	}
}

func TestObjectBoxCanVote(t *testing.T) {
	tests := []struct {
		name    string
		isAdmin bool
		object  func(t testing.TB) app.BaseObject
		want    bool
	}{
		{
			name:    "the admin and an open poll",
			isAdmin: true,
			object:  func(t testing.TB) app.BaseObject { return inboxQuestion(t, openPollEnd) },
			want:    true,
		},
		{
			name:   "a visitor",
			object: func(t testing.TB) app.BaseObject { return inboxQuestion(t, openPollEnd) },
		},
		{
			name:    "a poll that is not in the inbox",
			isAdmin: true,
			object: func(t testing.TB) app.BaseObject {
				return noteWith(t, app.RawObject{"type": "Question", "endTime": openPollEnd})
			},
		},
		{
			name:    "an ended poll",
			isAdmin: true,
			object:  func(t testing.TB) app.BaseObject { return inboxQuestion(t, endedPollEnd) },
		},
		{
			name:    "a poll with a vote of the admin",
			isAdmin: true,
			object: func(t testing.TB) app.BaseObject {
				question := inboxQuestion(t, openPollEnd)
				question.VotedForAnswers = []string{"Yes"}
				return question
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			box := templates.Layout{IsAdmin: tt.isAdmin}.ObjectBox(tt.object(t))

			got, err := box.CanVote()
			if err != nil {
				t.Fatalf("want: ObjectBox.CanVote() returns no error; got: %v", err)
			}

			if got != tt.want {
				t.Errorf("want: ObjectBox.CanVote() returns %t; got: %t", tt.want, got)
			}
		})
	}
}

func TestObjectBoxVotedFor(t *testing.T) {
	question := inboxQuestion(t, openPollEnd)
	question.VotedForAnswers = []string{"Yes"}
	box := templates.Layout{}.ObjectBox(question)
	tests := []struct {
		name string
		item app.RawObject
		want bool
	}{
		{name: "the answer of the vote", item: app.RawObject{"name": "Yes"}, want: true},
		{name: "another answer", item: app.RawObject{"name": "No"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := box.VotedFor(tt.item); got != tt.want {
				t.Errorf("want: ObjectBox.VotedFor(%v) returns %t; got: %t",
					tt.item, tt.want, got)
			}
		})
	}
}

func TestObjectBoxItemVotes(t *testing.T) {
	tests := []struct {
		name      string
		item      app.RawObject
		want      string
		wantError bool
	}{
		{
			name: "a total",
			item: app.RawObject{"replies": map[string]any{"totalItems": 3.0}},
			want: "3",
		},
		{name: "no total", item: app.RawObject{"replies": map[string]any{}}},
		{name: "no replies", item: app.RawObject{"name": "Yes"}, wantError: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			box := templates.Layout{}.ObjectBox(noteWith(t, nil))

			got, err := box.ItemVotes(tt.item)

			if (err != nil) != tt.wantError {
				t.Errorf("want: ObjectBox.ItemVotes(%v) returns an error: %t; got: %v",
					tt.item, tt.wantError, err)
			}
			if got != tt.want {
				t.Errorf("want: ObjectBox.ItemVotes(%v) returns %q; got: %q",
					tt.item, tt.want, got)
			}
		})
	}
}

func TestObjectBoxRepliesURL(t *testing.T) {
	const adminURL = localURL + "/admin/object?ap_id=" + questionID
	tests := []struct {
		name    string
		isAdmin bool
		object  func(t testing.TB) app.BaseObject
		want    string
	}{
		{
			name:   "a visitor",
			object: func(t testing.TB) app.BaseObject { return inboxQuestion(t, openPollEnd) },
			want:   questionID,
		},
		{
			name:    "the admin and an object of the outbox",
			isAdmin: true,
			object:  func(testing.TB) app.BaseObject { return outboxObject("Note", nil) },
			want:    outboxObjectID,
		},
		{
			name:    "the admin and an object of the inbox",
			isAdmin: true,
			object:  func(t testing.TB) app.BaseObject { return inboxQuestion(t, openPollEnd) },
			want:    adminURL,
		},
		{
			name:    "the admin and a reply of the inbox",
			isAdmin: true,
			object: func(t testing.TB) app.BaseObject {
				question := inboxQuestion(t, openPollEnd)
				question.ObjectData["inReplyTo"] = outboxObjectID
				return question
			},
			want: adminURL + "#" + questionPermalinkID,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			layout := requestLayout(localURL, localURL+"/admin/stream")
			layout.IsAdmin = tt.isAdmin

			got, err := layout.ObjectBox(tt.object(t)).RepliesURL()
			if err != nil {
				t.Fatalf("want: ObjectBox.RepliesURL() returns no error; got: %v", err)
			}

			if got != tt.want {
				t.Errorf("want: ObjectBox.RepliesURL() returns %q; got: %q", tt.want, got)
			}
		})
	}
}

func TestObjectBoxRemoteInteractionURL(t *testing.T) {
	outbox := outboxObject("Note", nil)
	tests := []struct {
		name         string
		target       string
		object       app.BaseObject
		isObjectPage bool
		isAdmin      bool
		want         string
	}{
		{
			name:         "a visitor on the page of an object of the outbox",
			target:       localURL + "/o/abc",
			object:       outbox,
			isObjectPage: true,
			want:         localURL + "/remote_interaction?ap_id=" + outboxObjectID,
		},
		{
			name:         "an object that is not in the outbox",
			target:       localURL + "/o/abc",
			object:       &app.InboxObject{APIDColumn: questionID},
			isObjectPage: true,
		},
		{name: "another page", target: localURL + "/", object: outbox},
		{
			name:         "the admin",
			target:       localURL + "/o/abc",
			object:       outbox,
			isObjectPage: true,
			isAdmin:      true,
		},
		{
			name:         "the page of the remote interaction",
			target:       localURL + "/remote_interaction?ap_id=" + outboxObjectID,
			object:       outbox,
			isObjectPage: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			layout := requestLayout(localURL, tt.target)
			layout.IsAdmin = tt.isAdmin
			box := layout.ObjectBox(tt.object)
			box.IsObjectPage = tt.isObjectPage

			got, err := box.RemoteInteractionURL()
			if err != nil {
				t.Fatalf("want: ObjectBox.RemoteInteractionURL() returns no error; got: %v", err)
			}

			if got != tt.want {
				t.Errorf("want: ObjectBox.RemoteInteractionURL() returns %q; got: %q",
					tt.want, got)
			}
		})
	}
}

func TestObjectOfTheOutboxForTheAdmin(t *testing.T) {
	setConfig(t)
	setLocalActor(t)
	object := outboxObject("Note", nil)
	object.IsPinned = true
	object.LikesCount, object.AnnouncesCount, object.RepliesCount = 1, 2, 2
	layout := requestLayout(localURL, localURL+"/admin/stream")
	layout.IsAdmin = true
	box := layout.ObjectBox(object)
	box.Likes = []*app.Face{{APActorID: new(remoteActorID), URL: remoteActorID, Name: "Bob"}}

	got := renderPart(t, "object", box)

	checkFragments(t, `Templates.Render("object")`, got, []string{
		`id="` + outboxPermalinkID + `"`,
		`<li> public </li>`,
		`<strong>1</strong> like</a>`,
		`<strong>2</strong> shares</a>`,
		`<strong>2</strong> replies</a>`,
		`action="https://me.example/admin/actions/delete"`,
		`action="https://me.example/admin/actions/unpin"`,
		`<button type="submit">reply</button>`,
		`<button type="submit">expand</button>`,
		`<a href="https://me.example/admin/profile?actor_id=` +
			`https://remote.example/users/alice" title="Bob"`,
	}, []string{
		"webmention", "more.", "interact from your instance",
		"/admin/actions/like", "/admin/actions/bookmark",
	})
}

func TestObjectOfAnArticleForAVisitor(t *testing.T) {
	setConfig(t)
	setLocalActor(t)
	object := outboxObject("Article", app.RawObject{"name": "My article"})
	object.PublicID = "0123456789abcdef"
	object.Slug = new("my-article")
	layout := requestLayout(localURL, localURL+"/articles/0123456/my-article")
	layout.LocalActor = app.LocalActor
	box := layout.ObjectBox(object)
	box.IsObjectPage = true

	got := renderPart(t, "object", box)

	checkFragments(t, `Templates.Render("object")`, got, []string{
		`<data class="u-url" value="https://me.example"></data>`,
		`<h2 class="p-name no-margin-top">My article</h2>`,
		`datetime="2024-01-02T03:04:05" title="2024-01-02T03:04:05">Jan 02, 2024</time>`,
		`<a href="https://me.example/articles/0123456/my-article" ` +
			`class="object-permalink u-url u-uid">permalink</a>`,
		`href="https://me.example/remote_interaction?ap_id=https://me.example/o/abc"> ` +
			`interact from your instance </a>`,
	}, []string{`class="actor-handle`, `class="dt-published">`, "<form"})
}

func TestObjectOfAPollForTheAdmin(t *testing.T) {
	setConfig(t)
	layout := requestLayout(localURL, localURL+"/admin/stream")
	layout.IsAdmin = true
	layout.CSRFToken = "csrfToken"

	got := renderPart(t, "object", layout.ObjectBox(inboxQuestion(t, openPollEnd)))

	checkFragments(t, `Templates.Render("object")`, got, []string{
		`<form action="https://me.example/admin/actions/vote" method="POST"> ` +
			`<input type="hidden" name="csrf_token" value="csrfToken">`,
		`<input type="hidden" name="in_reply_to" value="` + questionID + `">`,
		`<input type="radio" name="name" value="Yes" id="` + questionPermalinkID + `-Yes">`,
		`75% <span class="muted">(3 votes)</span>`,
		`25% <span class="muted">(1 votes)</span>`,
		`<input type="submit" value="vote">`,
		`<time title="2100-01-02T03:04:05&#43;00:00">`,
		`4 voters`,
		`rel="nofollow" class="object-permalink u-url u-uid">`,
	}, []string{"you voted for this answer"})
}

// A RemoteObject has none of the fields that only a model has.
func TestObjectOfARemoteObject(t *testing.T) {
	setConfig(t)
	// The box of the actor shows its name, so the actor needs one. The original fails
	// too without it.
	handle := "@alice@remote.example"
	rawActor := app.RawObject{"id": remoteActorID, "type": "Person", "preferredUsername": "alice"}
	actor, err := app.NewRemoteActor(context.Background(), rawActor, &handle)
	if err != nil {
		t.Fatalf("want: app.NewRemoteActor(%v) returns no error; got: %v", rawActor, err)
	}
	raw := app.RawObject{
		"id": remoteObjectID, "type": "Note", "attributedTo": remoteActorID,
		"published": "2024-01-02T03:04:05Z", "to": []any{app.ASPublic},
		"content": "<p>Hello</p>",
	}
	object, err := app.NewRemoteObject(raw, actor)
	if err != nil {
		t.Fatalf("want: app.NewRemoteObject(%v) returns no error; got: %v", raw, err)
	}
	layout := requestLayout(localURL, localURL+"/admin/lookup?query="+remoteObjectID)
	layout.IsAdmin = true

	got := renderPart(t, "object", layout.ObjectBox(object))

	checkFragments(t, `Templates.Render("object")`, got, []string{
		`datetime="2024-01-02T03:04:05&#43;00:00"`,
		`<li> public </li>`,
		`action="https://me.example/admin/actions/like"`,
		`action="https://me.example/admin/actions/bookmark"`,
		`action="https://me.example/admin/actions/announce"`,
	}, []string{
		"/admin/actions/delete", "/admin/actions/pin", "/admin/actions/force_delete",
		">expand</button>", ">profile</button>",
	})
}
