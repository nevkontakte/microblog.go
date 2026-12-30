package templates_test

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/nevkontakte/microblog.go/internal/app"
	"github.com/nevkontakte/microblog.go/internal/route"
	"github.com/nevkontakte/microblog.go/internal/templates"
)

// The expected markup of the pages below is the output of Jinja for the template of the
// original, with stubs for its layout and its macros. A test renders the define of the
// port where a stub was.

// adminLayout gives the Layout of an admin's request of target, a path with its query.
func adminLayout(t testing.TB, target string) templates.Layout {
	t.Helper()
	layout := pageLayout(t)
	layout.Request = requestLayout(localURL, localURL+target).Request
	layout.IsAdmin = true
	return layout
}

// checkAdminPage executes the admin page name with data. It compares the title of the page
// with wantTitle. It compares the content after the admin menu of layout with the parts of
// wantContent, with one space between two parts.
func checkAdminPage(
	t testing.TB, name string, layout templates.Layout, data any,
	wantTitle string, wantContent ...string,
) {
	t.Helper()
	got := executePage(t, name, data)
	title := "<title>" + between(t, got, "<title>", "</head>")
	if diff := cmp.Diff(wantTitle, title); diff != "" {
		t.Errorf("the head of Templates.Execute(%q) returned diff (-want,+got):\n%s", name, diff)
	}
	parts := []string{renderPart(t, "admin_menu", layout)}
	for _, part := range wantContent {
		// A define writes nothing for an object that the page does not show.
		if part != "" {
			parts = append(parts, part)
		}
	}
	content := between(t, got, "<main>", "</main>")
	if diff := cmp.Diff(strings.Join(parts, " "), content); diff != "" {
		t.Errorf("the content of Templates.Execute(%q) returned diff (-want,+got):\n%s",
			name, diff)
	}
}

// adminRowTime is the time of the rows of the admin pages. The words of timeago for this
// time do not change before the year 2060.
var adminRowTime = time.Date(1980, time.January, 2, 3, 4, 5, 0, time.UTC)

// receivedObject gives a row of the inbox of the type apType from the remote actor. name
// makes its ID and its content different from the other rows.
func receivedObject(t testing.TB, apType, name string) *app.InboxObject {
	t.Helper()
	id := remoteActorID + "/" + name
	return &app.InboxObject{
		APTypeColumn: apType,
		APIDColumn:   id,
		ObjectData: app.ObjectData{
			"id": id, "type": apType, "content": "<p>" + name + "</p>",
		},
		APPublishedAtColumn: adminRowTime,
		VisibilityColumn:    app.VisibilityPublic,
		ActorRelation:       savedBoxActor(t, nil),
	}
}

// relatedRow gives a row of the inbox of the type apType about the object related. A nil
// related stands for an object that is not loaded.
func relatedRow(t testing.TB, apType string, related *app.InboxObject) *app.InboxObject {
	t.Helper()
	row := receivedObject(t, apType, "activity")
	row.RelatesToInboxObjectID = new(int64(1))
	row.RelatesToInboxObject = related
	return row
}

// objectPart gives the markup of the define "object" for object on a page with layout.
func objectPart(t testing.TB, layout templates.Layout, object app.BaseObject) string {
	t.Helper()
	return renderPart(t, "object", layout.ObjectBox(object))
}

func TestAdminStreamPage(t *testing.T) {
	setConfig(t)
	setLocalActor(t)
	article := receivedObject(t, "Article", "article")
	note := receivedObject(t, "Note", "note")
	video := receivedObject(t, "Video", "video")
	shared := receivedObject(t, "Note", "shared")
	// The define "object" shows a Page and a Question, but this page skips them.
	page := receivedObject(t, "Page", "page")
	question := inboxQuestion(t, endedPollEnd)
	tests := []struct {
		name   string
		stream []*app.InboxObject
		// shown are the objects with a box, in the order of the page.
		shown []*app.InboxObject
	}{
		{name: "no bookmarks"},
		{
			name: "each type",
			stream: []*app.InboxObject{
				relatedRow(t, "Announce", shared), relatedRow(t, "Announce", nil),
				article, note, video, page, question,
			},
			shown: []*app.InboxObject{shared, article, note, video},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			layout := adminLayout(t, "/admin/bookmarks")
			var want []string
			for _, object := range tt.shown {
				want = append(want, objectPart(t, layout, object))
			}
			data := templates.AdminStreamPage{Layout: layout, Stream: tt.stream}

			checkAdminPage(t, "admin_stream.html", layout, data,
				`<title>Alice - Stream</title>`, want...)
		})
	}
}

