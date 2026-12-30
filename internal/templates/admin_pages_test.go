package templates_test

import (
	"io"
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

// adminNewPage gives the AdminNewPage of a request of target by the admin, for a new post
// without emoji.
func adminNewPage(t testing.TB, target string) templates.AdminNewPage {
	t.Helper()
	layout := pageLayout(t)
	layout.Request = requestLayout(localURL, target).Request
	layout.IsAdmin = true
	layout.JSHash = "jsHash"
	page := templates.AdminNewPage{Layout: layout}
	for _, name := range []app.VisibilityEnum{
		app.VisibilityPublic, app.VisibilityUnlisted,
		app.VisibilityFollowersOnly, app.VisibilityDirect,
	} {
		choice := templates.VisibilityChoice{Name: name, DisplayName: name.GetDisplayName()}
		page.VisibilityChoices = append(page.VisibilityChoices, choice)
	}
	return page
}

func TestAdminNewPageTypeLinks(t *testing.T) {
	links := func(active string) []templates.NavLink {
		return []templates.NavLink{
			{URL: "?type=Note", Text: "Note", Active: active == "Note"},
			{URL: "?type=Article", Text: "Article", Active: active == "Article"},
			{URL: "?type=Question", Text: "Question", Active: active == "Question"},
		}
	}
	tests := []struct {
		name  string
		query string
		want  []templates.NavLink
	}{
		{name: "no type", want: links("Note")},
		{name: "a type", query: "?type=Question", want: links("Question")},
		// The default is only for a request without the parameter.
		{name: "an empty type", query: "?type=", want: links("")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			page := adminNewPage(t, localURL+"/admin/new"+tt.query)

			got := page.TypeLinks()

			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("AdminNewPage.TypeLinks() of %q returned diff (-want,+got):\n%s",
					tt.query, diff)
			}
		})
	}
}

func TestAdminNewPageIsSelected(t *testing.T) {
	// The visibility of this object is "UNLISTED".
	reply := func(t testing.TB) app.AnyboxObject { return inboxQuestion(t, openPollEnd) }
	tests := []struct {
		name       string
		visibility string
		inReplyTo  func(t testing.TB) app.AnyboxObject
		want       []app.VisibilityEnum
	}{
		{name: "a new post"},
		{
			name:       "the visibility of the query",
			visibility: "DIRECT",
			want:       []app.VisibilityEnum{app.VisibilityDirect},
		},
		{name: "an unknown visibility", visibility: "direct"},
		{
			name:      "a reply",
			inReplyTo: reply,
			want:      []app.VisibilityEnum{app.VisibilityUnlisted},
		},
		{
			name:       "a reply with another visibility in the query",
			visibility: "DIRECT",
			inReplyTo:  reply,
			want:       []app.VisibilityEnum{app.VisibilityUnlisted, app.VisibilityDirect},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			page := adminNewPage(t, localURL+"/admin/new")
			page.Visibility = tt.visibility
			if tt.inReplyTo != nil {
				page.InReplyToObject = tt.inReplyTo(t)
			}

			var got []app.VisibilityEnum
			for _, choice := range page.VisibilityChoices {
				if page.IsSelected(choice.Name) {
					got = append(got, choice.Name)
				}
			}

			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("AdminNewPage.IsSelected() selected diff (-want,+got):\n%s", diff)
			}
		})
	}
}

