// Translated from app/source.py.

package app

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/renderer/html"
	gmtext "github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"

	"github.com/nevkontakte/microblog.go/internal/config"
	"github.com/nevkontakte/microblog.go/internal/database"
	"github.com/nevkontakte/microblog.go/internal/emoji"
	"github.com/nevkontakte/microblog.go/internal/highlight"
	"github.com/nevkontakte/microblog.go/internal/markdown"
	"github.com/nevkontakte/microblog.go/internal/text"
	"github.com/nevkontakte/microblog.go/internal/webfinger"
)

// urlRegex, hashtagRegex and mentionRegex are _URL_REGEX, _HASHTAG_REGEX and
// _MENTION_REGEX of the original. Python's \w is [\p{L}\p{N}_] and its \d is \p{Nd}.
// The \b of urlRegex is ASCII in Go and Unicode in Python (ADR 0063).
var (
	urlRegex = regexp.MustCompile(
		`^https?://(?:www\.)?[-a-zA-Z0-9@:%._+~#=]{1,256}\.[a-zA-Z0-9()]{1,6}\b` +
			`[-a-zA-Z0-9()@:%_+.~#?&/=]*`)
	hashtagRegex = regexp.MustCompile(`#[\p{Nd}\p{L}\p{N}_]+`)
	mentionRegex = regexp.MustCompile(
		`@[\p{Nd}\p{L}\p{N}_.+-]+@[\p{Nd}\p{L}\p{N}_-]+\.[\p{Nd}\p{L}\p{N}_\-.]+`)

	// neverRegex matches no text. It turns off the "www." and email links of goldmark's
	// Linkify, which the original does not have.
	neverRegex = regexp.MustCompile(`\A\z.`)
)

// Mention is the node of a mention, "@user@host", in a text.
type Mention struct {
	ast.BaseInline
	// Target is the mention, "@user@host".
	Target string
}

// KindMention is the kind of Mention.
var KindMention = ast.NewNodeKind("Mention")

// Kind implements ast.Node.
func (n *Mention) Kind() ast.NodeKind {
	return KindMention
}

// Dump implements ast.Node.
func (n *Mention) Dump(source []byte, level int) {
	ast.DumpHelper(n, source, level, map[string]string{"Target": n.Target}, nil)
}

// Hashtag is the node of a hashtag in a text.
type Hashtag struct {
	ast.BaseInline
	// Target is the hashtag, with its "#".
	Target string
}

// KindHashtag is the kind of Hashtag.
var KindHashtag = ast.NewNodeKind("Hashtag")

// Kind implements ast.Node.
func (n *Hashtag) Kind() ast.NodeKind {
	return KindHashtag
}

// Dump implements ast.Node.
func (n *Hashtag) Dump(source []byte, level int) {
	ast.DumpHelper(n, source, level, map[string]string{"Target": n.Target}, nil)
}

// tokenParser finds the mentions or the hashtags of a text.
type tokenParser struct {
	// mark is the first byte of the token.
	mark byte
	// pattern is the pattern of the token. It matches at the start of the text only.
	pattern *regexp.Regexp
	// newNode makes the node of a token.
	newNode func(target string) ast.Node
	// trimDot tells if a final dot of a match is text after the token. The pattern of a
	// mention takes the dot at the end of a sentence, as in "Hello @alice@example.com."
	// (ADR 0066).
	trimDot bool
}

// Trigger implements parser.InlineParser.
func (p tokenParser) Trigger() []byte {
	return []byte{p.mark}
}

// Parse implements parser.InlineParser.
func (p tokenParser) Parse(_ ast.Node, block gmtext.Reader, pc parser.Context) ast.Node {
	// As goldmark's Linkify, find no token in the text of a link or of an image (ADR 0063).
	if pc.IsInLinkLabel() {
		return nil
	}
	line, _ := block.PeekLine()
	loc := p.pattern.FindIndex(line)
	if loc == nil || loc[0] != 0 {
		return nil
	}
	end := loc[1]
	if p.trimDot && line[end-1] == '.' {
		end--
	}
	block.Advance(end)
	return p.newNode(string(line[:end]))
}

// CustomRenderer adds the URLs, the mentions, the hashtags and the code blocks of
// microblog.pub to a goldmark converter. It collects the tags of the text that it
// renders, so it renders one text only.
type CustomRenderer struct {
	// tags are the Mention and Hashtag tags of the rendered text, in the order of the text.
	tags []RawObject
	// mentionedActors are the actors of the mentions, by mention ("@user@host").
	mentionedActors  map[string]*Actor
	enableMentionify bool
	enableHashtagify bool
}