func TestAdminInboxPage(t *testing.T) {
	setConfig(t)
	setLocalActor(t)
	const nothing = `<div class="box"> <p>Nothing to see yet, ` +
		`<a href="https://me.example/admin/lookup">` +
		`start following people in the lookup section</a>.</p> </div>`
	layout := adminLayout(t, "/admin/inbox?filter_by=Note")
	metadata := app.ActorsMetadata{remoteActorID: {IsFollower: true}}
	shared := receivedObject(t, "Note", "shared")
	follow := receivedObject(t, "Follow", "follow")
	// actorAction gives the markup of the line that says what the actor of row did.
	actorAction := func(row *app.InboxObject, text string, withIcon bool) string {
		action, err := layout.ActorAction(row, text, withIcon)
		if err != nil {
			t.Fatalf("want: Layout.ActorAction(%q) returns no error; got: %v", text, err)
		}
		return renderPart(t, "actor_action", action)
	}
	announce := relatedRow(t, "Announce", shared)
	announceWithoutObject := relatedRow(t, "Announce", nil)
	like := relatedRow(t, "Like", shared)
	likeWithoutObject := relatedRow(t, "Like", nil)

	type testCase struct {
		name        string
		inbox       []*app.InboxObject
		showFilters bool
		want        []string
	}
	tests := []testCase{
		{name: "nothing without filters", want: []string{nothing}},
		{
			name:        "nothing with filters",
			showFilters: true,
			want: []string{
				renderPart(t, "box_filters", layout.BoxFilters(route.AdminInbox)), nothing,
			},
		},
		{
			name:  "a share",
			inbox: []*app.InboxObject{announce},
			want: []string{
				actorAction(announce, "shared", true), objectPart(t, layout, shared),
			},
		},
		{
			name:  "a share without the object",
			inbox: []*app.InboxObject{announceWithoutObject},
			want:  []string{actorAction(announceWithoutObject, "shared", true)},
		},
		{
			name:  "a like",
			inbox: []*app.InboxObject{like},
			want: []string{
				actorAction(like, "liked one of your posts", true),
				objectPart(t, layout, shared),
			},
		},
		{
			name:  "a like without the object",
			inbox: []*app.InboxObject{likeWithoutObject},
			want:  []string{actorAction(likeWithoutObject, "liked one of your posts", true)},
		},
		{
			name:  "a follow",
			inbox: []*app.InboxObject{follow},
			want: []string{
				actorAction(follow, "followed you", false),
				renderPart(t, "actor", layout.ActorBox(follow.Actor(), metadata)),
			},
		},
		{
			// TODO(port): the original also writes the dict of the activity.
			name:  "another type",
			inbox: []*app.InboxObject{receivedObject(t, "Delete", "delete")},
			want:  []string{`<p> Implement Delete </p>`},
		},
	}
	question := inboxQuestion(t, endedPollEnd)
	objects := []*app.InboxObject{
		receivedObject(t, "Article", "article"), receivedObject(t, "Note", "note"),
		receivedObject(t, "Video", "video"), receivedObject(t, "Page", "page"), question,
	}
	objectsCase := testCase{name: "each type of object", inbox: objects}
	for _, object := range objects {
		objectsCase.want = append(objectsCase.want, objectPart(t, layout, object))
	}
	tests = append(tests, objectsCase)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := templates.AdminInboxPage{
				Layout: layout, Inbox: tt.inbox, ActorsMetadata: metadata,
				ShowFilters: tt.showFilters,
			}

			checkAdminPage(t, "admin_inbox.html", layout, data,
				`<title>Alice - Inbox</title>`, tt.want...)
		})
	}
}

func TestAdminInboxPageSeeMore(t *testing.T) {
	setConfig(t)
	tests := []struct{ name, target, wantHref string }{
		{name: "no filter", target: "/admin/inbox", wantHref: "?cursor=MjAyNA=="},
		{
			name:     "a filter",
			target:   "/admin/inbox?filter_by=Note",
			wantHref: "?cursor=MjAyNA==&amp;filter_by=Note",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			layout := adminLayout(t, tt.target)
			data := templates.AdminInboxPage{Layout: layout, NextCursor: "MjAyNA=="}

			got := executePage(t, "admin_inbox.html", data)

			want := `<div class="box"> <p><a href="` + tt.wantHref + `">See more</a></p> </div>`
			checkFragments(t, `Templates.Execute("admin_inbox.html")`, got, []string{want}, nil)
		})
	}
}

