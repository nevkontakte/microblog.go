package templates_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"

	"github.com/nevkontakte/microblog.go/internal/app"
	"github.com/nevkontakte/microblog.go/internal/config"
	"github.com/nevkontakte/microblog.go/internal/database"
	"github.com/nevkontakte/microblog.go/internal/database/testdb"
	"github.com/nevkontakte/microblog.go/internal/datetime"
	"github.com/nevkontakte/microblog.go/internal/media"
	"github.com/nevkontakte/microblog.go/internal/templates"
)

const (
	localURL      = "https://me.example"
	localActorID  = localURL
	remoteActorID = "https://remote.example/users/alice"
)

// setConfig sets the configuration that the functions of the templates read, and
// restores it when the test ends.
func setConfig(t testing.TB) {
	t.Helper()
	oldCfg, oldID, oldBaseURL := config.Cfg, config.ID, config.BaseURL
	oldSession, oldCSRF := config.SessionSerializer, config.CSRFSerializer
	oldTimeout := config.SessionTimeout
	t.Cleanup(func() {
		config.Cfg, config.ID, config.BaseURL = oldCfg, oldID, oldBaseURL
		config.SessionSerializer, config.CSRFSerializer = oldSession, oldCSRF
		config.SessionTimeout = oldTimeout
	})
	config.Cfg = &config.Config{Secret: "s3cret"}
	config.ID, config.BaseURL = localURL, localURL
	config.SessionSerializer = config.NewURLSafeTimedSerializer("s3cret", localURL+".session")
	config.CSRFSerializer = config.NewURLSafeTimedSerializer("s3cret", localURL+".csrf")
	config.SessionTimeout = time.Hour
}

// loadPage loads the templates with one page, "page.html", of the text page.
func loadPage(t testing.TB, page string) *templates.Templates {
	t.Helper()
	files := fstest.MapFS{"page.html": {Data: []byte(page)}}
	tmpl, err := templates.Load(files, templates.Funcs())
	if err != nil {
		t.Fatalf("want: templates.Load(%q) returns no error; got: %v", page, err)
	}
	return tmpl
}

// execute gives the output of the page of the text page with data.
func execute(t testing.TB, page string, data any) (string, error) {
	t.Helper()
	var b strings.Builder
	err := loadPage(t, page).Execute(&b, "page.html", data)
	return b.String(), err
}

// checkPage executes the page of the text page with data and compares the output with
// want.
func checkPage(t testing.TB, page string, data any, want string) {
	t.Helper()
	got, err := execute(t, page, data)
	if err != nil {
		t.Fatalf("want: Templates.Execute(%q) returns no error; got: %v", page, err)
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Templates.Execute(%q) returned diff (-want,+got):\n%s", page, diff)
	}
}

// checkPageError executes the page of the text page with data and wants an error.
func checkPageError(t testing.TB, page string, data any) {
	t.Helper()
	got, err := execute(t, page, data)
	if err == nil {
		t.Errorf("want: Templates.Execute(%q) with %v returns an error; got: %q", page, data, got)
	}
}

func TestTimeago(t *testing.T) {
	// The value is hours before the clock, so the time that the test takes cannot change
	// the result.
	tests := []struct {
		name string
		zone *time.Location
	}{
		{name: "UTC", zone: time.UTC},
		// The zone of the value does not change the instant.
		{name: "another zone", zone: time.FixedZone("", 2*3600)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			value := datetime.Now().Add(-330 * time.Minute).In(tt.zone)
			checkPage(t, `{{timeago .}}`, value, "5 hours ago")
		})
	}
}

// remoteActor gives the actor of the ActivityPub object with the ID id and the tags tags.
func remoteActor(t testing.TB, id string, tags []any) *app.RemoteActor {
	t.Helper()
	handle := "@alice@remote.example"
	raw := app.RawObject{"id": id, "type": "Person", "tag": tags}
	actor, err := app.NewRemoteActor(context.Background(), raw, &handle)
	if err != nil {
		t.Fatalf("want: app.NewRemoteActor(%v) returns no error; got: %v", raw, err)
	}
	return actor
}