func TestAdminNewPage(t *testing.T) {
	setConfig(t)
	data := adminNewPage(t, localURL+"/admin/new")
	// The port writes an emoji of the configuration as text, and escapes it (ADR 0079).
	data.Emojis = []string{"😀", "<b>"}
	data.CustomEmojis = []templates.CustomEmoji{
		{Name: ":goose:", URL: localURL + "/goose.png"},
	}

	got := executePage(t, "admin_new.html", data)

	title := between(t, got, "<title>", "</title>")
	if want := "Alice - New"; title != want {
		t.Errorf("want: Templates.Execute(\"admin_new.html\") title is %q; got: %q",
			want, title)
	}
	checkFragments(t, `Templates.Execute("admin_new.html")`, got,
		[]string{`<div id="admin">`}, []string{"In reply to:"})

	want := `<nav class="flexbox"> <ul> <li><a href="?type=Note" class="active">Note</a> </li> ` +
		`<li><a href="?type=Article">Article</a> </li> ` +
		`<li><a href="?type=Question">Question</a> </li> </ul> </nav> ` +
		`<form class="form admin-new" action="https://me.example/admin/actions/new" ` +
		`enctype="multipart/form-data" method="POST"> ` +
		`<input type="hidden" name="csrf_token" value="csrfToken"> ` +
		`<input type="hidden" name="redirect_url" value="https://me.example/admin/new"> ` +
		`<p> <select name="visibility"> ` +
		`<option value="PUBLIC" >` +
		`Public - sent to followers and visible on the homepage</option> ` +
		`<option value="UNLISTED" >` +
		`Unlisted - like public, but hidden from the homepage</option> ` +
		`<option value="FOLLOWERS_ONLY" >Followers only</option> ` +
		`<option value="DIRECT" >Direct - only visible for mentioned actors</option> ` +
		`</select> </p> ` +
		`<span class="ji">😀</span> <span class="ji">&lt;b&gt;</span> ` +
		`<span class="ji"><img src="https://me.example/goose.png" alt=":goose:" ` +
		`title=":goose:" class="custom-emoji"></span> ` +
		`<textarea name="content" rows="10" cols="50" autofocus="autofocus" ` +
		`designMode="on" placeholder="Hey!"></textarea> ` +
		`<p> <input type="text" name="content_warning" ` +
		`placeholder="content warning (will mark the post as sensitive)" ` +
		`class="width-95"> </p> ` +
		`<p> <input type="checkbox" name="is_sensitive" id="is_sensitive"> ` +
		`<label for="is_sensitive">Mark attachment(s) as sensitive</label> </p> ` +
		`<input type="hidden" name="in_reply_to" value=""> ` +
		`<p> <input id="files" name="files" type="file" class="width-95" multiple> </p> ` +
		`<div id="alts"></div> ` +
		`<p> <input type="submit" value="Publish"> </p> </form> </div> ` +
		`<script src="https://me.example/static/new.js?v=jsHash"></script>`
	// The menu of the admin is before this element.
	content := between(t, got, `<div class="box">`, "</main>")
	if diff := cmp.Diff(want, content); diff != "" {
		t.Errorf("Templates.Execute(\"admin_new.html\") content returned diff "+
			"(-want,+got):\n%s", diff)
	}
}

func TestAdminNewPageReply(t *testing.T) {
	setConfig(t)
	setLocalActor(t)
	data := adminNewPage(t, localURL+"/admin/new?in_reply_to="+questionID)
	data.InReplyToObject = inboxQuestion(t, endedPollEnd)
	data.Content = "@alice@remote.example "
	data.ContentWarning = `a "spoiler"`

	got := executePage(t, "admin_new.html", data)

	checkFragments(t, `Templates.Execute("admin_new.html")`, got, []string{
		`<div class="actor-action">In reply to:</div> ` +
			`<div class="ap-object h-entry" id="` + questionPermalinkID + `">`,
		`<option value="UNLISTED" selected>`,
		`placeholder="Hey!">@alice@remote.example </textarea>`,
		`placeholder="content warning (will mark the post as sensitive)" ` +
			`value="a &#34;spoiler&#34;" class="width-95">`,
		`<input type="hidden" name="in_reply_to" value="` + questionID + `">`,
	}, nil)
}