// sharedRow gives a row of the outbox of the type apType about the object related of the
// inbox. A nil related stands for an object that is not loaded.
func sharedRow(apType string, related *app.InboxObject) *app.OutboxObject {
	row := outboxObject(apType, nil)
	row.APPublishedAtColumn = adminRowTime
	row.RelatesToInboxObjectID = new(int64(1))
	row.RelatesToInboxObject = related
	return row
}

func TestAdminOutboxPage(t *testing.T) {
	setConfig(t)
	setLocalActor(t)
	// when is the time of a row, as the header of the row shows it.
	const when = `<span title="1980-01-02T03:04:05">a long while ago</span></div>`
	layout := adminLayout(t, "/admin/outbox")
	metadata := app.ActorsMetadata{remoteActorID: {IsFollower: true}}
	filters := renderPart(t, "box_filters", layout.BoxFilters(route.AdminOutbox))
	shared := receivedObject(t, "Note", "shared")
	follow := outboxObject("Follow", nil)
	follow.APPublishedAtColumn = adminRowTime
	follow.RelatesToActor = savedBoxActor(t, nil)

	type testCase struct {
		name   string
		outbox []*app.OutboxObject
		want   []string
	}
	tests := []testCase{
		{name: "no rows"},
		{
			name:   "a share",
			outbox: []*app.OutboxObject{sharedRow("Announce", shared)},
			want: []string{
				`<div class="actor-action">You shared ` + when, objectPart(t, layout, shared),
			},
		},
		{
			name:   "a share without the object",
			outbox: []*app.OutboxObject{sharedRow("Announce", nil)},
			want:   []string{`<div class="actor-action">You shared ` + when},
		},
		{
			name:   "a like",
			outbox: []*app.OutboxObject{sharedRow("Like", shared)},
			want: []string{
				`<div class="actor-action">You liked ` + when, objectPart(t, layout, shared),
			},
		},
		{
			name:   "a like without the object",
			outbox: []*app.OutboxObject{sharedRow("Like", nil)},
			want:   []string{`<div class="actor-action">You liked ` + when},
		},
		{
			name:   "a follow",
			outbox: []*app.OutboxObject{follow},
			want: []string{
				`<div class="actor-action">You followed ` + when,
				renderPart(t, "actor", layout.ActorBox(follow.RelatesToActor, metadata)),
			},
		},
		{
			// The define "object" shows a Page, but this page skips it.
			name:   "a page",
			outbox: []*app.OutboxObject{outboxObject("Page", nil)},
		},
	}
	objects := []*app.OutboxObject{
		outboxObject("Article", nil), outboxObject("Note", nil), outboxObject("Video", nil),
		outboxObject("Question", app.RawObject{"endTime": endedPollEnd}),
	}
	objectsCase := testCase{name: "each type of object", outbox: objects}
	for _, object := range objects {
		objectsCase.want = append(objectsCase.want, objectPart(t, layout, object))
	}
	tests = append(tests, objectsCase)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := templates.AdminOutboxPage{
				Layout: layout, Outbox: tt.outbox, ActorsMetadata: metadata,
			}

			want := append([]string{filters}, tt.want...)
			checkAdminPage(t, "admin_outbox.html", layout, data,
				`<title>Alice - Outbox</title>`, want...)
		})
	}
}

func TestAdminOutboxPageSeeMore(t *testing.T) {
	setConfig(t)
	const start = "https://me.example/admin/outbox?cursor=MjAyNA=="
	tests := []struct{ name, target, wantHref string }{
		{name: "no filter", target: "/admin/outbox", wantHref: start},
		{
			name:     "a filter",
			target:   "/admin/outbox?filter_by=Note",
			wantHref: start + "&amp;filter_by=Note",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			layout := adminLayout(t, tt.target)
			data := templates.AdminOutboxPage{Layout: layout, NextCursor: "MjAyNA=="}

			got := executePage(t, "admin_outbox.html", data)

			want := `<div class="box"> <p><a href="` + tt.wantHref + `">See more</a></p> </div>`
			checkFragments(t, `Templates.Execute("admin_outbox.html")`, got, []string{want}, nil)
		})
	}
}

