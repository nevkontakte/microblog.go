package templates_test

import (
	"fmt"
	"html/template"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"

	"github.com/nevkontakte/microblog.go/internal/app"
	"github.com/nevkontakte/microblog.go/internal/templates"
)

// pageLayout gives the Layout of a visitor's request of a page, with a local actor.
func pageLayout(t testing.TB) templates.Layout {
	t.Helper()
	layout := requestLayout(localURL, localURL+"/page")
	layout.LocalActor = localActor(t, nil)
	layout.CSRFToken = "csrfToken"
	return layout
}

// executePage executes the page name of the embedded templates with data. It gives each
// run of white space as one space, as renderPart does.
func executePage(t testing.TB, name string, data any) string {
	t.Helper()
	tmpl, err := templates.Load(templates.Embedded(), templates.Funcs())
	if err != nil {
		t.Fatalf("want: templates.Load() loads the embedded templates; got: %v", err)
	}
	var b strings.Builder
	if err := tmpl.Execute(&b, name, data); err != nil {
		t.Fatalf("want: Templates.Execute(%q) returns no error; got: %v", name, err)
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

func TestErrorPage(t *testing.T) {
	tests := []struct {
		name  string
		title string
		want  []string
	}{
		{
			name:  "a title with HTML",
			title: "<em>Gone</em>",
			want: []string{
				`<title>&lt;em&gt;Gone&lt;/em&gt;</title>`,
				`<h1 class="error-title"><em>Gone</em></h1>`,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setConfig(t)
			data := templates.ErrorPage{Layout: pageLayout(t), Title: tt.title}

			got := executePage(t, "error.html", data)

			want := append([]string{`<!DOCTYPE HTML>`, `<main class="main-flex">`, `</html>`},
				tt.want...)
			checkFragments(t, `Templates.Execute("error.html")`, got, want,
				[]string{`<header id="header">`})
		})
	}
}

func TestRedirectPages(t *testing.T) {
	const (
		redirectText = "You are being redirected to: "
		remoteText   = "You are being redirected to your instance: "
	)
	tests := []struct {
		name string
		page string
		url  string
		// wantLink is the paragraph with the link.
		wantLink string
	}{
		{
			// html/template would percent-encode these characters in the href.
			name: "a URL that only needs HTML escapes", page: "redirect.html",
			url: `https://remote.example/é\%zz?state=a "b'(c)`,
			wantLink: redirectText +
				`<a href="https://remote.example/é\%zz?state=a &#34;b&#39;(c)">` +
				`https://remote.example/é\%zz?state=a &#34;b&#39;(c)</a>`,
		},
		{
			name: "redirect to a remote instance", page: "redirect_to_remote_instance.html",
			url: "https://remote.example/follow",
			wantLink: remoteText + `<a href="https://remote.example/follow">` +
				`https://remote.example/follow</a>`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setConfig(t)
			data := templates.RedirectPage{Layout: pageLayout(t), URL: tt.url}

			got := executePage(t, tt.page, data)

			checkFragments(t, fmt.Sprintf("Templates.Execute(%q)", tt.page), got, []string{
				`<!DOCTYPE HTML>`,
				`<title>Alice's microblog - Redirect</title>`,
				`<main> <header id="header">`,
				`<p>` + tt.wantLink + `</p>`,
				`</html>`,
			}, []string{"main-flex"})
		})
	}
}

func TestLoginPage(t *testing.T) {
	const errorText = `<p class="primary-color">Invalid password.</p>`
	tests := []struct {
		name     string
		error    string
		redirect string
		want     []string
		notWant  []string
	}{
		{
			name:    "first visit",
			want:    []string{`<input type="hidden" name="redirect" value="">`},
			notWant: []string{errorText},
		},
		{
			name:     "invalid password",
			error:    "Invalid password",
			redirect: `/admin/stream?a="b"`,
			want: []string{
				errorText,
				`<input type="hidden" name="redirect" value="/admin/stream?a=&#34;b&#34;">`,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setConfig(t)
			data := templates.LoginPage{
				Layout: pageLayout(t), Error: tt.error, Redirect: tt.redirect,
			}

			got := executePage(t, "login.html", data)

			want := append([]string{
				`<!DOCTYPE HTML>`,
				`<meta name="robots" content="noindex, nofollow"> </head>`,
				`<main class="main-flex">`,
				`<form class="form" action="https://me.example/admin/login" method="POST">`,
				`<input type="hidden" name="csrf_token" value="csrfToken">`,
				`</html>`,
			}, tt.want...)
			notWant := append([]string{`<header id="header">`, "<title>"}, tt.notWant...)
			checkFragments(t, `Templates.Execute("login.html")`, got, want, notWant)
		})
	}
}

// between gives the part of page after the first start and before the next end.
func between(t testing.TB, page, start, end string) string {
	t.Helper()
	_, rest, found := strings.Cut(page, start)
	if !found {
		t.Fatalf("want: the page has %q; got: %q", start, page)
	}
	part, _, found := strings.Cut(rest, end)
	if !found {
		t.Fatalf("want: the page has %q after %q; got: %q", end, start, page)
	}
	return strings.TrimSpace(part)
}

// The expected markup of the pages below is the output of Jinja for the template of the
// original, with each run of white space as one space.

func TestIndexPageHead(t *testing.T) {
	const (
		start = `<title>Alice's microblog</title> ` +
			`<link rel="indieauth-metadata" ` +
			`href="https://me.example/.well-known/oauth-authorization-server"> ` +
			`<link rel="authorization_endpoint" href="https://me.example/auth"> ` +
			`<link rel="token_endpoint" href="https://me.example/token"> ` +
			`<link rel="micropub" href="https://me.example/micropub"> ` +
			`<link rel="alternate" href="https://me.example" title="ActivityPub profile" ` +
			`type="application/activity+json"> ` +
			`<meta content="profile" property="og:type" /> ` +
			`<meta content="https://me.example" property="og:url" /> ` +
			`<meta content="Alice's microblog" property="og:site_name" /> ` +
			`<meta content="Homepage" property="og:title" /> ` +
			`<meta content="Hello from Alice" property="og:description" /> `
		end = `<meta content="summary" property="twitter:card" /> ` +
			`<meta content="@alice@me.example" property="profile:username" />`
	)
	tests := []struct {
		name    string
		iconURL *string
		want    string
	}{
		{
			name:    "with an icon",
			iconURL: new(localURL + "/icon.png"),
			want: start +
				`<meta content="https://me.example/icon.png" property="og:image" /> ` + end,
		},
		{
			// The original writes content="None" here. The port writes no tag (#153).
			name: "without an icon",
			want: start + end,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setConfig(t)
			layout := pageLayout(t)
			layout.LocalActor = localActor(t, app.RawObject{"summary": "<p>Hello from Alice</p>"})
			layout.IconURL = tt.iconURL

			got := executePage(t, "index.html", templates.IndexPage{Layout: layout})

			// The title element of the page is the first one after the style element.
			head := "<title>" + between(t, got, "<title>", "</head>")
			if diff := cmp.Diff(tt.want, head); diff != "" {
				t.Errorf("Templates.Execute(\"index.html\") head returned diff (-want,+got):\n%s",
					diff)
			}
		})
	}
}

