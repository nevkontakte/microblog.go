// Tests of app/webmentions.py, translated in webmentions.go.

package web_test

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"

	"github.com/nevkontakte/microblog.go/internal/app"
	"github.com/nevkontakte/microblog.go/internal/config"
	"github.com/nevkontakte/microblog.go/internal/database"
	"github.com/nevkontakte/microblog.go/internal/database/testdb"
	"github.com/nevkontakte/microblog.go/internal/httperror"
	"github.com/nevkontakte/microblog.go/internal/microformats"
	"github.com/nevkontakte/microblog.go/internal/testserver"
	"github.com/nevkontakte/microblog.go/internal/web"
)

const (
	baseURL       = "https://me.example"
	notePublicID  = "0123456789abcdef0123456789abcdef"
	noteURL       = baseURL + "/o/" + notePublicID
	missingURL    = baseURL + "/o/missing"
	articleSlug   = "my-article"
	articleURL    = baseURL + "/articles/0123456/" + articleSlug
	mentionPath   = "/mention"
	urlEncodedCT  = "application/x-www-form-urlencoded"
	webmentionURL = baseURL + "/webmentions"
)

// The queries give one text for each row, so that a test compares whole rows.
const (
	webmentionsQuery = `SELECT webmention_type || ' deleted=' || is_deleted || ' object=' ||
		outbox_object_id || ' ' || source || ' -> ' || target FROM webmention ORDER BY id`
	entryNamesQuery = `SELECT json_extract(source_microformats, '$.items[0].properties.name[0]')
		FROM webmention ORDER BY id`
	countsQuery = `SELECT 'webmentions=' || webmentions_count || ' likes=' || likes_count ||
		' shares=' || announces_count || ' replies=' || replies_count FROM outbox`
	notificationsQuery = `SELECT notification_type || ' webmention=' || webmention_id ||
		' object=' || outbox_object_id FROM notifications ORDER BY id`
)

// openInstance sets up an instance at baseURL with an empty database, and a server with
// routes for the source pages. The server also turns on config.Debug, so that no URL
// needs a DNS lookup.
func openInstance(
	t testing.TB, routes map[string]testserver.Response,
) (*testserver.Server, *database.Session) {
	t.Helper()
	oldID, oldBaseURL, oldCfg := config.ID, config.BaseURL, config.Cfg
	t.Cleanup(func() { config.ID, config.BaseURL, config.Cfg = oldID, oldBaseURL, oldCfg })
	config.ID, config.BaseURL, config.Cfg = baseURL, baseURL, &config.Config{Secret: "s3cret"}

	testdb.Open(t)
	s := database.NewSession()
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Errorf("want: Session.Close() returns no error; got: %v", err)
		}
	})
	return testserver.New(t, routes), s
}

// insertAndCommit writes row as a new row.
func insertAndCommit(t testing.TB, s *database.Session, row database.Row) {
	t.Helper()
	ctx := context.Background()
	if err := s.Insert(ctx, row); err != nil {
		t.Fatalf("want: Session.Insert(%s) returns no error; got: %v", row.TableName(), err)
	}
	if err := s.Commit(ctx); err != nil {
		t.Fatalf("want: Session.Commit() of the %s row returns no error; got: %v",
			row.TableName(), err)
	}
}

// localNote returns a new row of the local note noteURL.
func localNote() *app.OutboxObject {
	return &app.OutboxObject{
		PublicID:         notePublicID,
		APTypeColumn:     "Note",
		APIDColumn:       noteURL,
		ObjectData:       app.ObjectData{"id": noteURL, "type": "Note"},
		VisibilityColumn: app.VisibilityPublic,
	}
}

// storedMention returns a row of a Webmention of unknown type from source for target.
func storedMention(source, target string, objectID int64) *app.Webmention {
	webmentionType := app.WebmentionTypeUnknown
	return &app.Webmention{
		Source:         source,
		Target:         target,
		OutboxObjectID: objectID,
		WebmentionType: &webmentionType,
	}
}

// htmlPage returns a response with the HTML body.
func htmlPage(body string) testserver.Response {
	return testserver.Response{
		Header: http.Header{"Content-Type": {"text/html; charset=utf-8"}},
		Body:   body,
	}
}

// plainMention returns a page whose h-entry, named name, only links to target.
func plainMention(name, target string) testserver.Response {
	return htmlPage(`<div class="h-entry"><p class="p-name">` + name + `</p>` +
		`<a href="` + target + `">a link</a></div>`)
}