// note gives a Note with the ID id of the actor actorID, with the tags tags.
func note(t testing.TB, id, actorID string, tags []any) app.BaseObject {
	t.Helper()
	raw := app.RawObject{"id": id, "type": "Note", "attributedTo": actorID, "tag": tags}
	object, err := app.NewRemoteObject(raw, remoteActor(t, actorID, nil))
	if err != nil {
		t.Fatalf("want: app.NewRemoteObject(%v) returns no error; got: %v", raw, err)
	}
	return object
}

// cleanHTMLArgs are the arguments of clean_html. Content is a string, a *string or nil.
type cleanHTMLArgs struct {
	Content any
	Note    any
}

const cleanHTMLPage = `{{safe (clean_html .Content .Note)}}`

func TestCleanHTML(t *testing.T) {
	// The values are bleach.clean(_update_inline_imgs(content), tags=ALLOWED_TAGS,
	// attributes=ALLOWED_ATTRIBUTES, strip=True) of bleach 5.0.1 for a remote note, and
	// attributes=lambda tag, name, value: True for a local note. bleach writes <br> where
	// Go writes <br/>, and it writes the attributes of an image in another order. A comment
	// names each case where bluemonday gives a different document (rulebook §1).
	tests := []struct {
		name    string
		local   bool
		content string
		want    string
	}{
		{
			name:    "allowed tags stay",
			content: `<p>Hello <strong>bold</strong> <em>em</em><br>line</p>`,
			want:    `<p>Hello <strong>bold</strong> <em>em</em><br/>line</p>`,
		},
		{
			name:    "a tag that is not allowed leaves its text",
			content: `<p><font color="red">red</font> text</p>`,
			want:    `<p>red text</p>`,
		},
		{
			// bleach keeps the text of the script: "<p>a</p>alert(1)".
			name:    "a script is removed with its text",
			content: `<p>a</p><script>alert(1)</script>`,
			want:    `<p>a</p>`,
		},
		{
			// bleach writes a newline in place of the block element: "<p>a</p>\nb".
			name:    "a block element leaves its text",
			content: `<p>a</p><section>b</section>`,
			want:    `<p>a</p>b`,
		},
		{
			name:    "an unclosed element is closed",
			content: `<p><b>bold <i>it<div>open div`,
			want:    `<p><b>bold <i>it</i></b></p><div><b><i>open div</i></b></div>`,
		},
		{
			name: "classes",
			content: `<span class="h-card">a</span><span class="evil">b</span>` +
				`<div class="highlight">c</div><code class="k">d</code><p class="k">e</p>`,
			want: `<span class="h-card">a</span><span>b</span>` +
				`<div class="highlight">c</div><code class="k">d</code><p>e</p>`,
		},
		{
			name:    "a remote note loses other attributes",
			content: `<p style="color: red" data-x="1" class="foo">a</p>`,
			want:    `<p>a</p>`,
		},
		{
			name:    "a local note keeps all attributes and empties style",
			local:   true,
			content: `<p style="color: red" data-x="1" class="foo">a</p>`,
			want:    `<p style="" data-x="1" class="foo">a</p>`,
		},
		{
			name:    "http link",
			content: `<a href="http://remote.example/" title="t" rel="me">l</a>`,
			want:    `<a href="http://remote.example/" title="t">l</a>`,
		},
		{name: "tel link", content: `<a href="tel:+123">l</a>`, want: `<a>l</a>`},
		{
			name:    "javascript link",
			content: `<a href="JavaScript:alert(1)">l</a>`,
			want:    `<a>l</a>`,
		},
		{name: "relative link", content: `<a href="/o/abc">l</a>`, want: `<a href="/o/abc">l</a>`},
		{
			// The original shows a Twemoji image here. The port keeps the character
			// (ADR 0079).
			name:    "a local note keeps a Unicode emoji",
			local:   true,
			content: "<p>hi \U0001F600</p>",
			want:    "<p>hi \U0001F600</p>",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setConfig(t)
			object := note(t, "https://remote.example/o/1", remoteActorID, nil)
			if tt.local {
				object = note(t, localURL+"/o/1", localActorID, nil)
			}
			checkPage(t, cleanHTMLPage, cleanHTMLArgs{tt.content, object}, tt.want)
		})
	}
}