// NewCustomRenderer returns a renderer. mentionedActors holds the actors of the mentions,
// by mention, and can be nil. enableMentionify and enableHashtagify tell if the renderer
// reads mentions and hashtags.
func NewCustomRenderer(
	mentionedActors map[string]*Actor, enableMentionify bool, enableHashtagify bool,
) *CustomRenderer {
	return &CustomRenderer{
		tags:             []RawObject{},
		mentionedActors:  mentionedActors,
		enableMentionify: enableMentionify,
		enableHashtagify: enableHashtagify,
	}
}

// Extend implements goldmark.Extender.
func (r *CustomRenderer) Extend(m goldmark.Markdown) {
	extension.NewLinkify(
		extension.WithLinkifyAllowedProtocols([]string{"http:", "https:"}),
		extension.WithLinkifyURLRegexp(urlRegex),
		extension.WithLinkifyWWWRegexp(neverRegex),
		extension.WithLinkifyEmailRegexp(neverRegex),
	).Extend(m)

	var parsers []util.PrioritizedValue
	if r.enableMentionify {
		parsers = append(parsers, util.Prioritized(tokenParser{
			mark:    '@',
			pattern: mentionRegex,
			newNode: func(target string) ast.Node { return &Mention{Target: target} },
			trimDot: true,
		}, 150))
	}
	if r.enableHashtagify {
		parsers = append(parsers, util.Prioritized(tokenParser{
			mark:    '#',
			pattern: hashtagRegex,
			newNode: func(target string) ast.Node { return &Hashtag{Target: target} },
		}, 150))
	}
	m.Parser().AddOptions(
		parser.WithInlineParsers(parsers...),
		parser.WithASTTransformers(util.Prioritized(noopenerTransformer{}, 100)),
	)
	// A lower number than that of goldmark's HTML renderer (1000) replaces its functions.
	m.Renderer().AddOptions(renderer.WithNodeRenderers(util.Prioritized(r, 100)))
}

// noopenerTransformer gives each autolink the attribute rel="noopener", as the original
// does. goldmark's renderer writes the attributes of an autolink (ADR 0065).
type noopenerTransformer struct{}

// Transform implements parser.ASTTransformer.
func (noopenerTransformer) Transform(doc *ast.Document, _ gmtext.Reader, _ parser.Context) {
	// The walker returns no error.
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering && n.Kind() == ast.KindAutoLink {
			n.SetAttributeString("rel", []byte("noopener"))
		}
		return ast.WalkContinue, nil
	})
}

// RegisterFuncs implements renderer.NodeRenderer.
//
// The render functions do not check the errors of their writes: w keeps the first error,
// and Convert returns it when it flushes w.
func (r *CustomRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(KindMention, r.RenderMention)
	reg.Register(KindHashtag, r.RenderHashtag)
	reg.Register(ast.KindFencedCodeBlock, r.RenderBlockCode)
	reg.Register(ast.KindCodeBlock, r.RenderBlockCode)
}

// RenderMention writes the link to the actor of a mention, node, which is a *Mention, and
// adds its Mention tag. A mention without an actor stays text. It writes when entering is
// true. It returns an error when the actor has no usable URL.
func (r *CustomRenderer) RenderMention(
	w util.BufWriter, _ []byte, node ast.Node, entering bool,
) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	mention := node.(*Mention).Target
	actor, ok := r.mentionedActors[mention]
	if !ok {
		_, _ = w.Write(util.EscapeHTML([]byte(mention)))
		return ast.WalkContinue, nil
	}

	r.tags = append(r.tags, RawObject{"type": "Mention", "href": actor.APID(), "name": mention})

	actorURL, err := actor.URL()
	if err != nil {
		return ast.WalkStop, fmt.Errorf("get the URL of the mentioned actor %s: %w", mention, err)
	}
	// The original does not escape the URL and the handle, which come from a remote
	// server. The port escapes them (ADR 0041).
	_, _ = fmt.Fprintf(w,
		`<span class="h-card"><a href="%s" class="u-url mention">%s</a></span>`,
		util.EscapeHTML([]byte(actorURL)), util.EscapeHTML([]byte(actor.Handle())))
	return ast.WalkContinue, nil
}