func TestIndexPageContent(t *testing.T) {
	const (
		feed = `<div class="h-feed"> ` +
			`<data class="p-name" value="Alice's notes"></data> </div>`
		previous = `<a href="https://me.example/?page=2">Previous</a>`
		next     = `<a href="https://me.example/?page=4">Next</a>`
	)
	// The page does not show an Article, so the feed of this object is empty.
	objects := []*app.OutboxObject{{APTypeColumn: "Article"}}
	tests := []struct {
		name                 string
		objects              []*app.OutboxObject
		hasPrevious, hasNext bool
		want                 string
	}{
		{
			name: "no objects",
			want: `<div class="empty-state"> <p>Nothing to see here yet!</p> </div>`,
		},
		{name: "one page", objects: objects, want: feed},
		{
			name: "the last page", objects: objects, hasPrevious: true,
			want: feed + ` <div class="box"> ` + previous + ` </div>`,
		},
		{
			name: "the first page", objects: objects, hasNext: true,
			want: feed + ` <div class="box"> ` + next + ` </div>`,
		},
		{
			name: "a page in the middle", objects: objects, hasPrevious: true, hasNext: true,
			want: feed + ` <div class="box"> ` + previous + " " + next + ` </div>`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setConfig(t)
			data := templates.IndexPage{
				Layout: pageLayout(t), Objects: tt.objects, CurrentPage: 3,
				HasPreviousPage: tt.hasPrevious, HasNextPage: tt.hasNext,
			}

			got := executePage(t, "index.html", data)

			content := between(t, got, "</header>", "</main>")
			if diff := cmp.Diff(tt.want, content); diff != "" {
				t.Errorf("Templates.Execute(\"index.html\") content returned diff "+
					"(-want,+got):\n%s", diff)
			}
		})
	}
}

func TestIndexPageObjects(t *testing.T) {
	// objectDiv matches the first tag of the template "object", with its class and ID.
	objectDiv := regexp.MustCompile(`<div class="ap-object [^>]*>`)
	// ofType gives an object of the outbox with the type apType and the public ID abc.
	ofType := func(apType string) *app.OutboxObject {
		return outboxObject(apType, app.RawObject{"name": "A name"})
	}
	announceOf := func(shared *app.InboxObject) *app.OutboxObject {
		announce := outboxObject("Announce", nil)
		announce.RelatesToInboxObjectID = new(int64(1))
		announce.RelatesToInboxObject = shared
		return announce
	}
	const ownBox = `<div class="ap-object h-entry" id="` + outboxPermalinkID + `">`
	tests := []struct {
		name   string
		object func(t testing.TB) *app.OutboxObject
		want   []string
	}{
		{
			name:   "a note",
			object: func(testing.TB) *app.OutboxObject { return ofType("Note") },
			want:   []string{ownBox},
		},
		{
			name:   "a video",
			object: func(testing.TB) *app.OutboxObject { return ofType("Video") },
			want:   []string{ownBox},
		},
		{
			name: "a poll",
			object: func(testing.TB) *app.OutboxObject {
				return outboxObject("Question", app.RawObject{"endTime": endedPollEnd})
			},
			want: []string{ownBox},
		},
		{
			name:   "an article",
			object: func(testing.TB) *app.OutboxObject { return ofType("Article") },
		},
		{
			name: "a share",
			object: func(t testing.TB) *app.OutboxObject {
				return announceOf(inboxQuestion(t, endedPollEnd))
			},
			want: []string{`<div class="ap-object " id="` + questionPermalinkID + `">`},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setConfig(t)
			setLocalActor(t)
			data := templates.IndexPage{
				Layout:  pageLayout(t),
				Objects: []*app.OutboxObject{tt.object(t)},
			}

			got := executePage(t, "index.html", data)

			boxes := objectDiv.FindAllString(got, -1)
			if diff := cmp.Diff(tt.want, boxes); diff != "" {
				t.Errorf("Templates.Execute(\"index.html\") object boxes returned diff "+
					"(-want,+got):\n%s", diff)
			}
		})
	}
}