func TestCleanHTMLSendsImagesThroughTheMediaProxy(t *testing.T) {
	setConfig(t)
	object := note(t, "https://remote.example/o/1", remoteActorID, nil)
	content := `<p><img src="https://remote.example/a.png" alt="A" title="T" width="10"` +
		` onerror="x()"></p>`

	// bleach.clean(_update_inline_imgs(content), ...), with the attributes in the order of
	// Go. _media_proxy_url is media.ProxiedMediaURL here.
	want := `<p><img src="` + media.ProxiedMediaURL("https://remote.example/a.png") +
		`/740" alt="A" title="T" class="inline-img"/></p>`
	checkPage(t, cleanHTMLPage, cleanHTMLArgs{content, object}, want)
}

func TestCleanHTMLShowsCustomEmoji(t *testing.T) {
	// The expected URLs depend on the configuration, and the subtests do not change it.
	setConfig(t)
	const attackName = `:a" onmouseover="x():`
	blobURL := media.ProxiedMediaURL("https://remote.example/blob.png")
	blobImg := `<img class="custom-emoji" src="` + blobURL + `" title=":blob:" alt=":blob:"/>`
	// The expected values are those of _replace_custom_emojis(content, note) of the
	// original, except where a comment names a difference (ADR 0080).
	tests := []struct {
		name    string
		content string
		want    string
	}{
		{
			name:    "a name in text",
			content: "<p>:blob: :no_icon:</p>",
			want:    "<p>" + blobImg + " :no_icon:</p>",
		},
		{
			// The original also puts the image into the title of the link.
			name:    "a name in an attribute stays text",
			content: `<p><a title=":blob:">:blob:</a></p>`,
			want:    `<p><a title=":blob:">` + blobImg + `</a></p>`,
		},
		{
			// The original writes the name without escapes, so the image gets the handler
			// onmouseover.
			name:    "a name cannot add an attribute",
			content: "<p>" + attackName + "</p>",
			want: `<p><img class="custom-emoji" src="` + blobURL +
				`" title=":a&#34; onmouseover=&#34;x():" alt=":a&#34; onmouseover=&#34;x():"/></p>`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tags := []any{
				map[string]any{
					"type": "Emoji", "name": ":blob:",
					"icon": map[string]any{"url": "https://remote.example/blob.png"},
				},
				map[string]any{"type": "Emoji", "name": ":no_icon:"},
				map[string]any{
					"type": "Emoji", "name": attackName,
					"icon": map[string]any{"url": "https://remote.example/blob.png"},
				},
			}
			object := note(t, "https://remote.example/o/1", remoteActorID, tags)
			checkPage(t, cleanHTMLPage, cleanHTMLArgs{tt.content, object}, tt.want)
		})
	}
}

func TestCleanHTMLArgumentTypes(t *testing.T) {
	content := "<p>a</p>"
	tests := []struct {
		name    string
		content any
		actor   bool
		want    string
		wantErr bool
	}{
		{name: "pointer to a string", content: &content, want: content},
		{name: "nil pointer of an object", content: (*string)(nil), want: ""},
		{name: "nil of an object", content: nil, want: ""},
		{name: "summary of an actor", content: content, actor: true, want: content},
		{name: "nil pointer of an actor", content: (*string)(nil), actor: true, wantErr: true},
		{name: "number", content: 1, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setConfig(t)
			var holder any = note(t, "https://remote.example/o/1", remoteActorID, nil)
			if tt.actor {
				holder = remoteActor(t, remoteActorID, nil)
			}
			args := cleanHTMLArgs{tt.content, holder}
			if tt.wantErr {
				checkPageError(t, cleanHTMLPage, args)
				return
			}
			checkPage(t, cleanHTMLPage, args, tt.want)
		})
	}
}

