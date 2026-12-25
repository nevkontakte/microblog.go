// Tests of app/source.py, translated in source.go. The expected HTML and tags come from
// runs of the original, unless a comment says that the port differs.

package app

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/nevkontakte/microblog.go/internal/database/testdb"
	"github.com/nevkontakte/microblog.go/internal/emoji"
	"github.com/nevkontakte/microblog.go/internal/markdown"
	"github.com/nevkontakte/microblog.go/internal/testserver"
)

// The HTML of the links to the remote actor and to a hashtag "tag".
const (
	remoteActorLink = `<span class="h-card"><a href="https://remote.test/@alice" ` +
		`class="u-url mention">@alice@remote.test</a></span>`
	hashtagLink = `<a href="` + mediaBaseURL + `/t/tag" class="mention hashtag" rel="tag">` +
		`#<span>tag</span></a>`
)

// autoLink returns the HTML of the link of a URL.
func autoLink(target string) string {
	return `<a href="` + target + `" rel="noopener">` + target + `</a>`
}

// The URLs of a text, with the mentions and the hashtags that compete with them. No
// mention has an actor here. ADR 0063 lists the differences from the original.
func TestCustomRendererURLs(t *testing.T) {
	setMediaConfig(t)
	longHost := "http://" + strings.Repeat("a", 257) + ".com"
	tests := []struct{ name, in, want string }{
		{
			"query and fragment", "http://www.example.com/a?b=1&c=2#d",
			"<p>" + autoLink("http://www.example.com/a?b=1&amp;c=2#d") + "</p>\n",
		},
		{"www is the domain", "https://www.com", "<p>" + autoLink("https://www.com") + "</p>\n"},
		{"no dot", "http://localhost", "<p>http://localhost</p>\n"},
		{"colon without http", "ftp://a.test note: x", "<p>ftp://a.test note: x</p>\n"},
		{"domain over 256 characters", longHost, "<p>" + longHost + "</p>\n"},
		{
			// The original finds no URL.
			"non-ASCII letter after the TLD", "https://ex.comé",
			"<p>" + autoLink("https://ex.com") + "é</p>\n",
		},
		{
			"shorter domain before a non-ASCII letter", "http://a.b.comé",
			"<p>" + autoLink("http://a.b.com") + "é</p>\n",
		},
		{
			"TLD ends with a parenthesis before a letter", "https://ex.com(é",
			"<p>" + autoLink("https://ex.com(") + "é</p>\n",
		},
		{"TLD is a parenthesis at the end", "https://ex.(", "<p>https://ex.(</p>\n"},
		{
			"TLD is parentheses before a letter", "https://ex.()x",
			"<p>" + autoLink("https://ex.()x") + "</p>\n",
		},
		{
			"hashtag holds the scheme", "#https://a.com",
			`<p><a href="` + mediaBaseURL + `/t/https" class="mention hashtag" rel="tag">` +
				"#<span>https</span></a>://a.com</p>\n",
		},
		{
			// The original gives "http://a.com/" and the hashtag "#é".
			"hashtag ends after the URL", "http://a.com/#é",
			"<p>" + autoLink("http://a.com/#") + "é</p>\n",
		},
		{
			// The original gives the text "http://a.com/@bob@dé.test".
			"mention ends after the URL", "http://a.com/@bob@dé.test",
			"<p>" + autoLink("http://a.com/@bob@d") + "é.test</p>\n",
		},
		{
			// The original gives "<em>see http://a.com/x</em>", without a link.
			"emphasis ends in the URL", "_see http://a.com/x_",
			"<p><em>see " + autoLink("http://a.com/x") + "</em></p>\n",
		},
		{
			// The original gives "<del>old http://a.com/y</del>", without a link.
			"strikethrough ends in the URL", "~~old http://a.com/y~~",
			"<p><del>old " + autoLink("http://a.com/y") + "</del></p>\n",
		},
		{
			// The original links "http://a.com/_x_".
			"emphasis inside the URL", "http://a.com/_x_",
			"<p>" + autoLink("http://a.com/_x") + "_</p>\n",
		},
		{
			"open emphasis that the URL does not close", "_a http://a.com/b_c",
			"<p>_a " + autoLink("http://a.com/b_c") + "</p>\n",
		},
		{
			// The original gives "http://a.com/<em>foo bar</em>".
			"emphasis starts in the URL", "http://a.com/_foo bar_",
			"<p>" + autoLink("http://a.com/_foo") + " bar_</p>\n",
		},
		{
			// The original gives href="foo@bar.test", without "mailto:" (ADR 0065).
			"autolinks in angle brackets", "<http://a.com/q> <foo@bar.test>",
			"<p>" + autoLink("http://a.com/q") + ` <a href="mailto:foo@bar.test" rel="noopener">` +
				"foo@bar.test</a></p>\n",
		},
		{
			// The original gives the alternative text "see http://a.com".
			"autolink in the alternative text", "![see <http://a.com>](x.png)",
			`<p><img src="x.png" alt="see " /></p>` + "\n",
		},
		{
			// The original puts a link for each token in the link.
			"tokens in the text of a link", "[see http://a.com #tag @a@b.test](http://c.com)",
			`<p><a href="http://c.com">see http://a.com #tag @a@b.test</a></p>` + "\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got bytes.Buffer
			converter := markdown.New(NewCustomRenderer(nil, true, true))
			if err := converter.Convert([]byte(tt.in), &got); err != nil {
				t.Fatalf("want: Convert(%q) with a CustomRenderer returns no error; got: %v",
					tt.in, err)
			}
			if diff := cmp.Diff(tt.want, got.String()); diff != "" {
				t.Errorf("Convert(%q) with a CustomRenderer returned diff (-want,+got):\n%s",
					tt.in, diff)
			}
		})
	}
}