// RenderHashtag writes the link of a hashtag, node, which is a *Hashtag, and adds its
// Hashtag tag. It writes when entering is true. It returns no error.
func (r *CustomRenderer) RenderHashtag(
	w util.BufWriter, _ []byte, node ast.Node, entering bool,
) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	target := node.(*Hashtag).Target
	tag := target[1:]
	href := config.BaseURL + "/t/" + text.PyLower(tag)
	_, _ = fmt.Fprintf(w, `<a href="%s" class="mention hashtag" rel="tag">#<span>%s</span></a>`,
		util.EscapeHTML([]byte(href)), util.EscapeHTML([]byte(tag)))
	r.tags = append(r.tags, RawObject{
		"href": href,
		"name": text.PyLower(target),
		"type": "Hashtag",
	})
	return ast.WalkContinue, nil
}

// RenderBlockCode writes a fenced or indented code block of source, with the name of its
// Pygments lexer when the language has one. It writes when entering is true. It returns no
// error.
func (r *CustomRenderer) RenderBlockCode(
	w util.BufWriter, source []byte, node ast.Node, entering bool,
) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	var language []byte
	if fence, ok := node.(*ast.FencedCodeBlock); ok {
		language = util.UnescapePunctuations(fence.Language(source))
		language = util.ResolveEntityNames(util.ResolveNumericReferences(language))
	}
	lexerAttr := ""
	if alias, ok := highlight.LexerAlias(string(language)); ok {
		lexerAttr = ` data-microblogpub-lexer="` + string(util.EscapeHTML([]byte(alias))) + `"`
	}

	code := node.Lines().Value(source)
	// mistletoe adds a newline to the last line of a text that has none.
	if len(code) > 0 && code[len(code)-1] != '\n' {
		code = append(code, '\n')
	}
	// The original does not escape the code, so the browser reads HTML in it. The port
	// escapes it as goldmark does, so the reader sees the code as text (ADR 0064).
	// The last newline is the one that mistletoe puts after each block.
	_, _ = fmt.Fprintf(w, "<pre><code%s>\n", lexerAttr)
	html.DefaultWriter.RawWrite(w, code)
	_, _ = w.WriteString("\n</code></pre>\n")
	return ast.WalkContinue, nil
}

// prefetchMentionedActors finds the actors of the mentions in content. It fetches and
// saves an actor that is not saved. It does not commit.
//
// It returns the actors by mention. It logs and skips a mention whose actor it cannot get.
// It returns an error only when ctx is done.
func prefetchMentionedActors(
	ctx context.Context, dbSession *database.Session, content string,
) (map[string]*Actor, error) {
	actors := map[string]*Actor{}

	for _, mention := range mentionRegex.FindAllString(content, -1) {
		if _, ok := actors[mention]; ok {
			continue
		}

		// XXX: the regex catches stuff like `@toto@example.com.`
		if strings.HasSuffix(mention, ".") {
			mention = mention[:len(mention)-1]
		}

		actor, err := prefetchActor(ctx, dbSession, mention)
		if err != nil {
			if ctx.Err() != nil {
				return nil, fmt.Errorf("prefetch the actor of %s: %w", mention, err)
			}
			slog.ErrorContext(ctx, "Failed to prefetch "+mention, "error", err)
			continue
		}
		if actor == nil {
			continue
		}

		actors[mention] = actor
	}

	return actors, nil
}