func TestCleanHTMLWM(t *testing.T) {
	setConfig(t)
	content := `<p>para</p><b>b</b><a href="javascript:x" title="t">l</a>` +
		`<span class="h-card">s</span><br>x`

	// bleach.clean(content, attributes=ALLOWED_ATTRIBUTES, strip=True)
	want := `para<b>b</b><a title="t">l</a>sx`
	checkPage(t, `{{safe (clean_html_wm .)}}`, content, want)
}

func TestPluralize(t *testing.T) {
	// _pluralize(count) of the original. The counts of the models are int64.
	tests := []struct {
		count int64
		want  string
	}{
		{0, "like"},
		{1, "like"},
		{2, "likes"},
	}
	for _, tt := range tests {
		t.Run(strconv.FormatInt(tt.count, 10), func(t *testing.T) {
			checkPage(t, `like{{pluralize . "" "s"}}`, tt.count, tt.want)
		})
	}
}

// pollArgs are the arguments of poll_item_pct. VotersCount has the type that
// app.BaseObject.PollVotersCount gives.
type pollArgs struct {
	Item        app.RawObject
	VotersCount *int
}

func TestPollItemPct(t *testing.T) {
	// _poll_item_pct({"replies": {"totalItems": 2}}, voters_count)
	item := app.RawObject{"replies": map[string]any{"totalItems": float64(2)}}
	noVoters, threeVoters := 0, 3
	tests := []struct {
		name    string
		args    pollArgs
		want    string
		wantErr bool
	}{
		{name: "no voters", args: pollArgs{item, &noVoters}, want: "0"},
		{name: "rounds down", args: pollArgs{item, &threeVoters}, want: "66"},
		{name: "no count", args: pollArgs{app.RawObject{}, &threeVoters}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			page := `{{poll_item_pct .Item .VotersCount}}`
			if tt.wantErr {
				checkPageError(t, page, tt.args)
				return
			}
			checkPage(t, page, tt.args, tt.want)
		})
	}
}

func TestFormatDateOfParseDatetime(t *testing.T) {
	// _format_date(_parse_datetime(value)) of the original.
	tests := []struct {
		name    string
		value   string
		want    string
		wantErr bool
	}{
		{name: "keeps the offset", value: "2026-01-02T15:04:05+02:00", want: "Jan 02, 2026, 15:04"},
		{name: "no zone", value: "2026-01-02T15:04:05.5", want: "Jan 02, 2026, 15:04"},
		{name: "date only", value: "2026-01-02", want: "Jan 02, 2026, 00:00"},
		{name: "bad value", value: "tomorrow", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			page := `{{format_date (parse_datetime .)}}`
			if tt.wantErr {
				checkPageError(t, page, tt.value)
				return
			}
			checkPage(t, page, tt.value, tt.want)
		})
	}
}

func TestDomain(t *testing.T) {
	// urlparse(value).hostname
	tests := []struct {
		name    string
		value   string
		want    string
		wantErr bool
	}{
		{
			name: "port and upper case", value: "https://Remote.EXAMPLE:8443/x",
			want: "remote.example",
		},
		{name: "no host", value: "/users/alice", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.wantErr {
				checkPageError(t, `{{domain .}}`, tt.value)
				return
			}
			checkPage(t, `{{domain .}}`, tt.value, tt.want)
		})
	}
}

func TestMediaProxyURLWithoutAURL(t *testing.T) {
	setConfig(t)
	// _media_proxy_url("")
	checkPage(t, `{{media_proxy_url .}}`, "", "https://me.example/static/nopic.png")
}

func TestHasMediaType(t *testing.T) {
	png := "image/png"
	tests := []struct {
		name      string
		mediaType *string
		prefix    string
		want      string
	}{
		{"prefix", &png, "image", "true"},
		{"another type", &png, "video", "false"},
		{"no media type", nil, "image", "false"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := struct {
				Attachment app.Attachment
				Prefix     string
			}{app.Attachment{MediaType: tt.mediaType}, tt.prefix}
			checkPage(t, `{{has_media_type .Attachment .Prefix}}`, data, tt.want)
		})
	}
}