func TestHashtagify(t *testing.T) {
	setMediaConfig(t)
	const blob = ":blob:"
	blobEmoji := map[string]any{"type": "Emoji", "name": blob}
	emoji.EmojisByName[blob] = blobEmoji
	t.Cleanup(func() { delete(emoji.EmojisByName, blob) })

	link := func(path, name string) string {
		return `<a href="` + mediaBaseURL + "/t/" + path + `" class="mention hashtag" rel="tag">` +
			"#<span>" + name + "</span></a>"
	}
	hashtag := func(lower string) RawObject {
		return RawObject{"href": mediaBaseURL + "/t/" + lower, "name": "#" + lower, "type": "Hashtag"}
	}
	tests := []struct {
		name, in, want string
		wantTags       []RawObject
	}{
		{
			"non-ASCII letters", "#Café #ΣΑΣ #İ",
			"<p>" + link("café", "Café") + " " + link("σας", "ΣΑΣ") + " " +
				link("i\u0307", "İ") + "</p>\n",
			[]RawObject{hashtag("café"), hashtag("σας"), hashtag("i\u0307")},
		},
		{
			// The original keeps the duplicate tag "#b" (ADR 0068).
			"order and duplicates", "#b#a # #B `#code`",
			"<p>" + link("b", "b") + link("a", "a") + " # " + link("b", "B") +
				" <code>#code</code></p>\n",
			[]RawObject{hashtag("b"), hashtag("a")},
		},
		{
			"next to a URL", "https://a.com/#frag #tag",
			"<p>" + autoLink("https://a.com/#frag") + " " + hashtagLink + "</p>\n",
			[]RawObject{hashtag("tag")},
		},
		{
			// The original gives a backslash and the hashtag.
			"after a backslash", `\#tag \a`,
			`<p>#tag \a</p>` + "\n",
			[]RawObject{},
		},
		{
			// The original fails (AttributeError).
			"in the alternative text", "![#tag](x.png)",
			`<p><img src="x.png" alt="#tag" /></p>` + "\n",
			[]RawObject{},
		},
		{
			"custom emoji after the hashtags", ":blob: #tag :blob: :unknown: @a@b.test",
			"<p>:blob: " + hashtagLink + " :blob: :unknown: @a@b.test</p>\n",
			[]RawObject{hashtag("tag"), blobEmoji},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, gotTags := Hashtagify(tt.in)
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("Hashtagify(%q) returned HTML with diff (-want,+got):\n%s", tt.in, diff)
			}
			if diff := cmp.Diff(tt.wantTags, gotTags); diff != "" {
				t.Errorf("Hashtagify(%q) returned tags with diff (-want,+got):\n%s", tt.in, diff)
			}
		})
	}
}