func TestAdminOutboxPageFollowedActorBoxWithoutTheActor(t *testing.T) {
	data := templates.AdminOutboxPage{Layout: adminLayout(t, "/admin/outbox")}

	got, err := data.FollowedActorBox(outboxObject("Follow", nil))

	if err == nil {
		t.Errorf("want: AdminOutboxPage.FollowedActorBox() without the actor returns an "+
			"error; got: %+v", got)
	}
}

// The output of the Python of outboxPermalinkID for remoteObjectID.
const notePermalinkID = "permalink-e2fa2245aa24dcf3d6233321a46074b5"

// inboxNote gives a note of the inbox from the actor of savedBoxActor.
func inboxNote(t testing.TB) *app.InboxObject {
	t.Helper()
	return &app.InboxObject{
		APTypeColumn: "Note",
		APIDColumn:   remoteObjectID,
		ObjectData: app.ObjectData{
			"id": remoteObjectID, "type": "Note", "content": "<p>Hello</p>",
		},
		APPublishedAtColumn: time.Date(2024, time.January, 2, 3, 4, 5, 0, time.UTC),
		VisibilityColumn:    app.VisibilityPublic,
		ActorRelation:       savedBoxActor(t, nil),
	}
}

// inboxShare gives a share of the inbox from the actor of savedBoxActor, without the
// shared object.
func inboxShare(t testing.TB) *app.InboxObject {
	t.Helper()
	return &app.InboxObject{
		APTypeColumn:        "Announce",
		APIDColumn:          remoteActorID + "/share",
		APPublishedAtColumn: time.Date(2024, time.January, 2, 3, 4, 5, 0, time.UTC),
		ActorRelation:       savedBoxActor(t, nil),
	}
}

// The expected title and "See more" link are the output of Jinja for the template of the
// original. The original writes the title also before the doctype. The port does not.
func TestAdminProfilePageTitleAndSeeMoreLink(t *testing.T) {
	const title = `<title>Alice - Alice &lt;A&gt;</title>`
	// parts matches the start of the page, each title with the name of the local actor,
	// and the box of the "See more" link.
	parts := regexp.MustCompile(
		`^<!DOCTYPE HTML>|<title>Alice - [^/]*</title>|<div class="box"> <p>.*?</div>`)
	tests := []struct {
		name       string
		nextCursor string
		want       []string
	}{
		{name: "the last page", want: []string{`<!DOCTYPE HTML>`, title}},
		{
			name:       "with a next page",
			nextCursor: "nextCursor",
			want: []string{
				`<!DOCTYPE HTML>`,
				title,
				`<div class="box"> <p> <a href="?actor_id=` + remoteActorID +
					`&amp;cursor=nextCursor"> See more </a> </p> </div>`,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setConfig(t)
			const target = localURL + "/admin/profile?actor_id=" + remoteActorID
			layout := requestLayout(localURL, target)
			layout.LocalActor = localActor(t, nil)
			layout.IsAdmin = true
			data := templates.AdminProfilePage{
				Layout:     layout,
				Actor:      savedBoxActor(t, app.RawObject{"name": "Alice <A>"}),
				NextCursor: tt.nextCursor,
			}

			got := executePage(t, "admin_profile.html", data)

			if diff := cmp.Diff(tt.want, parts.FindAllString(got, -1)); diff != "" {
				t.Errorf("Templates.Execute(\"admin_profile.html\") parts returned diff "+
					"(-want,+got):\n%s", diff)
			}
		})
	}
}