// A share of an object that is not loaded shows the header of the share and no box.
func TestIndexPageShareWithoutTheObject(t *testing.T) {
	setConfig(t)
	announce := outboxObject("Announce", nil)
	// The words of timeago for this time do not change before the year 2060.
	announce.APPublishedAtColumn = time.Date(1980, time.January, 2, 3, 4, 5, 0, time.UTC)
	data := templates.IndexPage{
		Layout:  pageLayout(t),
		Objects: []*app.OutboxObject{announce},
	}

	got := executePage(t, "index.html", data)

	want := `<div class="h-feed"> <data class="p-name" value="Alice's notes"></data> ` +
		`<div class="h-entry" id="` + outboxPermalinkID + `"> ` +
		`<div class="shared-header"><strong>` +
		`<a class="p-author h-card" href="https://me.example">` +
		`<img class="tiny-actor-icon" src="https://me.example/static/nopic.png" alt=""> ` +
		`Alice</a></strong> shared ` +
		`<span title="1980-01-02T03:04:05">a long while ago</span></div> ` +
		`<div class="h-cite u-repost-of"> </div> </div> </div>`
	content := between(t, got, "</header>", "</main>")
	if diff := cmp.Diff(want, content); diff != "" {
		t.Errorf("Templates.Execute(\"index.html\") content returned diff (-want,+got):\n%s",
			diff)
	}
}

func TestArticlesPage(t *testing.T) {
	const (
		title = `<title>Alice's articles</title>`
		start = `<ul class="h-feed" id="articles"> ` +
			`<data class="p-name" value="Alice's articles"></data>`
		named = `<li class="h-entry"> <time class="muted dt-published" ` +
			`datetime="2024-01-02T03:04:05.000006">Jan 02, 2024</time> ` +
			`<a href="https://me.example/articles/0123456/my-article" ` +
			`class="u-url u-uid p-name">My &lt;article&gt;</a> </li>`
		unnamed = `<li class="h-entry"> <time class="muted dt-published" ` +
			`datetime="2024-01-02T03:04:05.000006">Jan 02, 2024</time> ` +
			`<a href="https://me.example/o/abc" class="u-url u-uid p-name">None</a> </li>`
	)
	withName := outboxObject("Article", app.RawObject{"name": "My <article>"})
	withName.PublicID = "0123456789abcdef"
	withName.Slug = new("my-article")
	tests := []struct {
		name    string
		objects []*app.OutboxObject
		want    string
	}{
		{name: "no articles", want: start + " </ul>"},
		{
			// BUG(port): the original writes "None" for an article without a name.
			name:    "an article with a name and one without",
			objects: []*app.OutboxObject{withName, outboxObject("Article", nil)},
			want:    start + " " + named + " " + unnamed + " </ul>",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setConfig(t)
			data := templates.ArticlesPage{Layout: pageLayout(t), Objects: tt.objects}

			got := executePage(t, "articles.html", data)

			checkFragments(t, `Templates.Execute("articles.html")`, got,
				[]string{title + " </head>", `<header id="header">`}, nil)
			content := between(t, got, "</header>", "</main>")
			if diff := cmp.Diff(tt.want, content); diff != "" {
				t.Errorf("Templates.Execute(\"articles.html\") content returned diff "+
					"(-want,+got):\n%s", diff)
			}
		})
	}
}

func TestObjectPageHead(t *testing.T) {
	// head gives the metadata of the page of the object, as the original writes it. title,
	// ogTitle and image are the parts that change between the cases.
	head := func(title, ogTitle, image string) string {
		return `<title>` + title + `</title> ` +
			`<link rel="webmention" href="https://me.example/webmentions"> ` +
			`<link rel="alternate" href="https://me.example/page" ` +
			`type="application/activity+json"> ` +
			`<meta name="description" content="Hello"> ` +
			`<meta content="article" property="og:type" /> ` +
			`<meta content="https://me.example/o/abc" property="og:url" /> ` +
			`<meta content="Alice's microblog" property="og:site_name" /> ` +
			`<meta content="` + ogTitle + `" property="og:title" /> ` +
			`<meta content="Hello" property="og:description" /> ` +
			image +
			`<meta content="summary" property="twitter:card" />`
	}
	// Each want is the output of Jinja for the block head of the original, with the same
	// values. The only difference is the og:image of an actor without an icon.
	tests := []struct {
		name string
		// object and actor have the properties of the object and of the local actor that
		// the case adds.
		object, actor app.RawObject
		want          string
	}{
		{
			// The original writes content="None" for og:image. The owner decided in the
			// review of #153 that the port writes no og:image.
			name: "an object without a name and an actor without an icon",
			want: head(`Alice: "Hello"`, "Note", ""),
		},
		{
			name:   "an object with a name",
			object: app.RawObject{"name": `My <article> & "more"`},
			want: head(`My &lt;article&gt; &amp; &#34;more&#34;`,
				`My &lt;article&gt; &amp; &#34;more&#34;`, ""),
		},
		{
			name:  "an actor with an icon",
			actor: app.RawObject{"icon": map[string]any{"url": localURL + "/icon.png"}},
			want: head(`Alice: "Hello"`, "Note",
				`<meta content="https://me.example/icon.png" property="og:image" /> `),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setConfig(t)
			setLocalActor(t)
			object := outboxObject("Note", tt.object)
			data := templates.ObjectPage{
				Layout:       pageLayout(t),
				RepliesTree:  &app.ReplyTreeNode{APObject: object, IsRequested: true, IsRoot: true},
				OutboxObject: object,
			}
			data.LocalActor = localActor(t, tt.actor)

			page := executePage(t, "object.html", data)

			got := "<title>" + between(t, page, "<title>", "</head>")
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf(`Templates.Execute("object.html") returned diff (-want,+got) `+
					"in the head:\n%s", diff)
			}
		})
	}
}

