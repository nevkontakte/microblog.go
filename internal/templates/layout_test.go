package templates_test

import (
	"context"
	"html/template"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/nevkontakte/microblog.go/internal/app"
	"github.com/nevkontakte/microblog.go/internal/config"
	"github.com/nevkontakte/microblog.go/internal/templates"
)

// requestLayout gives a Layout with the BaseURL baseURL for a request of target.
func requestLayout(baseURL, target string) templates.Layout {
	return templates.Layout{
		BaseURL: baseURL,
		Request: httptest.NewRequest(http.MethodGet, target, nil),
	}
}

// renderPart renders the part name of the embedded templates with layout. It gives each
// run of white space as one space: white space is not part of the contract of a part, so
// the tests of the parts compare fragments of this output.
func renderPart(t testing.TB, name string, layout templates.Layout) string {
	t.Helper()
	tmpl, err := templates.Load(templates.Embedded(), templates.Funcs())
	if err != nil {
		t.Fatalf("want: templates.Load() loads the embedded templates; got: %v", err)
	}
	got, err := tmpl.Render(name, layout)
	if err != nil {
		t.Fatalf("want: Templates.Render(%q) returns no error; got: %v", name, err)
	}
	return strings.Join(strings.Fields(string(got)), " ")
}

// checkFragments reports each string of want that the output got does not have, and each
// string of notWant that it has. call names the function under test with its subject, as
// `Templates.Render("header")`.
func checkFragments(t testing.TB, call, got string, want, notWant []string) {
	t.Helper()
	for _, fragment := range want {
		if !strings.Contains(got, fragment) {
			t.Errorf("want: %s writes %q; got: %q", call, fragment, got)
		}
	}
	for _, fragment := range notWant {
		if strings.Contains(got, fragment) {
			t.Errorf("want: %s does not write %q; got: %q", call, fragment, got)
		}
	}
}

// localActor gives an actor of this server with the name "Alice", and with the other
// properties of its ActivityPub object from properties.
func localActor(t testing.TB, properties app.RawObject) *app.RemoteActor {
	t.Helper()
	raw := app.RawObject{
		"id": localActorID, "type": "Person", "preferredUsername": "alice", "name": "Alice",
	}
	maps.Copy(raw, properties)
	handle := "@alice@me.example"
	actor, err := app.NewRemoteActor(context.Background(), raw, &handle)
	if err != nil {
		t.Fatalf("want: app.NewRemoteActor(%v) returns no error; got: %v", raw, err)
	}
	return actor
}

func TestLayoutHead(t *testing.T) {
	// The request has another scheme and host than BaseURL, to show which URL uses which.
	layout := requestLayout(localURL+"/blog", "http://other.example/articles")
	layout.LocalActor = localActor(t, nil)
	layout.CSSHash = "cssHash"

	got := renderPart(t, "layout_head", layout)

	checkFragments(t, `Templates.Render("layout_head")`, got, []string{
		`<link rel="stylesheet" href="https://me.example/blog/static/css/main.css?v=cssHash">`,
		`<link rel="alternate" title="Alice's microblog" type="application/json" ` +
			`href="http://other.example/feed.json" />`,
		`<link rel="alternate" href="http://other.example/feed.rss" ` +
			`type="application/rss+xml" title="Alice's microblog">`,
		`<link rel="alternate" href="http://other.example/feed.atom" ` +
			`type="application/atom+xml" title="Alice's microblog">`,
	}, nil)
}

func TestAdminMenu(t *testing.T) {
	tests := []struct {
		name          string
		notifications int64
		want          []string
		notWant       []string
	}{
		{
			name: "no new notifications",
			want: []string{
				`<a href="https://me.example/admin/stream" class="active">Stream</a>`,
				`<a href="https://me.example/admin/notifications">Notifications</a> </li>`,
			},
			notWant: []string{"(0)"},
		},
		{
			name:          "new notifications",
			notifications: 2,
			want: []string{
				`<a href="https://me.example/admin/notifications">Notifications</a> (2)</li>`,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			layout := requestLayout(localURL, localURL+"/admin/stream")
			layout.IsAdmin = true
			layout.NotificationsCount = tt.notifications

			got := renderPart(t, "admin_menu", layout)

			checkFragments(t, `Templates.Render("admin_menu")`, got, tt.want, tt.notWant)
		})
	}
}

func TestAdminMenuOfAVisitor(t *testing.T) {
	got := renderPart(t, "admin_menu", requestLayout(localURL, "/"))

	if got != "" {
		t.Errorf(`want: Templates.Render("admin_menu") writes nothing; got: %q`, got)
	}
}