func TestIsCurrentUserAdmin(t *testing.T) {
	tests := []struct {
		name string
		// cookies are the values of the "session" cookies: "logged in" and "logged out"
		// stand for a signed session, and each other value goes into the cookie as it is.
		cookies []string
		want    bool
	}{
		{name: "no cookie", want: false},
		{name: "bad cookie", cookies: []string{"bad"}, want: false},
		{name: "logged in", cookies: []string{"logged in"}, want: true},
		{name: "the last cookie wins", cookies: []string{"logged in", "logged out"}, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setConfig(t)
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			for _, value := range tt.cookies {
				if value == "logged in" || value == "logged out" {
					value = sessionToken(t, value == "logged in")
				}
				r.AddCookie(&http.Cookie{Name: "session", Value: value})
			}

			if got := templates.IsCurrentUserAdmin(r); got != tt.want {
				t.Errorf("want: templates.IsCurrentUserAdmin(%q) returns %v; got: %v",
					tt.cookies, tt.want, got)
			}
		})
	}
}

// sessionToken gives the value of a session cookie, as the login handler makes it.
func sessionToken(t testing.TB, isLoggedIn bool) string {
	t.Helper()
	token, err := config.SessionSerializer.Dumps(map[string]any{"is_logged_in": isLoggedIn})
	if err != nil {
		t.Fatalf("want: URLSafeTimedSerializer.Dumps() returns no error; got: %v", err)
	}
	return token
}

// insertLayoutRows writes rows for the counts of the layout: 2 new notifications, 1
// article that the homepage can show, 3 followers and 4 followed actors. It also writes
// rows that no count includes.
func insertLayoutRows(t testing.TB) {
	t.Helper()
	const script = `
INSERT INTO notifications (created_at, is_new) VALUES
	('2026-01-01', 1), ('2026-01-01', 1), ('2026-01-01', 0);
INSERT INTO outbox (created_at, updated_at, public_id, ap_id, ap_object, ap_published_at,
	likes_count, announces_count, replies_count, is_pinned,
	ap_type, visibility, is_deleted, is_hidden_from_homepage)
SELECT '2026-01-01', '2026-01-01', column1, column1, '{}', '2026-01-01', 0, 0, 0, 0,
	column2, column3, column4, column5
FROM (VALUES
	('shown', 'Article', 'PUBLIC', 0, 0),
	('unlisted', 'Article', 'UNLISTED', 0, 0),
	('deleted', 'Article', 'PUBLIC', 1, 0),
	('hidden', 'Article', 'PUBLIC', 0, 1),
	('note', 'Note', 'PUBLIC', 0, 0));
INSERT INTO follower (created_at, updated_at, actor_id, inbox_object_id, ap_actor_id)
VALUES ('2026-01-01', '2026-01-01', 1, 1, 'a'), ('2026-01-01', '2026-01-01', 2, 2, 'b'),
	('2026-01-01', '2026-01-01', 3, 3, 'c');
INSERT INTO following (created_at, updated_at, actor_id, outbox_object_id, ap_actor_id)
VALUES ('2026-01-01', '2026-01-01', 1, 1, 'a'), ('2026-01-01', '2026-01-01', 2, 2, 'b'),
	('2026-01-01', '2026-01-01', 3, 3, 'c'), ('2026-01-01', '2026-01-01', 4, 4, 'd');
`
	if _, err := database.DB.ExecContext(context.Background(), script); err != nil {
		t.Fatalf("want: DB.ExecContext() writes the rows with no error; got: %v", err)
	}
}

// newLayout calls templates.NewLayout for r in a database session.
func newLayout(t testing.TB, r *http.Request) templates.Layout {
	t.Helper()
	var layout templates.Layout
	var err error
	handler := database.SessionMiddleware(http.HandlerFunc(
		func(_ http.ResponseWriter, r *http.Request) {
			layout, err = templates.NewLayout(r.Context(), r)
		}))
	handler.ServeHTTP(httptest.NewRecorder(), r)
	if err != nil {
		t.Fatalf("want: templates.NewLayout() returns no error; got: %v", err)
	}
	return layout
}