// The type of the post adds fields before and after the text of the post.
func TestAdminNewPageFieldsOfTheType(t *testing.T) {
	const poll = `<p> <select name="poll_type"> ` +
		`<option value="oneOf">single choice</option> ` +
		`<option value="anyOf">multiple choices</option> </select> </p> ` +
		`<p> <select name="poll_duration"> ` +
		`<option value="5">ends in 5 minutes</option> ` +
		`<option value="30">ends in 30 minutes</option> ` +
		`<option value="60">ends in 1 hour</option> ` +
		`<option value="360">ends in 6 hours</option> ` +
		`<option value="1440">ends in 1 day</option> </select> </p> ` +
		`<p> <input type="text" name="poll_answer_1" class="width-95" ` +
		`placeholder="Option 1, leave empty to disable"> </p> ` +
		`<p> <input type="text" name="poll_answer_2" class="width-95" ` +
		`placeholder="Option 2, leave empty to disable"> </p> ` +
		`<p> <input type="text" name="poll_answer_3" class="width-95" ` +
		`placeholder="Option 3, leave empty to disable"> </p> ` +
		`<p> <input type="text" name="poll_answer_4" class="width-95" ` +
		`placeholder="Option 4, leave empty to disable"> </p>`
	tests := []struct {
		name       string
		query      string
		wantBefore string
		wantAfter  string
	}{
		{name: "a note"},
		{
			name:  "an article",
			query: "?type=Article",
			wantBefore: `<p> <input type="text" class="width-95" name="name" ` +
				`placeholder="Title"> </p>`,
		},
		{name: "a poll", query: "?type=Question", wantAfter: poll},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setConfig(t)
			data := adminNewPage(t, localURL+"/admin/new"+tt.query)

			got := executePage(t, "admin_new.html", data)

			before := between(t, got, "</select> </p>", "<textarea")
			if diff := cmp.Diff(tt.wantBefore, before); diff != "" {
				t.Errorf("Templates.Execute(\"admin_new.html\") fields before the text "+
					"returned diff (-want,+got):\n%s", diff)
			}
			after := between(t, got, "</textarea>", `<p> <input type="text" name="content_warning"`)
			if diff := cmp.Diff(tt.wantAfter, after); diff != "" {
				t.Errorf("Templates.Execute(\"admin_new.html\") fields after the text "+
					"returned diff (-want,+got):\n%s", diff)
			}
		})
	}
}

// notifiedAt is the time of each notification. The words of timeago for this time do not
// change before the year 2060.
var notifiedAt = time.Date(1980, time.January, 2, 3, 4, 5, 0, time.UTC)

// notification gives a notification of the type notificationType about the actor of
// savedBoxActor, with the name "Alice R.".
func notification(t testing.TB, notificationType app.NotificationType) *app.Notification {
	t.Helper()
	return &app.Notification{
		ID:               7,
		CreatedAt:        notifiedAt,
		NotificationType: &notificationType,
		Actor:            savedBoxActor(t, app.RawObject{"name": "Alice R."}),
	}
}

// notificationsPage gives the NotificationsPage of the admin with the notifications list.
func notificationsPage(t testing.TB, list ...*app.Notification) templates.NotificationsPage {
	t.Helper()
	layout := pageLayout(t)
	layout.IsAdmin = true
	return templates.NotificationsPage{Layout: layout, Notifications: list}
}

// The expected markup of the pages below is the output of Jinja for the template of the
// original, with each run of white space as one space.

func TestNotificationsPageList(t *testing.T) {
	const list = `<div id="notifications"> </div>`
	tests := []struct {
		name       string
		nextCursor string
		unread     int64
		want       string
	}{
		{name: "one page", want: list},
		{
			name:       "a next page",
			nextCursor: "abc=",
			want: list + ` <div class="box"> <p> <a href="?cursor=abc="> ` +
				`See more </a> </p> </div>`,
		},
		{
			name:       "a next page with unread notifications",
			nextCursor: "abc=",
			unread:     2,
			want: list + ` <div class="box"> <p> <a href="?cursor=abc="> ` +
				`See more (2 unread left) </a> </p> </div>`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setConfig(t)
			data := notificationsPage(t)
			data.NextCursor, data.MoreUnreadCount = tt.nextCursor, tt.unread

			got := executePage(t, "notifications.html", data)

			checkFragments(t, `Templates.Execute("notifications.html")`, got, []string{
				`<title>Alice - Notifications</title> </head>`,
				`<div id="admin">`,
			}, nil)
			const heading = `<div class="box"> <h2>Notifications</h2> </div>`
			content := between(t, got, heading, "</main>")
			if diff := cmp.Diff(tt.want, content); diff != "" {
				t.Errorf("Templates.Execute(\"notifications.html\") content returned diff "+
					"(-want,+got):\n%s", diff)
			}
		})
	}
}