func TestObjectPageParts(t *testing.T) {
	const (
		adminMenu = `<div id="admin">`
		header    = `<header id="header">`
	)
	tests := []struct {
		name    string
		isAdmin bool
		// isAdminPage gives the data of the admin page of an object, without OutboxObject.
		isAdminPage bool
		want        []string
		notWant     []string
	}{
		{
			name:    "the public page for a visitor",
			want:    []string{"<title>", header},
			notWant: []string{adminMenu},
		},
		{
			name:    "the public page for the admin",
			isAdmin: true,
			want:    []string{"<title>", adminMenu, header},
		},
		{
			name:        "the admin page",
			isAdmin:     true,
			isAdminPage: true,
			want: []string{
				`<style></style> </head> <body> <div id="main"> <main> ` + adminMenu,
			},
			notWant: []string{"<title>", header, `rel="webmention"`, "og:type"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setConfig(t)
			setLocalActor(t)
			object := outboxObject("Note", nil)
			data := templates.ObjectPage{
				Layout:      pageLayout(t),
				RepliesTree: &app.ReplyTreeNode{APObject: object, IsRequested: true, IsRoot: true},
			}
			data.IsAdmin = tt.isAdmin
			if !tt.isAdminPage {
				data.OutboxObject = object
			}

			got := executePage(t, "object.html", data)

			want := append([]string{
				`<!DOCTYPE HTML>`,
				`<div class="h-entry"> <div class="ap-object`,
				`<footer class="footer">`,
				`</html>`,
			}, tt.want...)
			checkFragments(t, `Templates.Execute("object.html")`, got, want, tt.notWant)
		})
	}
}

// The markup of the tree is the macro display_replies_tree of the original. The defines
// "object" and "webmention_reply" write each node, and they have their own tests.
func TestObjectPageTree(t *testing.T) {
	setConfig(t)
	setLocalActor(t)
	root := outboxObject("Note", app.RawObject{"content": "<p>Root</p>"})
	requested := outboxObject("Note", nil)
	sibling := inboxQuestion(t, endedPollEnd)
	reply := &app.WebmentionReply{
		Face:         &app.Face{URL: "https://remote.example/bob", Name: "Bob"},
		Content:      "<p>A reply</p>",
		URL:          "https://remote.example/bob/reply",
		PublishedAt:  time.Date(2024, time.January, 2, 3, 4, 5, 0, time.UTC),
		InReplyTo:    outboxObjectID,
		WebmentionID: 7,
	}
	layout := pageLayout(t)
	data := templates.ObjectPage{
		Layout: layout,
		RepliesTree: &app.ReplyTreeNode{
			APObject: root,
			IsRoot:   true,
			Children: []*app.ReplyTreeNode{
				{
					APObject:    requested,
					IsRequested: true,
					Children:    []*app.ReplyTreeNode{{WmReply: reply}},
				},
				{APObject: sibling},
			},
		},
		OutboxObject: requested,
		Likes:        []*app.Face{{URL: "https://remote.example/carol", Name: "Carol"}},
		Shares:       []*app.Face{{URL: "https://remote.example/dan", Name: "Dan"}},
		Webmentions: []*app.Webmention{{
			Source: "https://remote.example/mention", Target: outboxObjectID,
		}},
	}
	// comment gives the markup of a node that is not the requested object and not a reply
	// from a Webmention.
	comment := func(object app.BaseObject) string {
		box := layout.ObjectBox(object)
		box.IsHEntry = false
		return `<div class="u-comment h-cite"> ` + renderPart(t, "object", box) + ` </div>`
	}
	requestedBox := layout.ObjectBox(requested)
	requestedBox.Likes, requestedBox.Shares = data.Likes, data.Shares
	requestedBox.Webmentions = data.Webmentions
	requestedBox.Expanded, requestedBox.IsObjectPage, requestedBox.IsHEntry = true, true, false
	replyBox := templates.WebmentionReplyBox{Layout: layout, Reply: reply}
	want := strings.Join([]string{
		`<div class="h-entry">`,
		comment(root),
		renderPart(t, "object", requestedBox),
		renderPart(t, "webmention_reply", replyBox),
		comment(sibling),
		`</div>`,
	}, " ")

	page := executePage(t, "object.html", data)

	got := `<div class="h-entry"> ` + between(t, page, `<div class="h-entry">`, `</main>`)
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf(`Templates.Execute("object.html") returned diff (-want,+got) in the tree:`+
			"\n%s", diff)
	}
}