func TestNewLayout(t *testing.T) {
	tests := []struct {
		name              string
		isAdmin           bool
		wantNotifications int64
	}{
		{name: "visitor", isAdmin: false, wantNotifications: 0},
		{name: "admin", isAdmin: true, wantNotifications: 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setConfig(t)
			testdb.Open(t)
			insertLayoutRows(t)
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			if tt.isAdmin {
				r.AddCookie(&http.Cookie{Name: "session", Value: sessionToken(t, true)})
			}

			got := newLayout(t, r)

			// The other fields are copies of the configuration.
			want := templates.Layout{
				IsAdmin:            tt.isAdmin,
				NotificationsCount: tt.wantNotifications,
				ArticlesCount:      1,
				FollowersCount:     3,
				FollowingCount:     4,
			}
			counts := cmpopts.IgnoreFields(templates.Layout{}, "Request", "Debug",
				"MicroblogpubVersion", "CSRFToken", "HighlightCSS", "LocalActor",
				"CustomFooter", "JSHash", "CSSHash", "BaseURL", "HidesFollowers",
				"HidesFollowing", "NavBarItems", "IconURL")
			if diff := cmp.Diff(want, got, counts); diff != "" {
				t.Errorf("templates.NewLayout() returned diff (-want,+got):\n%s", diff)
			}
			if _, err := config.CSRFSerializer.Loads(got.CSRFToken, time.Hour); err != nil {
				t.Errorf("want: templates.NewLayout() gives a signed CSRF token; got: %q, %v",
					got.CSRFToken, err)
			}
		})
	}
}

func TestRenderTemplate(t *testing.T) {
	tmpl := loadPage(t, `<p>{{.}}</p>`)
	rec := httptest.NewRecorder()

	err := tmpl.RenderTemplate(rec, "page.html", "hi", http.StatusNotFound,
		map[string]string{"Cache-Control": "no-store"})
	if err != nil {
		t.Fatalf("want: Templates.RenderTemplate() returns no error; got: %v", err)
	}

	if rec.Code != http.StatusNotFound {
		t.Errorf("want: Templates.RenderTemplate() writes the status %d; got: %d",
			http.StatusNotFound, rec.Code)
	}
	wantHeader := http.Header{
		"Content-Type":  {"text/html; charset=utf-8"},
		"Cache-Control": {"no-store"},
	}
	if diff := cmp.Diff(wantHeader, rec.Result().Header); diff != "" {
		t.Errorf("Templates.RenderTemplate() headers returned diff (-want,+got):\n%s", diff)
	}
	if diff := cmp.Diff("<p>hi</p>", rec.Body.String()); diff != "" {
		t.Errorf("Templates.RenderTemplate() body returned diff (-want,+got):\n%s", diff)
	}
}

func TestRenderTemplateWritesNothingOnError(t *testing.T) {
	tmpl := loadPage(t, `<p>before</p>{{domain .}}`)
	rec := httptest.NewRecorder()

	err := tmpl.RenderTemplate(rec, "page.html", "/no-host", http.StatusNotFound, nil)
	if err == nil {
		t.Errorf("want: Templates.RenderTemplate() returns an error; got: nil")
	}

	// A recorder has the status 200 until a write.
	if rec.Code != http.StatusOK || len(rec.Header()) != 0 || rec.Body.Len() != 0 {
		t.Errorf("want: Templates.RenderTemplate() writes nothing; got: %d, %v, %q",
			rec.Code, rec.Header(), rec.Body.String())
	}
}

func TestTruncate(t *testing.T) {
	// Each want is the output of this Python, with s the value of the case:
	// jinja2.Environment().from_string("{{ s | truncate(10, True) }}").render(s=s)
	tests := []struct{ name, value, want string }{
		{
			// 15 characters and 30 bytes: the leeway counts characters.
			name:  "at the leeway",
			value: strings.Repeat("é", 15),
			want:  strings.Repeat("é", 15),
		},
		{
			name:  "over the leeway",
			value: strings.Repeat("é", 16),
			want:  strings.Repeat("é", 7) + "...",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			checkPage(t, `{{truncate . 10}}`, tt.value, tt.want)
		})
	}
}