// authoredMention returns a page whose h-entry has an author with a face, and a link to
// noteURL with the class property, as "u-like-of".
func authoredMention(property string) testserver.Response {
	return htmlPage(`<div class="h-entry">
		<div class="p-author h-card">
			<img class="u-photo" src="/alice.png">
			<a class="p-name u-url" href="/alice">Alice</a>
		</div>
		<a class="` + property + `" href="` + noteURL + `">the note</a>
		<div class="e-content"><p>A fine note</p></div>
		<a class="u-url" href="` + mentionPath + `">permalink</a>
	</div>`)
}

// postForm calls WebmentionEndpoint with a POST of body, inside the session middleware.
func postForm(contentType, body string) (*httptest.ResponseRecorder, error) {
	var err error
	handler := database.SessionMiddleware(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			err = (&web.Server{}).WebmentionEndpoint(w, r)
		}))
	r := httptest.NewRequest(http.MethodPost, webmentionURL, strings.NewReader(body))
	r.Header.Set("Content-Type", contentType)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	return w, err
}

// postMention is postForm with a URL-encoded Webmention of source for target.
func postMention(source, target string) (*httptest.ResponseRecorder, error) {
	form := url.Values{"source": {source}, "target": {target}}
	return postForm(urlEncodedCT, form.Encode())
}

// checkAccepted checks that the endpoint answered 200 with {}.
func checkAccepted(t testing.TB, w *httptest.ResponseRecorder, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("want: WebmentionEndpoint() returns no error; got: %v", err)
	}
	if w.Code != http.StatusOK {
		t.Errorf("want: WebmentionEndpoint() answers the status 200; got: %d", w.Code)
	}
	if diff := cmp.Diff("{}", w.Body.String()); diff != "" {
		t.Errorf("WebmentionEndpoint() body returned diff (-want,+got):\n%s", diff)
	}
}

// checkServerError checks that err is an *httperror.ServerError with status and detail.
func checkServerError(t testing.TB, err error, status int, detail string) {
	t.Helper()
	var serverErr *httperror.ServerError
	if !errors.As(err, &serverErr) {
		t.Fatalf("want: WebmentionEndpoint() returns a *httperror.ServerError; got: %v", err)
	}
	want := &httperror.ServerError{Status: status, Detail: detail}
	if diff := cmp.Diff(want, serverErr); diff != "" {
		t.Errorf("WebmentionEndpoint() error returned diff (-want,+got):\n%s", diff)
	}
}

// checkCommitted compares the first column of the rows of query with want. It reads
// outside a session, so it sees only committed rows.
func checkCommitted(t testing.TB, query string, want ...string) {
	t.Helper()
	rows, err := database.DB.QueryContext(context.Background(), query)
	if err != nil {
		t.Fatalf("want: DB.QueryContext(%q) returns no error; got: %v", query, err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var value sql.NullString
		if err := rows.Scan(&value); err != nil {
			t.Fatalf("want: Rows.Scan() of %q returns no error; got: %v", query, err)
		}
		if !value.Valid {
			value.String = "NULL"
		}
		got = append(got, value.String)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("want: Rows.Err() of %q returns nil; got: %v", query, err)
	}
	if diff := cmp.Diff(want, got, cmpopts.EquateEmpty()); diff != "" {
		t.Errorf("committed(%q) returned diff (-want,+got):\n%s", query, diff)
	}
}

func TestIsSourceContainingTarget(t *testing.T) {
	tests := []struct {
		name   string
		source string
		target string
		want   bool
	}{
		{
			"link to the target after another link",
			`<a href="https://other.example/">other</a><a href="` + noteURL + `">note</a>`,
			noteURL,
			true,
		},
		{"no link to the target", `<a href="https://other.example/">other</a>`, noteURL, false},
		{"a without href", `<a name="top">` + noteURL + `</a>`, noteURL, false},
		{
			"link that CheckURL refuses",
			`<a href="mailto:me@me.example">mail</a>`,
			"mailto:me@me.example",
			false,
		},
		// html5lib parses the content of <noscript> as elements, unlike the default of
		// x/net/html.
		{"link in noscript", `<noscript><a href="` + noteURL + `">n</a></noscript>`, noteURL, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			testserver.New(t, nil) // Turns on config.Debug, so that no URL needs a DNS lookup.
			got, err := web.IsSourceContainingTarget(context.Background(), tt.source, tt.target)
			if err != nil {
				t.Fatalf("want: IsSourceContainingTarget(%q, %q) returns no error; got: %v",
					tt.source, tt.target, err)
			}
			if got != tt.want {
				t.Errorf("want: IsSourceContainingTarget(%q, %q) returns %v; got: %v",
					tt.source, tt.target, tt.want, got)
			}
		})
	}
}