func TestNotificationsPageEntries(t *testing.T) {
	const (
		oldActorID = "https://old.example/users/alice"
		source     = "https://blog.example/post"

		profile = `<a href="https://me.example/admin/profile?actor_id=` +
			`https://remote.example/users/alice"> `
		icon = `<img class="tiny-actor-icon" src="https://me.example/static/nopic.png" alt=""> `
		when = ` <span title="1980-01-02T03:04:05">a long while ago</span>`
		end  = ` </div>`

		actorWrapper = `<div class="ap-object">`
		actorBox     = `<div class="actor-box h-card p-author">`
		handle       = `<div class="actor-handle p-name">@alice@remote.example</div>`
		localHandle  = `<div class="actor-handle p-name">@alice@me.example</div>`
		ownObject    = `<div class="ap-object h-entry" id="` + outboxPermalinkID + `">`
		inboxObject  = `<div class="ap-object h-entry" id="` + questionPermalinkID + `">`

		link = `<a class="bold" href="` + source + `">` + source + `</a>`
	)
	// line gives the line of a notification with no icon.
	line := func(text string) string {
		return `<div class="actor-action"> ` + profile + `Alice R.</a> ` + text + when + end
	}
	iconLine := func(text string) string {
		return `<div class="actor-action"> ` + profile + icon + `Alice R.</a> ` + text + when +
			end
	}
	mention := func(verb, author string) string {
		return `<div class="actor-action" title="1980-01-02T03:04:05"> ` + verb +
			` webmention from ` + author + link + end
	}
	// withActor gives the parts of an entry with the line first and the box of the actor.
	withActor := func(first string) []string {
		return []string{first, actorWrapper, actorBox, handle}
	}
	// withPost gives the parts of an entry with the line first and a post of this server.
	// The box of a post has the box of its author.
	withPost := func(first string) []string {
		return []string{first, ownObject, actorBox, localHandle}
	}
	// ownPost adds a post of this server to a notification.
	ownPost := func(_ testing.TB, n *app.Notification) {
		n.OutboxObject = outboxObject("Note", nil)
	}
	webmentionOf := func(microformats map[string]any) func(testing.TB, *app.Notification) {
		return func(t testing.TB, n *app.Notification) {
			ownPost(t, n)
			n.Webmention = &app.Webmention{
				ID: 1, Source: source, SourceMicroformats: microformats,
			}
		}
	}
	withAuthor := webmentionOf(map[string]any{"items": []any{map[string]any{
		"type": []any{"h-entry"},
		"properties": map[string]any{"author": []any{map[string]any{
			"type": []any{"h-card"},
			"properties": map[string]any{
				"name": []any{"Ann"}, "photo": []any{source + "/me.png"},
			},
		}}},
	}}})
	const annLink = `<a href="">Ann</a> `

	tests := []struct {
		name             string
		notificationType app.NotificationType
		// change adds to the notification, or is nil.
		change func(testing.TB, *app.Notification)
		// want has the lines of the entry and the first tags of its boxes.
		want []string
	}{
		{
			name:             "a new follower",
			notificationType: app.NotificationTypeNewFollower,
			want:             withActor(line("followed you")),
		},
		{
			name:             "a notification that is new",
			notificationType: app.NotificationTypeNewFollower,
			change:           func(_ testing.TB, n *app.Notification) { n.IsNew = true },
			want: withActor(`<div class="actor-action"> ` + profile +
				`Alice R.</a> followed you` + when + ` <span class="new">new</span>` + end),
		},
		{
			name:             "a follow request",
			notificationType: app.NotificationTypePendingIncomingFollower,
			want:             withActor(line("sent a follow request")),
		},
		{name: "a rejected follower", notificationType: app.NotificationTypeRejectedFollower},
		{
			name:             "an unfollow",
			notificationType: app.NotificationTypeUnfollow,
			want:             withActor(line("unfollowed you")),
		},
		{
			name:             "an accepted follow request",
			notificationType: app.NotificationTypeFollowRequestAccepted,
			want:             withActor(line("accepted your follow request")),
		},
		{
			name:             "a rejected follow request",
			notificationType: app.NotificationTypeFollowRequestRejected,
			want:             withActor(line("rejected your follow request")),
		},
		{
			name:             "blocked",
			notificationType: app.NotificationTypeBlocked,
			want:             withActor(line("blocked you")),
		},
		{
			name:             "unblocked",
			notificationType: app.NotificationTypeUnblocked,
			want:             withActor(line("unblocked you")),
		},
		{
			name:             "a block",
			notificationType: app.NotificationTypeBlock,
			want:             withActor(line("was blocked")),
		},
		{
			name:             "an unblock",
			notificationType: app.NotificationTypeUnblock,
			want:             withActor(line("was unblocked")),
		},
		{
			name:             "a like",
			notificationType: app.NotificationTypeLike,
			change:           ownPost,
			want:             withPost(iconLine("liked a post")),
		},
		{
			name:             "a like of a post that is gone",
			notificationType: app.NotificationTypeLike,
			want:             []string{iconLine("liked a post")},
		},
		{
			name:             "an undone like",
			notificationType: app.NotificationTypeUndoLike,
			change:           ownPost,
			want:             withPost(iconLine("unliked a post")),
		},
		{
			name:             "a share",
			notificationType: app.NotificationTypeAnnounce,
			change:           ownPost,
			want:             withPost(iconLine("shared a post")),
		},
		{
			name:             "an undone share",
			notificationType: app.NotificationTypeUndoAnnounce,
			change:           ownPost,
			want:             withPost(iconLine("unshared a post")),
		},
		{
			name:             "a mention",
			notificationType: app.NotificationTypeMention,
			change: func(t testing.TB, n *app.Notification) {
				n.InboxObject = inboxQuestion(t, endedPollEnd)
			},
			want: []string{line("mentioned you"), inboxObject, actorBox, handle},
		},
		{
			name:             "a mention in a post that is gone",
			notificationType: app.NotificationTypeMention,
			want:             []string{line("mentioned you")},
		},
		{
			name:             "a new webmention",
			notificationType: app.NotificationTypeNewWebmention,
			change:           withAuthor,
			want:             withPost(mention("new", annLink)),
		},
		{
			name:             "a new webmention without an author",
			notificationType: app.NotificationTypeNewWebmention,
			change:           webmentionOf(nil),
			want:             withPost(mention("new", "")),
		},
		{
			name:             "an updated webmention",
			notificationType: app.NotificationTypeUpdatedWebmention,
			change:           withAuthor,
			want:             withPost(mention("updated", annLink)),
		},
		{
			name:             "a deleted webmention",
			notificationType: app.NotificationTypeDeletedWebmention,
			change:           withAuthor,
			want:             withPost(mention("deleted", annLink)),
		},
		{
			// The line is of the old actor, and the box is of the new actor.
			name:             "a move",
			notificationType: app.NotificationTypeMove,
			change: func(t testing.TB, n *app.Notification) {
				old := savedBoxActor(t, app.RawObject{"id": oldActorID, "name": "Old Alice"})
				old.HandleColumn = new("@old@old.example")
				n.InboxObject = &app.InboxObject{APIDColumn: remoteObjectID, ActorRelation: old}
			},
			// The port has a space before </a>, and the original has none.
			want: withActor(`<div class="actor-action"> ` +
				`<a href="https://me.example/admin/profile?actor_id=` + oldActorID + `"> ` +
				icon + `Old Alice </a> has moved to` + when + end),
		},
		{
			name:             "a move without the activity",
			notificationType: app.NotificationTypeMove,
			want: []string{
				`<div class="actor-action"> Implement NotificationType.MOVE </div>`,
			},
		},
		{
			name: "a notification without a type",
			change: func(_ testing.TB, n *app.Notification) {
				n.NotificationType = nil
			},
			want: []string{`<div class="actor-action"> Implement None </div>`},
		},
	}
	// parts matches a line, the first tag of a box and the handle in a box of an actor.
	parts := regexp.MustCompile(`<div class="actor-action"[^>]*>.*?</div>|` +
		`<div class="(?:ap-object|actor-box)[^>]*>|` +
		`<div class="actor-handle p-name">[^<]*</div>`)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setConfig(t)
			setLocalActor(t)
			entry := notification(t, tt.notificationType)
			if tt.change != nil {
				tt.change(t, entry)
			}

			got := executePage(t, "notifications.html", notificationsPage(t, entry))

			content := between(t, got, `<div id="notifications">`, "</main>")
			if diff := cmp.Diff(tt.want, parts.FindAllString(content, -1)); diff != "" {
				t.Errorf("Templates.Execute(\"notifications.html\") entry returned diff "+
					"(-want,+got):\n%s", diff)
			}
		})
	}
}