func TestHashtagifyCodeBlocks(t *testing.T) {
	tests := []struct{ name, in, want string }{
		{
			// The original does not escape the code (ADR 0064).
			"known language", "```python\nif a < b:\n    pass\n```",
			`<pre><code data-microblogpub-lexer="python">` + "\nif a &lt; b:\n    pass\n\n</code></pre>\n",
		},
		{"unknown language", "```nope\nx\n```", "<pre><code>\nx\n\n</code></pre>\n"},
		{
			"escaped language and no final newline", "```c\\+\\+\nx",
			`<pre><code data-microblogpub-lexer="cpp">` + "\nx\n\n</code></pre>\n",
		},
		{"indented", "    #tag", "<pre><code>\n#tag\n\n</code></pre>\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, _ := Hashtagify(tt.in)
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("Hashtagify(%q) returned diff (-want,+got):\n%s", tt.in, diff)
			}
		})
	}
}

// actorIDs returns the ap_id of each actor.
func actorIDs(actors []*Actor) []string {
	ids := []string{}
	for _, actor := range actors {
		ids = append(ids, actor.APID())
	}
	return ids
}

// Saved actors need no request. The second "@alice@remote.test", with a dot, is another
// match of the pattern. The tags follow the text, and the actors are sorted by ID; the
// original keeps the order of the first mention (ADR 0067).
func TestMarkdownifySavedActors(t *testing.T) {
	testdb.Open(t)
	proxy := testserver.NewProxy(t, nil)
	s := newTestSession(t)
	const bobID = "https://remote.test/users/bob"
	const bobHandle = "@bob@remote.test"
	alice := savedActor(t, remoteActorObject(nil), 0)
	bob := savedActor(t, remoteActorObject(RawObject{
		"id": bobID, "url": `https://remote.test/bob?a=1&b="2"`,
	}), 0)
	handle := bobHandle
	bob.HandleColumn = &handle
	insertAndCommit(t, s, alice)
	insertAndCommit(t, s, bob)
	const in = "@bob@remote.test @alice@remote.test @alice@remote.test."
	// The port escapes the URL of the actor, and the original does not (ADR 0041).
	bobLink := `<span class="h-card"><a href="https://remote.test/bob?a=1&amp;b=&quot;2&quot;" ` +
		`class="u-url mention">@bob@remote.test</a></span>`
	want := "<p>" + bobLink + " " + remoteActorLink + " " + remoteActorLink + ".</p>\n"
	wantTags := []RawObject{
		{"type": "Mention", "href": bobID, "name": bobHandle},
		{"type": "Mention", "href": remoteActorID, "name": remoteActorHandle},
	}

	got, gotTags, gotActors, err := Markdownify(context.Background(), s, in, true, true)
	if err != nil {
		t.Fatalf("want: Markdownify(%q) returns no error; got: %v", in, err)
	}

	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Markdownify(%q) returned HTML with diff (-want,+got):\n%s", in, diff)
	}
	if diff := cmp.Diff(wantTags, gotTags); diff != "" {
		t.Errorf("Markdownify(%q) returned tags with diff (-want,+got):\n%s", in, diff)
	}
	if diff := cmp.Diff([]string{remoteActorID, bobID}, actorIDs(gotActors)); diff != "" {
		t.Errorf("Markdownify(%q) returned actors with diff (-want,+got):\n%s", in, diff)
	}
	if diff := cmp.Diff([]string(nil), proxy.Requests()); diff != "" {
		t.Errorf("Markdownify(%q) sent requests with diff (-want,+got):\n%s", in, diff)
	}
}