// prefetchActor returns the actor of the mention, or nil when WebFinger gives no actor
// for it. It is the body of the try block in _prefetch_mentioned_actors of the original.
func prefetchActor(
	ctx context.Context, dbSession *database.Session, mention string,
) (*Actor, error) {
	rows, err := dbSession.Query(ctx,
		"SELECT actor.id, actor.created_at, actor.updated_at, actor.ap_id, actor.ap_actor, "+
			"actor.ap_type, actor.handle, actor.is_blocked, actor.is_deleted, "+
			"actor.are_announces_hidden_from_stream FROM actor "+
			"WHERE actor.handle = ? AND actor.is_deleted IS 0",
		mention)
	if err != nil {
		return nil, fmt.Errorf("query the actor with the handle %s: %w", mention, err)
	}
	defer rows.Close()
	var actor *Actor
	for rows.Next() {
		// scalar_one_or_none fails for two rows.
		if actor != nil {
			return nil, fmt.Errorf("more than one actor has the handle %s", mention)
		}
		actor = &Actor{}
		err := rows.Scan(
			&actor.ID, database.Time(&actor.CreatedAt), database.Time(&actor.UpdatedAt),
			&actor.APIDColumn, database.JSON(&actor.ActorObject), &actor.APTypeColumn,
			&actor.HandleColumn, &actor.IsBlocked, &actor.IsDeleted,
			&actor.AreAnnouncesHiddenFromStream,
		)
		if err != nil {
			return nil, fmt.Errorf("scan the actor with the handle %s: %w", mention, err)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the actors with the handle %s: %w", mention, err)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("close the query for the handle %s: %w", mention, err)
	}
	if actor != nil {
		return actor, nil
	}

	actorURL, err := webfinger.GetActorURL(ctx, mention)
	if err != nil {
		return nil, fmt.Errorf("find the actor of the mention %s with WebFinger: %w", mention, err)
	}
	if actorURL == "" {
		// FIXME(ts): raise an error?
		return nil, nil
	}
	actor, err = FetchActor(ctx, dbSession, actorURL, true)
	if err != nil {
		return nil, fmt.Errorf("fetch the mentioned actor %s: %w", actorURL, err)
	}
	return actor, nil
}

// Hashtagify renders content, a Markdown text, to HTML, with a link for each hashtag and
// each URL. It returns the HTML and the tags of the content, without duplicates: a
// Hashtag tag for each hashtag, and an Emoji tag for each custom emoji.
func Hashtagify(content string) (string, []RawObject) {
	// Without mentions, Markdownify uses neither the context nor the session, and no
	// render function fails. The original keeps duplicate tags, and its only caller
	// removes them (ADR 0068).
	renderedContent, tags, _, err := Markdownify(context.Background(), nil, content, false, true)
	if err != nil {
		panic(fmt.Sprintf("render the Markdown text with hashtags: %v", err))
	}
	return renderedContent, tags
}

// Markdownify renders content, a Markdown text, to HTML, with a link for each URL, and
// for each mention and hashtag when enableMentionify and enableHashtagify are true. It
// fetches and saves the mentioned actors that are not saved, and it does not commit.
//
// It returns the HTML, the tags of the content (Mention, Hashtag and Emoji, without
// duplicates) and the mentioned actors sorted by ID. The original keeps the order of the
// first mention, but the order of the recipients of an activity has no meaning (ADR 0067).
// A mention whose actor it cannot get stays text. It returns an error when ctx is done
// during the lookup of the actors, or when a mentioned actor has no usable URL. When
// enableMentionify is false, it uses neither ctx nor dbSession, and it returns no error.
func Markdownify(
	ctx context.Context,
	dbSession *database.Session,
	content string,
	enableMentionify bool,
	enableHashtagify bool,
) (string, []RawObject, []*Actor, error) {
	mentionedActors := map[string]*Actor{}
	if enableMentionify {
		var err error
		mentionedActors, err = prefetchMentionedActors(ctx, dbSession, content)
		if err != nil {
			return "", nil, nil, fmt.Errorf("prefetch the mentioned actors: %w", err)
		}
	}

	r := NewCustomRenderer(mentionedActors, enableMentionify, enableHashtagify)
	var renderedContent bytes.Buffer
	if err := markdown.New(r).Convert([]byte(content), &renderedContent); err != nil {
		return "", nil, nil, fmt.Errorf("render the Markdown text: %w", err)
	}
	tags := r.tags

	// Handle custom emoji
	for _, tag := range emoji.Tags(content) {
		tags = append(tags, tag)
	}

	actors := slices.SortedFunc(maps.Values(mentionedActors), func(a, b *Actor) int {
		return strings.Compare(a.APID(), b.APID())
	})
	return renderedContent.String(), DedupTags(tags), actors, nil
}

// DedupTags returns the tags without the tags whose type and name are the same as those
// of an earlier tag. The order of the tags does not change.
func DedupTags(tags []RawObject) []RawObject {
	type tagIndex struct{ tagType, name any }
	idx := map[tagIndex]struct{}{}
	dedupedTags := []RawObject{}
	for _, tag := range tags {
		index := tagIndex{tag["type"], tag["name"]}
		if _, ok := idx[index]; ok {
			continue
		}

		idx[index] = struct{}{}
		dedupedTags = append(dedupedTags, tag)
	}

	return dedupedTags
}

// PORT STATUS: confidence=medium todos=0