func TestNotificationsPageActorBox(t *testing.T) {
	const (
		accept = `action="https://me.example/admin/actions/accept_incoming_follow"`
		id     = `name="notification_id" value="7"`
		follow = `action="https://me.example/admin/actions/follow"`
	)
	tests := []struct {
		name             string
		notificationType app.NotificationType
		want             []string
		notWant          []string
	}{
		{
			name:             "a follow request has the answer buttons",
			notificationType: app.NotificationTypePendingIncomingFollower,
			want:             []string{accept, id, follow},
		},
		{
			name:             "another type has the actions of the actor only",
			notificationType: app.NotificationTypeNewFollower,
			want:             []string{follow},
			notWant:          []string{accept},
		},
		{
			// The original passes no actors_metadata for a move.
			name:             "a move has no actions",
			notificationType: app.NotificationTypeMove,
			notWant:          []string{accept, follow, "actor-metadata"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setConfig(t)
			entry := notification(t, tt.notificationType)
			entry.InboxObject = &app.InboxObject{
				APIDColumn: remoteObjectID, ActorRelation: savedBoxActor(t, nil),
			}
			data := notificationsPage(t, entry)
			data.ActorsMetadata = app.ActorsMetadata{remoteActorID: {}}

			got := executePage(t, "notifications.html", data)

			content := between(t, got, `<div id="notifications">`, "</main>")
			want := append([]string{`<div class="actor-box h-card p-author">`}, tt.want...)
			checkFragments(t, `Templates.Execute("notifications.html")`, content, want, tt.notWant)
		})
	}
}