func TestFooter(t *testing.T) {
	// html/template writes "+" as "&#43;".
	defaultFooter := []string{
		`Powered by <a href="https://docs.microblog.pub">microblog.pub</a>`,
		`<code>2.0.0&#43;abc1234</code>`,
		`<a href="https://me.example/admin/login">Admin</a>.`,
		`<script src="https://me.example/static/common.js?v=jsHash"></script>`,
	}
	const adminScript = `<script src="https://me.example/static/common-admin.js?v=jsHash">`
	tests := []struct {
		name         string
		customFooter template.HTML
		isAdmin      bool
		want         []string
		notWant      []string
	}{
		{name: "no custom footer", want: defaultFooter, notWant: []string{adminScript}},
		{
			name:         "custom footer",
			customFooter: `<p>My <b>footer</b></p>`,
			want:         []string{`<div class="box"> <p>My <b>footer</b></p> </div>`},
			notWant:      []string{"Powered by"},
		},
		{name: "admin", isAdmin: true, want: []string{adminScript}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			layout := requestLayout(localURL, localURL+"/")
			layout.MicroblogpubVersion = "2.0.0+abc1234"
			layout.JSHash = "jsHash"
			layout.CustomFooter = tt.customFooter
			layout.IsAdmin = tt.isAdmin

			got := renderPart(t, "footer", layout)

			checkFragments(t, `Templates.Render("footer")`, got, tt.want, tt.notWant)
		})
	}
}

func TestHeader(t *testing.T) {
	const (
		articlesLink  = `<a href="https://me.example/articles">Articles</a>`
		followersLink = `<a href="https://me.example/followers">Followers</a> ` +
			`<span class="counter">3</span>`
		followingLink = `<a href="https://me.example/following">Following</a> ` +
			`<span class="counter">4</span>`
	)
	tests := []struct {
		name string
		// actor has the properties of the local actor that the case adds.
		actor app.RawObject
		// change changes the Layout of the case. It can be nil.
		change  func(layout *templates.Layout)
		want    []string
		notWant []string
	}{
		{
			name:  "an actor with an icon",
			actor: app.RawObject{"icon": map[string]any{"url": localURL + "/icon.png"}},
			want: []string{
				`<data class="u-photo" value="https://me.example/icon.png"></data>`,
			},
		},
		{
			// The original writes value="None". The owner decided in the review of #153
			// that the port writes no u-photo.
			name:    "an actor without an icon",
			notWant: []string{"u-photo"},
		},
		{
			name: "a PropertyValue attachment",
			actor: app.RawObject{"attachment": []any{map[string]any{
				"type": "PropertyValue", "name": "Website", "value": "<b>my site</b>",
			}}},
			want: []string{
				`<dl> <dt class="muted" title="Website">Website</dt> ` +
					`<dd><b>my site</b></dd> </dl>`,
			},
		},
		{
			name: "an attachment of another type",
			actor: app.RawObject{"attachment": []any{map[string]any{
				"type": "IdentityProof", "name": "Proof", "value": "abc",
			}}},
			want:    []string{`<dl> </dl>`},
			notWant: []string{"Proof"},
		},
		{
			name:    "no articles",
			want:    []string{followersLink, followingLink},
			notWant: []string{"Articles"},
		},
		{
			name:   "articles",
			change: func(layout *templates.Layout) { layout.ArticlesCount = 1 },
			want:   []string{articlesLink},
		},
		{
			name: "a visitor and hidden lists",
			change: func(layout *templates.Layout) {
				layout.HidesFollowers, layout.HidesFollowing = true, true
			},
			notWant: []string{"Followers", "Following"},
		},
		{
			name: "the admin and hidden lists",
			change: func(layout *templates.Layout) {
				layout.HidesFollowers, layout.HidesFollowing = true, true
				layout.IsAdmin = true
			},
			want: []string{followersLink, followingLink},
		},
		{
			name: "items of the navigation bar",
			change: func(layout *templates.Layout) {
				layout.NavBarItems = config.NavBarItems{
					IndexNavbarItem:  &config.NavBarItem{Path: "/home", Title: "Home"},
					ExtraNavbarItems: []config.NavBarItem{{Path: "/about", Title: "About"}},
				}
			},
			want: []string{
				`<li><a href="/home">Home</a></li> ` +
					`<li><a href="https://me.example/" class="active">Notes</a></li>`,
				`<a href="https://me.example/remote_follow">Remote follow</a></li> ` +
					`<a href="/about">About</a>`,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setConfig(t)
			layout := requestLayout(localURL, localURL+"/")
			layout.LocalActor = localActor(t, tt.actor)
			layout.FollowersCount, layout.FollowingCount = 3, 4
			if tt.change != nil {
				tt.change(&layout)
			}

			got := renderPart(t, "header", layout)

			checkFragments(t, `Templates.Render("header")`, got, tt.want, tt.notWant)
		})
	}
}