func TestObjectPageReplies(t *testing.T) {
	setLocalActor(t)
	object := outboxObject("Note", nil)
	other := inboxQuestion(t, openPollEnd)
	reply := &app.WebmentionReply{WebmentionID: 7}
	likes := []*app.Face{{Name: "Carol"}}
	shares := []*app.Face{{Name: "Dan"}}
	webmentions := []*app.Webmention{{ID: 3}}
	// requestedNode gives the data of the node of the requested object.
	requestedNode := func(isExpanded bool, children ...templates.ReplyNode) templates.ReplyNode {
		box := templates.Layout{}.ObjectBox(object)
		box.Likes, box.Shares, box.Webmentions = likes, shares, webmentions
		box.Expanded, box.IsObjectPage, box.IsHEntry = isExpanded, true, false
		return templates.ReplyNode{Object: &box, IsRequested: true, Children: children}
	}
	// otherNode gives the data of the node of another object.
	otherNode := func(children ...templates.ReplyNode) templates.ReplyNode {
		box := templates.Layout{}.ObjectBox(other)
		box.IsHEntry = false
		return templates.ReplyNode{Object: &box, Children: children}
	}
	webmentionNode := templates.ReplyNode{
		WebmentionReply: &templates.WebmentionReplyBox{Reply: reply},
	}
	tests := []struct {
		name string
		tree *app.ReplyTreeNode
		want templates.ReplyNode
	}{
		{
			// The requested object is not expanded when it is the root.
			name: "the requested object is the root",
			tree: &app.ReplyTreeNode{
				APObject: object, IsRequested: true, IsRoot: true,
				Children: []*app.ReplyTreeNode{{APObject: other}, {WmReply: reply}},
			},
			want: requestedNode(false, otherNode(), webmentionNode),
		},
		{
			name: "the requested object is a reply",
			tree: &app.ReplyTreeNode{
				APObject: other, IsRoot: true,
				Children: []*app.ReplyTreeNode{{
					APObject: object, IsRequested: true,
					Children: []*app.ReplyTreeNode{{APObject: other}},
				}},
			},
			want: otherNode(requestedNode(true, otherNode())),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := templates.ObjectPage{
				RepliesTree: tt.tree, Likes: likes, Shares: shares, Webmentions: webmentions,
			}

			got := data.Replies()

			// Each box has the Layout of the page, which is empty here.
			if diff := cmp.Diff(tt.want, got, cmpopts.IgnoreTypes(templates.Layout{})); diff != "" {
				t.Errorf("ObjectPage.Replies() returned diff (-want,+got):\n%s", diff)
			}
		})
	}
}

func TestObjectPageObjectName(t *testing.T) {
	tests := []struct {
		name      string
		object    app.RawObject
		want      string
		wantError bool
	}{
		{name: "a name", object: app.RawObject{"name": "My article"}, want: "My article"},
		{name: "no name"},
		{name: "a name that is a list", object: app.RawObject{"name": []any{}}, wantError: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := templates.ObjectPage{OutboxObject: outboxObject("Note", tt.object)}

			got, err := data.ObjectName()

			if (err != nil) != tt.wantError {
				t.Fatalf("want: ObjectPage.ObjectName() returns an error: %t; got: %v",
					tt.wantError, err)
			}
			if got != tt.want {
				t.Errorf("want: ObjectPage.ObjectName() returns %q; got: %q", tt.want, got)
			}
		})
	}
}

func TestObjectPageExcerpt(t *testing.T) {
	// Each object has the content "<p>Hello</p>" unless the case changes it.
	tests := []struct {
		name      string
		object    app.RawObject
		want      string
		wantError bool
	}{
		{
			name:   "the content and not the summary",
			object: app.RawObject{"summary": "A summary"},
			want:   "Hello",
		},
		{
			name:   "no content",
			object: app.RawObject{"content": nil, "summary": "<p>A summary</p>"},
			want:   "A summary",
		},
		{
			name:   "the content is empty",
			object: app.RawObject{"content": "", "summary": "<p>A summary</p>"},
			want:   "A summary",
		},
		{
			name:      "no content and no summary",
			object:    app.RawObject{"content": nil},
			wantError: true,
		},
		{
			name:      "a content that is a list",
			object:    app.RawObject{"content": []any{"Hello"}},
			wantError: true,
		},
		{
			name:      "a summary that is a list",
			object:    app.RawObject{"content": "", "summary": []any{"Hello"}},
			wantError: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := templates.ObjectPage{OutboxObject: outboxObject("Note", tt.object)}

			got, err := data.Excerpt()

			if (err != nil) != tt.wantError {
				t.Fatalf("want: ObjectPage.Excerpt() returns an error: %t; got: %v",
					tt.wantError, err)
			}
			if got != tt.want {
				t.Errorf("want: ObjectPage.Excerpt() returns %q; got: %q", tt.want, got)
			}
		})
	}
}

// The excerpt is truncate(50) of Jinja, without killwords. TestTruncate tests the form of
// the filter with killwords.
func TestObjectPageExcerptLength(t *testing.T) {
	// Each want is the output of this Python, with s the text of the content of the case:
	// jinja2.Environment().from_string("{{ s | truncate(50) }}").render(s=s)
	tests := []struct{ name, content, want string }{
		{
			// 55 characters and 56 bytes: the leeway counts characters.
			name:    "at the leeway",
			content: strings.Repeat("abcde ", 9) + "é",
			want:    strings.Repeat("abcde ", 9) + "é",
		},
		{
			// The cut is at the end of a word, and the filter also drops that word.
			name:    "over the leeway",
			content: strings.Repeat("abcde ", 9) + "ab",
			want:    strings.Repeat("abcde ", 6) + "abcde...",
		},
		{
			name:    "no space",
			content: strings.Repeat("é", 56),
			want:    strings.Repeat("é", 47) + "...",
		},
		{
			// The text is "abc def", an empty line and the letters. A line break does not
			// divide words.
			name:    "a line break",
			content: "<p>abc def</p><p>" + strings.Repeat("g", 60) + "</p>",
			want:    "abc...",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := templates.ObjectPage{
				OutboxObject: outboxObject("Note", app.RawObject{"content": tt.content}),
			}

			got, err := data.Excerpt()
			if err != nil {
				t.Fatalf("want: ObjectPage.Excerpt() returns no error; got: %v", err)
			}

			if got != tt.want {
				t.Errorf("want: ObjectPage.Excerpt() of %q returns %q; got: %q",
					tt.content, tt.want, got)
			}
		})
	}
}