func TestAdminProfilePageObjects(t *testing.T) {
	// parts matches the link to the remote profile, which only a detailed actor box has,
	// the line of a share, and the first tag of an object box.
	parts := regexp.MustCompile(`class="label-btn">remote profile</a>` +
		`|<div class="actor-action"> <a href="[^"]*"> <img [^>]*> [^<]*</a> shared ` +
		`|<div class="ap-object [^>]*>`)
	const (
		details = `class="label-btn">remote profile</a>`
		shared  = `<div class="actor-action"> <a href="https://me.example/admin/profile` +
			`?actor_id=` + remoteActorID + `"> <img class="tiny-actor-icon" ` +
			`src="https://me.example/static/nopic.png" alt=""> alice </a> shared `
	)
	tests := []struct {
		name    string
		objects func(t testing.TB) []*app.InboxObject
		want    []string
	}{
		{
			name:    "no objects",
			objects: func(testing.TB) []*app.InboxObject { return nil },
			want:    []string{details},
		},
		{
			name: "a note",
			objects: func(t testing.TB) []*app.InboxObject {
				return []*app.InboxObject{inboxNote(t)}
			},
			want: []string{
				details, `<div class="ap-object h-entry" id="` + notePermalinkID + `">`,
			},
		},
		{
			name: "a share of an object of the inbox",
			objects: func(t testing.TB) []*app.InboxObject {
				share := inboxShare(t)
				share.RelatesToInboxObjectID = new(int64(1))
				share.RelatesToInboxObject = inboxQuestion(t, endedPollEnd)
				return []*app.InboxObject{share}
			},
			want: []string{
				details, shared,
				`<div class="ap-object h-entry" id="` + questionPermalinkID + `">`,
			},
		},
		{
			name: "a share of an object of the outbox",
			objects: func(testing.TB) []*app.InboxObject {
				share := inboxShare(t)
				share.RelatesToOutboxObjectID = new(int64(1))
				share.RelatesToOutboxObject = outboxObject("Note", nil)
				return []*app.InboxObject{share}
			},
			want: []string{
				details, shared,
				`<div class="ap-object h-entry" id="` + outboxPermalinkID + `">`,
			},
		},
		{
			name: "a share without the object",
			objects: func(t testing.TB) []*app.InboxObject {
				share := inboxShare(t)
				share.RelatesToInboxObjectID = new(int64(1))
				return []*app.InboxObject{share}
			},
			want: []string{details, shared},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setConfig(t)
			setLocalActor(t)
			const target = localURL + "/admin/profile?actor_id=" + remoteActorID
			layout := requestLayout(localURL, target)
			layout.LocalActor = localActor(t, nil)
			layout.IsAdmin = true
			data := templates.AdminProfilePage{
				Layout:         layout,
				Actor:          savedBoxActor(t, nil),
				ActorsMetadata: app.ActorsMetadata{remoteActorID: {}},
				InboxObjects:   tt.objects(t),
			}

			got := executePage(t, "admin_profile.html", data)

			if diff := cmp.Diff(tt.want, parts.FindAllString(got, -1)); diff != "" {
				t.Errorf("Templates.Execute(\"admin_profile.html\") parts returned diff "+
					"(-want,+got):\n%s", diff)
			}
		})
	}
}

// The expected title and lines of the threads are the output of Jinja for the template of
// the original.
func TestAdminDirectMessagesPage(t *testing.T) {
	// parts matches the title of the page, the line with the actors of a thread, and the
	// first tag of an object box.
	parts := regexp.MustCompile(`<title>Alice - [^<]*</title>` +
		`|<div class="actor-action">.*?</div>|<div class="ap-object [^>]*>`)
	const (
		title = `<title>Alice - Direct messages</title>`
		bobID = "https://other.example/users/bob"
		alice = ` <a href="https://me.example/admin/profile?actor_id=` + remoteActorID +
			`"> @alice@remote.example </a>`
		bob = ` <a href="https://me.example/admin/profile?actor_id=` + bobID +
			`"> @bob@other.example </a>`
	)
	tests := []struct {
		name    string
		threads func(t testing.TB) []templates.DirectMessageThread
		want    []string
	}{
		{
			name:    "no threads",
			threads: func(testing.TB) []templates.DirectMessageThread { return nil },
			want:    []string{title},
		},
		{
			name: "two threads",
			threads: func(t testing.TB) []templates.DirectMessageThread {
				second := savedBoxActor(t, nil)
				second.APIDColumn = bobID
				second.HandleColumn = new("@bob@other.example")
				return []templates.DirectMessageThread{
					{
						Object: inboxNote(t),
						Actors: []*app.Actor{savedBoxActor(t, nil), second},
					},
					{Object: outboxObject("Note", nil)},
				}
			},
			want: []string{
				title,
				`<div class="actor-action"> With` + alice + bob + ` </div>`,
				`<div class="ap-object h-entry" id="` + notePermalinkID + `">`,
				`<div class="actor-action"> With </div>`,
				`<div class="ap-object h-entry" id="` + outboxPermalinkID + `">`,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setConfig(t)
			setLocalActor(t)
			layout := pageLayout(t)
			layout.IsAdmin = true
			data := templates.AdminDirectMessagesPage{Layout: layout, Threads: tt.threads(t)}

			got := executePage(t, "admin_direct_messages.html", data)

			if diff := cmp.Diff(tt.want, parts.FindAllString(got, -1)); diff != "" {
				t.Errorf("Templates.Execute(\"admin_direct_messages.html\") parts returned "+
					"diff (-want,+got):\n%s", diff)
			}
		})
	}
}