func TestWebmentionEndpointRefusesInvalidPayload(t *testing.T) {
	tests := []struct {
		name string
		form url.Values
	}{
		{"missing target", url.Values{"source": {"https://other.example/post"}}},
		{"source equal to target", url.Values{"source": {noteURL}, "target": {noteURL}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			openInstance(t, nil)
			_, err := postForm(urlEncodedCT, tt.form.Encode())
			checkServerError(t, err, http.StatusBadRequest, "Invalid payload")
			checkCommitted(t, webmentionsQuery)
		})
	}
}

func TestWebmentionEndpointInvalidTargetDeletesWebmention(t *testing.T) {
	server, s := openInstance(t, nil)
	note := localNote()
	insertAndCommit(t, s, note)
	source := server.URL(mentionPath)
	insertAndCommit(t, s, storedMention(source, missingURL, note.ID))

	_, err := postMention(source, missingURL)

	checkServerError(t, err, http.StatusBadRequest, "Invalid target")
	checkCommitted(t, webmentionsQuery,
		"UNKNOWN deleted=1 object=1 "+source+" -> "+missingURL)
}

func TestWebmentionEndpointTargetNotFoundInSource(t *testing.T) {
	routes := map[string]testserver.Response{
		mentionPath: plainMention("No link", "https://other.example/"),
	}

	t.Run("new source", func(t *testing.T) {
		server, s := openInstance(t, routes)
		insertAndCommit(t, s, localNote())

		_, err := postMention(server.URL(mentionPath), noteURL)

		checkServerError(t, err, http.StatusBadRequest, "target not found in source")
		checkCommitted(t, webmentionsQuery)
		checkCommitted(t, notificationsQuery)
	})

	t.Run("stored Webmention is deleted", func(t *testing.T) {
		server, s := openInstance(t, routes)
		note := localNote()
		note.WebmentionsCount = 1
		insertAndCommit(t, s, note)
		source := server.URL(mentionPath)
		insertAndCommit(t, s, storedMention(source, noteURL, note.ID))

		_, err := postMention(source, noteURL)

		checkServerError(t, err, http.StatusBadRequest, "target not found in source")
		checkCommitted(t, webmentionsQuery,
			"UNKNOWN deleted=1 object=1 "+source+" -> "+noteURL)
		checkCommitted(t, countsQuery, "webmentions=0 likes=0 shares=0 replies=0")
		checkCommitted(t, notificationsQuery, "DELETED_WEBMENTION webmention=1 object=1")
	})
}

func TestWebmentionEndpointNewWebmention(t *testing.T) {
	server, s := openInstance(t, map[string]testserver.Response{
		mentionPath: plainMention("A mention", noteURL),
	})
	insertAndCommit(t, s, localNote())
	source := server.URL(mentionPath)

	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	for _, field := range []struct{ name, value string }{{"source", source}, {"target", noteURL}} {
		if err := form.WriteField(field.name, field.value); err != nil {
			t.Fatalf("want: Writer.WriteField(%q) returns no error; got: %v", field.name, err)
		}
	}
	if err := form.Close(); err != nil {
		t.Fatalf("want: Writer.Close() of the form returns no error; got: %v", err)
	}
	w, err := postForm(form.FormDataContentType(), body.String())

	checkAccepted(t, w, err)
	checkCommitted(t, webmentionsQuery, "UNKNOWN deleted=0 object=1 "+source+" -> "+noteURL)
	checkCommitted(t, entryNamesQuery, "A mention")
	checkCommitted(t, countsQuery, "webmentions=1 likes=0 shares=0 replies=0")
	checkCommitted(t, notificationsQuery, "NEW_WEBMENTION webmention=1 object=1")
}

func TestWebmentionEndpointUpdatesDeletedWebmention(t *testing.T) {
	server, s := openInstance(t, map[string]testserver.Response{
		mentionPath: plainMention("Edited mention", noteURL),
	})
	note := localNote()
	insertAndCommit(t, s, note)
	source := server.URL(mentionPath)
	stored := storedMention(source, noteURL, note.ID)
	stored.IsDeleted = true
	insertAndCommit(t, s, stored)

	w, err := postMention(source, noteURL)

	checkAccepted(t, w, err)
	checkCommitted(t, webmentionsQuery, "UNKNOWN deleted=0 object=1 "+source+" -> "+noteURL)
	checkCommitted(t, entryNamesQuery, "Edited mention")
	checkCommitted(t, countsQuery, "webmentions=1 likes=0 shares=0 replies=0")
	checkCommitted(t, notificationsQuery, "UPDATED_WEBMENTION webmention=1 object=1")
}

