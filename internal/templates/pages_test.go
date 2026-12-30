package templates_test

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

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