// checkPageContent executes the page name with data. It compares the parts that the page
// itself writes with wantHead and wantContent: the head from <title>, and the content
// between the header and the footer.
func checkPageContent(t testing.TB, name string, data any, wantHead, wantContent string) {
	t.Helper()
	got := executePage(t, name, data)
	head := "<title>" + between(t, got, "<title>", "</head>")
	content := between(t, got, "</header>", "</main>")
	if diff := cmp.Diff(wantHead, head); diff != "" {
		t.Errorf("the head of Templates.Execute(%q) returned diff (-want,+got):\n%s", name, diff)
	}
	if diff := cmp.Diff(wantContent, content); diff != "" {
		t.Errorf("the content of Templates.Execute(%q) returned diff (-want,+got):\n%s",
			name, diff)
	}
}

// The expected markup of the tests below is the output of Jinja for the template of the
// original, with stubs for its layout, its header and its macros.

func TestFollowListPages(t *testing.T) {
	const noIndex = ` <meta name="robots" content="noindex, nofollow">`
	pages := []struct {
		page string
		// data gives the data of the page with the actors of its list.
		data     func(templates.Layout, []*app.Actor, app.ActorsMetadata) any
		wantHead string
		// wantID is the id of the element of the list.
		wantID     string
		wantManage string
	}{
		{
			page: "followers.html",
			data: func(l templates.Layout, actors []*app.Actor, m app.ActorsMetadata) any {
				l.FollowersCount = int64(3 * len(actors))
				data := templates.FollowersPage{Layout: l, ActorsMetadata: m}
				for _, actor := range actors {
					data.Followers = append(data.Followers, &app.Follower{Actor: actor})
				}
				return data
			},
			wantHead: `<title>Alice's followers</title>` + noIndex,
			wantID:   "followers",
			wantManage: `<a href="https://me.example/admin/inbox?filter_by=Follow">` +
				`Manage followers</a>`,
		},
		{
			page: "following.html",
			data: func(l templates.Layout, actors []*app.Actor, m app.ActorsMetadata) any {
				l.FollowingCount = int64(3 * len(actors))
				data := templates.FollowingPage{Layout: l, ActorsMetadata: m}
				for _, actor := range actors {
					data.Following = append(data.Following, &app.Following{Actor: actor})
				}
				return data
			},
			wantHead: `<title>Alice's follows</title>` + noIndex,
			wantID:   "following",
			wantManage: `<a href="https://me.example/admin/outbox?filter_by=Follow">` +
				`Manage follows</a>`,
		},
	}
	for _, tt := range pages {
		t.Run(tt.page+" for a visitor without actors", func(t *testing.T) {
			setConfig(t)
			data := tt.data(pageLayout(t), nil, nil)

			want := `<div id="` + tt.wantID + `"> <ul> </ul> </div>`
			checkPageContent(t, tt.page, data, tt.wantHead, want)
		})
		t.Run(tt.page+" for the admin with more actors", func(t *testing.T) {
			setConfig(t)
			layout := pageLayout(t)
			layout.IsAdmin = true
			actor := savedBoxActor(t, nil)
			metadata := app.ActorsMetadata{remoteActorID: {IsFollower: true}}

			// The list has 1 of 3 actors. The box of the actor has the relation.
			box := renderPart(t, "actor", layout.ActorBox(actor, metadata))
			want := `<div id="` + tt.wantID + `"> <ul> <li> ` + box + ` </li> </ul> ` +
				`<div class="box"> <p>And 2 more.</p> </div> ` +
				`<div class="box"> <p>` + tt.wantManage + `</p> </div> </div>`
			checkPageContent(t, tt.page, tt.data(layout, []*app.Actor{actor}, metadata),
				tt.wantHead, want)
		})
	}
}

func TestCustomPage(t *testing.T) {
	const (
		title   = `<title>Me &amp; &lt;you&gt;</title>`
		iconURL = localURL + "/icon.png"

		profile = title +
			` <link rel="indieauth-metadata" ` +
			`href="https://me.example/.well-known/oauth-authorization-server">` +
			` <link rel="authorization_endpoint" href="https://me.example/auth">` +
			` <link rel="token_endpoint" href="https://me.example/token">` +
			` <link rel="micropub" href="https://me.example/micropub">` +
			` <link rel="alternate" href="https://me.example" title="ActivityPub profile" ` +
			`type="application/activity+json">` +
			` <meta content="profile" property="og:type" />` +
			` <meta content="https://me.example" property="og:url" />` +
			` <meta content="Alice's microblog" property="og:site_name" />` +
			` <meta content="Homepage" property="og:title" />` +
			` <meta content="Hello &amp; _welcome_" property="og:description" />`
		twitter = ` <meta content="summary" property="twitter:card" />` +
			` <meta content="@alice@me.example" property="profile:username" />`
	)
	tests := []struct {
		name     string
		path     string
		iconURL  *string
		wantHead string
	}{
		{
			name: "the homepage", path: "/", iconURL: new(iconURL),
			wantHead: profile +
				` <meta content="https://me.example/icon.png" property="og:image" />` + twitter,
		},
		{
			// The original writes content="None". The owner decided in the review of #153
			// that the port writes no og:image.
			name: "the homepage without an icon", path: "/",
			wantHead: profile + twitter,
		},
		{name: "another page", path: "/about", iconURL: new(iconURL), wantHead: title},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setConfig(t)
			layout := requestLayout(localURL, localURL+tt.path)
			layout.LocalActor = localActor(t, app.RawObject{
				"summary": "<p>Hello &amp; <em>welcome</em></p>",
			})
			layout.IconURL = tt.iconURL
			data := templates.CustomPage{
				Layout:  layout,
				Title:   "Me & <you>",
				Content: template.HTML(`<h1 class="t">About "me"</h1>`),
			}

			checkPageContent(t, "custom_page.html", data, tt.wantHead,
				`<div class="box"> <h1 class="t">About "me"</h1> </div>`)
		})
	}
}