// An actor that is not saved is found with WebFinger, fetched and saved. A mention whose
// actor the server cannot get stays text.
func TestMarkdownifyFetchesActors(t *testing.T) {
	setHTTPSig(t)
	setLocalActor(t)
	testdb.Open(t)
	routes := remoteActorRoutes(t, fetchableActorObject(nil))
	routes[webfingerRoute] = testserver.Response{Body: `{"subject": "acct:alice@remote.test",` +
		`"links": [{"rel": "self", "type": "application/activity+json", ` +
		`"href": "` + remoteActorHTTPID + `"}]}`}
	routes["broken.test/.well-known/webfinger"] = testserver.Response{
		Status: http.StatusInternalServerError,
	}
	testserver.NewProxy(t, routes)
	s := newTestSession(t)
	// The original loses the final dot of an unknown mention (ADR 0066).
	const in = "@carol@broken.test @dan@unknown.test. @alice@remote.test"
	want := "<p>@carol@broken.test @dan@unknown.test. " + remoteActorLink + "</p>\n"
	wantTags := []RawObject{
		{"type": "Mention", "href": remoteActorHTTPID, "name": remoteActorHandle},
	}

	got, gotTags, gotActors, err := Markdownify(context.Background(), s, in, true, true)
	if err != nil {
		t.Fatalf("want: Markdownify(%q) returns no error; got: %v", in, err)
	}

	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Markdownify(%q) returned HTML with diff (-want,+got):\n%s", in, diff)
	}
	if diff := cmp.Diff(wantTags, gotTags); diff != "" {
		t.Errorf("Markdownify(%q) returned tags with diff (-want,+got):\n%s", in, diff)
	}
	if diff := cmp.Diff([]string{remoteActorHTTPID}, actorIDs(gotActors)); diff != "" {
		t.Errorf("Markdownify(%q) returned actors with diff (-want,+got):\n%s", in, diff)
	}
	if diff := cmp.Diff([]string{remoteActorHTTPID}, storedActorIDs(t, s)); diff != "" {
		t.Errorf("Markdownify(%q) saved actors with diff (-want,+got):\n%s", in, diff)
	}
}

func TestMarkdownifyWithoutMentionsAndHashtags(t *testing.T) {
	proxy := testserver.NewProxy(t, nil)
	const in = "@alice@remote.test #tag http://a.com"
	want := "<p>@alice@remote.test #tag " + autoLink("http://a.com") + "</p>\n"

	// Without mentions, Markdownify does not use the session.
	got, gotTags, gotActors, err := Markdownify(context.Background(), nil, in, false, false)
	if err != nil {
		t.Fatalf("want: Markdownify(%q) returns no error; got: %v", in, err)
	}

	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Markdownify(%q) returned HTML with diff (-want,+got):\n%s", in, diff)
	}
	if len(gotTags) != 0 || len(gotActors) != 0 {
		t.Errorf("want: Markdownify(%q) returns no tags and no actors; got: %v, %v",
			in, gotTags, actorIDs(gotActors))
	}
	if diff := cmp.Diff([]string(nil), proxy.Requests()); diff != "" {
		t.Errorf("Markdownify(%q) sent requests with diff (-want,+got):\n%s", in, diff)
	}
}

func TestMarkdownifyErrors(t *testing.T) {
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	tests := []struct {
		name string
		ctx  context.Context
		in   string
		// wantIs is the error that the result wraps, or nil for any error.
		wantIs error
	}{
		{"actor without a URL", context.Background(), remoteActorHandle, nil},
		{"context is done", canceled, remoteActorHandle, context.Canceled},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			testdb.Open(t)
			s := newTestSession(t)
			actor := savedActor(t, remoteActorObject(RawObject{"url": nil}), 0)
			delete(actor.ActorObject, "id")
			insertAndCommit(t, s, actor)

			_, _, _, err := Markdownify(tt.ctx, s, tt.in, true, true)

			if err == nil {
				t.Fatalf("want: Markdownify(%q) returns an error; got: nil", tt.in)
			}
			if tt.wantIs != nil && !errors.Is(err, tt.wantIs) {
				t.Errorf("want: Markdownify(%q) returns %v; got: %v", tt.in, tt.wantIs, err)
			}
		})
	}
}

func TestDedupTags(t *testing.T) {
	tags := []RawObject{
		{"type": "Hashtag", "name": "#b", "href": "first"},
		{"type": "Hashtag", "name": "#a"},
		{"type": "Mention", "name": "#b"},
		{"type": "Hashtag", "name": "#b", "href": "second"},
	}
	want := []RawObject{tags[0], tags[1], tags[2]}

	got := DedupTags(tags)

	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("DedupTags(%v) returned diff (-want,+got):\n%s", tags, diff)
	}
}