func TestWebmentionEndpointTypedWebmention(t *testing.T) {
	tests := []struct {
		name       string
		property   string
		wantType   string
		wantCounts string
	}{
		{"like", "u-like-of", "LIKE", "webmentions=0 likes=1 shares=0 replies=0"},
		{"repost", "u-repost-of", "REPOST", "webmentions=0 likes=0 shares=1 replies=0"},
		{"reply", "u-in-reply-to", "REPLY", "webmentions=0 likes=0 shares=0 replies=1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server, s := openInstance(t, map[string]testserver.Response{
				mentionPath: authoredMention(tt.property),
			})
			insertAndCommit(t, s, localNote())
			source := server.URL(mentionPath)

			w, err := postMention(source, noteURL)

			checkAccepted(t, w, err)
			checkCommitted(t, webmentionsQuery,
				tt.wantType+" deleted=0 object=1 "+source+" -> "+noteURL)
			checkCommitted(t, countsQuery, tt.wantCounts)
		})
	}
}

func TestWebmentionEndpointArticleBySlugAndShortID(t *testing.T) {
	server, s := openInstance(t, map[string]testserver.Response{
		mentionPath: plainMention("About the article", articleURL),
	})
	article := localNote()
	slug := articleSlug
	article.Slug = &slug
	article.APTypeColumn = "Article"
	article.ObjectData = app.ObjectData{"id": noteURL, "type": "Article"}
	insertAndCommit(t, s, article)
	source := server.URL(mentionPath)

	w, err := postMention(source, articleURL)

	checkAccepted(t, w, err)
	checkCommitted(t, webmentionsQuery,
		"UNKNOWN deleted=0 object=1 "+source+" -> "+articleURL)
}

func TestWebmentionEndpointSourceFetchFails(t *testing.T) {
	t.Run("server error", func(t *testing.T) {
		server, s := openInstance(t, map[string]testserver.Response{
			mentionPath: {Status: http.StatusInternalServerError},
		})
		insertAndCommit(t, s, localNote())
		source := server.URL(mentionPath)

		_, err := postMention(source, noteURL)

		checkServerError(t, err, http.StatusInternalServerError, "Fetch to process "+source)
		checkCommitted(t, webmentionsQuery)
	})

	// A defect of the original, which webmentions.go marks: the stored Webmention of a source
	// that is gone stays.
	t.Run("gone", func(t *testing.T) {
		server, s := openInstance(t, map[string]testserver.Response{
			mentionPath: {Status: http.StatusGone},
		})
		note := localNote()
		insertAndCommit(t, s, note)
		source := server.URL(mentionPath)
		insertAndCommit(t, s, storedMention(source, noteURL, note.ID))

		_, err := postMention(source, noteURL)

		var notFoundOrGone *microformats.URLNotFoundOrGoneError
		if !errors.As(err, &notFoundOrGone) {
			t.Fatalf("want: WebmentionEndpoint() returns a *microformats.URLNotFoundOrGoneError; "+
				"got: %v", err)
		}
		var serverErr *httperror.ServerError
		if errors.As(err, &serverErr) {
			t.Errorf("want: WebmentionEndpoint() returns no *httperror.ServerError; got: %v",
				serverErr)
		}
		checkCommitted(t, webmentionsQuery,
			"UNKNOWN deleted=0 object=1 "+source+" -> "+noteURL)
	})
}

// config.Debug is off, so urlcheck.CheckURL resolves each host. RFC 6761 reserves the
// domain .invalid, so its lookup fails. The target is an IP address, which needs no lookup.
func TestIsSourceContainingTargetSkipsUnresolvedLink(t *testing.T) {
	const target = "https://8.8.8.8/note"
	source := `<a href="https://unresolved.invalid/">dead</a><a href="` + target + `">note</a>`

	got, err := web.IsSourceContainingTarget(context.Background(), source, target)
	if err != nil {
		t.Fatalf("want: IsSourceContainingTarget(%q, %q) returns no error; got: %v",
			source, target, err)
	}
	if !got {
		t.Errorf("want: IsSourceContainingTarget(%q, %q) returns true; got: false", source, target)
	}
}