func TestRemoteFollowPage(t *testing.T) {
	setConfig(t)
	data := templates.RemoteFollowPage{Layout: pageLayout(t)}

	checkPageContent(t, "remote_follow.html", data,
		`<title>Remote follow Alice</title> <meta name="robots" content="noindex, nofollow">`,
		`<div class="box"> <h2>Remotely follow Alice</h2> `+
			`<form class="form" action="https://me.example/remote_follow" method="POST"> `+
			`<input type="hidden" name="csrf_token" value="csrfToken"> `+
			`<input type="text" name="profile" placeholder="you@instance.tld" autofocus> `+
			`<input type="submit" value="follow"> </form> </div>`)
}

func TestRemoteInteractPage(t *testing.T) {
	setConfig(t)
	setLocalActor(t)
	layout := pageLayout(t)
	object := outboxObject("Note", nil)
	data := templates.RemoteInteractPage{Layout: layout, OutboxObject: object}

	// The original shows the object with the defaults of display_object.
	box := renderPart(t, "object", layout.ObjectBox(object))
	checkPageContent(t, "remote_interact.html", data,
		`<title>Interact from your instance</title> `+
			`<meta name="robots" content="noindex, nofollow">`,
		`<div class="box"> <h2>Interact with this object</h2> </div> `+box+
			` <div class="box"> <form class="form" `+
			`action="https://me.example/remote_interaction" method="POST"> `+
			`<input type="hidden" name="csrf_token" value="csrfToken"> `+
			`<input type="text" name="profile" placeholder="you@instance.tld" autofocus> `+
			`<input type="hidden" name="ap_id" value="https://me.example/o/abc"> `+
			`<input type="submit" value="interact from your instance"> </form> </div>`)
}

// The expected markup of the two tests below is the output of Jinja 3.1.6 for the template
// of the original, without the white space.
func TestLookupPage(t *testing.T) {
	const (
		intro = `<div class="box"> <p>Interact with an ActivityPub object via its URL ` +
			`or look for a user using <i>@user@domain.tld</i></p> ` +
			`<form class="form" action="https://me.example/admin/lookup" method="GET"> `
		submit   = ` <input type="submit" value="Lookup"> </form> </div>`
		errorBox = ` <div class="box error-box"> <p>`
		errorEnd = `</p> </div>`
		query    = "@bob@remote.example"
		searched = intro + `<input type="text" name="query" value="` + query + `" autofocus>` +
			submit + errorBox
	)
	tests := []struct {
		name  string
		query string
		error app.FetchErrorTypeEnum
		want  string
	}{
		{
			name: "no query",
			want: intro + `<input type="text" name="query" value="" autofocus>` + submit,
		},
		{
			name:  "not found",
			query: query,
			error: app.FetchErrorTypeNotFound,
			want:  searched + "The remote object is unavailable." + errorEnd,
		},
		{
			name:  "unauthorized",
			query: query,
			error: app.FetchErrorTypeUnauthorized,
			want:  searched + "Missing permissions to fetch the remote object." + errorEnd,
		},
		{
			name:  "timeout",
			query: query,
			error: app.FetchErrorTypeTimeout,
			want:  searched + "Lookup timed out, please try refreshing the page." + errorEnd,
		},
		{
			name:  "another error",
			query: query,
			error: app.FetchErrorTypeInternalError,
			want: searched +
				"Unexpected error, please check the logs and report an issue if needed." + errorEnd,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setConfig(t)
			data := templates.LookupPage{Layout: pageLayout(t), Query: tt.query, Error: tt.error}

			got := executePage(t, "lookup.html", data)

			checkFragments(t, `Templates.Execute("lookup.html")`, got,
				[]string{`<title>Alice - Lookup</title>`}, nil)
			if diff := cmp.Diff(tt.want, between(t, got, "<main>", "</main>")); diff != "" {
				t.Errorf("Templates.Execute(\"lookup.html\") returned diff (-want,+got):\n%s", diff)
			}
		})
	}
}