func TestNotificationsPageWithoutAnActor(t *testing.T) {
	tests := []struct {
		name             string
		notificationType app.NotificationType
		// change removes an actor from the notification.
		change func(*app.Notification)
		// wantError is the part of the error that names the failed operation.
		wantError string
	}{
		{
			name:             "the actor of a line",
			notificationType: app.NotificationTypeLike,
			change:           func(n *app.Notification) { n.Actor = nil },
			wantError:        "show the line of the notification 7",
		},
		{
			name:             "the old actor of a move",
			notificationType: app.NotificationTypeMove,
			change:           func(n *app.Notification) { n.InboxObject.ActorRelation = nil },
			wantError:        "show the move of the notification 7",
		},
		{
			name:             "the new actor of a move",
			notificationType: app.NotificationTypeMove,
			change:           func(n *app.Notification) { n.Actor = nil },
			wantError:        "show the actor of the notification 7",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setConfig(t)
			entry := notification(t, tt.notificationType)
			entry.InboxObject = &app.InboxObject{
				APIDColumn: remoteObjectID, ActorRelation: savedBoxActor(t, nil),
			}
			tt.change(entry)
			tmpl, err := templates.Load(templates.Embedded(), templates.Funcs())
			if err != nil {
				t.Fatalf("want: templates.Load() loads the embedded templates; got: %v", err)
			}

			err = tmpl.Execute(io.Discard, "notifications.html", notificationsPage(t, entry))

			if err == nil || !strings.Contains(err.Error(), tt.wantError) {
				t.Errorf("want: Templates.Execute(\"notifications.html\") returns an error "+
					"with %q; got: %v", tt.wantError, err)
			}
		})
	}
}