func TestLookupPageResult(t *testing.T) {
	const (
		// Only the box of an actor with details has this link.
		details = `class="label-btn">remote profile</a>`
		// Only the box of an object has this form.
		like = `action="https://me.example/admin/actions/like"`
		// Each box of an actor has this text when the page passes the relations of the actor.
		follower = "<li>follows you</li>"
	)
	tests := []struct {
		name string
		// result sets the result of the lookup of actor in page.
		result  func(t testing.TB, page *templates.LookupPage, actor *app.RemoteActor)
		want    []string
		notWant []string
	}{
		{
			name: "an actor",
			result: func(_ testing.TB, page *templates.LookupPage, actor *app.RemoteActor) {
				page.Actor = actor
			},
			want:    []string{details, follower},
			notWant: []string{like, "error-box"},
		},
		{
			name: "an object",
			result: func(t testing.TB, page *templates.LookupPage, actor *app.RemoteActor) {
				t.Helper()
				raw := app.RawObject{
					"id": remoteObjectID, "type": "Note", "attributedTo": remoteActorID,
					"published": "2024-01-02T03:04:05Z", "to": []any{app.ASPublic},
					"content": "<p>Hello</p>",
				}
				object, err := app.NewRemoteObject(raw, actor)
				if err != nil {
					t.Fatalf("want: app.NewRemoteObject(%v) returns no error; got: %v", raw, err)
				}
				page.Object = object
			},
			want:    []string{like, follower, "<p>Hello</p>"},
			notWant: []string{details, "error-box"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setConfig(t)
			layout := pageLayout(t)
			layout.IsAdmin = true
			data := templates.LookupPage{
				Layout:         layout,
				ActorsMetadata: app.ActorsMetadata{remoteActorID: {IsFollower: true}},
			}
			tt.result(t, &data, boxActor(t, nil))

			got := executePage(t, "lookup.html", data)

			content := between(t, got, "<main>", "</main>")
			checkFragments(t, `Templates.Execute("lookup.html")`, content,
				tt.want, tt.notWant)
		})
	}
}

func TestIndieAuthFlowPage(t *testing.T) {
	// The original has <div class"indieauth-box">, with no "=". The port fixes the typo.
	const (
		start = `<div class="box"> <div class="indieauth-box"> `
		form  = `<form method="POST" action="https://me.example/admin/indieauth" class="form"> ` +
			`<input type="hidden" name="csrf_token" value="csrfToken"> `
		end = `<input type="submit" value="login"> </form> </div> </div> </div> </div>`
	)
	tests := []struct {
		name string
		page templates.IndieAuthFlowPage
		want string
	}{
		{
			name: "all values",
			page: templates.IndieAuthFlowPage{
				// The media proxy keeps a URL of this server.
				ClientLogo:          localURL + "/logo.png",
				ClientName:          new("My app"),
				ClientURL:           "https://app.example/",
				Scopes:              []string{"profile", "create"},
				RedirectURI:         new("https://app.example/callback"),
				State:               "xyz",
				ClientID:            "https://app.example/",
				Me:                  new(localURL),
				ResponseType:        "code",
				CodeChallenge:       "challenge",
				CodeChallengeMethod: "S256",
			},
			want: start +
				`<div class="indieauth-logo"> ` +
				`<img src="https://me.example/logo.png" alt="My app logo"> </div> ` +
				`<div class="indieauth-details"> <div> ` +
				`<a class="scolor" href="https://app.example/">My app</a> ` +
				`<p>wants you to login as <strong class="lcolor">https://me.example</strong> ` +
				`with the following redirect URI: <code>https://app.example/callback</code>.</p> ` +
				form +
				`<h3>Scopes</h3> <ul> ` +
				`<li><input type="checkbox" name="scopes" value="profile" id="scope-profile">` +
				`<label for="scope-profile">profile</label> </li> ` +
				`<li><input type="checkbox" name="scopes" value="create" id="scope-create">` +
				`<label for="scope-create">create</label> </li> </ul> ` +
				`<input type="hidden" name="redirect_uri" value="https://app.example/callback"> ` +
				`<input type="hidden" name="state" value="xyz"> ` +
				`<input type="hidden" name="client_id" value="https://app.example/"> ` +
				`<input type="hidden" name="me" value="https://me.example"> ` +
				`<input type="hidden" name="response_type" value="code"> ` +
				`<input type="hidden" name="code_challenge" value="challenge"> ` +
				`<input type="hidden" name="code_challenge_method" value="S256"> ` +
				end,
		},
		{
			// No logo, no URL, no scopes, and None for each value that can be None.
			name: "missing values",
			page: templates.IndieAuthFlowPage{ClientID: "abc", ResponseType: "id"},
			want: start +
				`<div class="indieauth-details"> <div> <span class="scolor">None</span> ` +
				`<p>wants you to login with the following redirect URI: <code>None</code>.</p> ` +
				form +
				`<input type="hidden" name="redirect_uri" value="None"> ` +
				`<input type="hidden" name="state" value=""> ` +
				`<input type="hidden" name="client_id" value="abc"> ` +
				`<input type="hidden" name="me" value="None"> ` +
				`<input type="hidden" name="response_type" value="id"> ` +
				`<input type="hidden" name="code_challenge" value=""> ` +
				`<input type="hidden" name="code_challenge_method" value=""> ` +
				end,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setConfig(t)
			data := tt.page
			data.Layout = pageLayout(t)

			got := executePage(t, "indieauth_flow.html", data)

			if diff := cmp.Diff(tt.want, between(t, got, "<main>", "</main>")); diff != "" {
				t.Errorf("Templates.Execute(\"indieauth_flow.html\") returned diff (-want,+got):\n%s",
					diff)
			}
		})
	}
}

// A pointer to "" is true in a template, and "" is false in the original.
func TestIndieAuthFlowPageWithAnEmptyMe(t *testing.T) {
	setConfig(t)
	data := templates.IndieAuthFlowPage{Layout: pageLayout(t), Me: new("")}

	got := executePage(t, "indieauth_flow.html", data)

	checkFragments(t, `Templates.Execute("indieauth_flow.html")`, got, []string{
		`<p>wants you to login with the following redirect URI:`,
		`<input type="hidden" name="me" value="">`,
	}, []string{`class="lcolor"`})
}
