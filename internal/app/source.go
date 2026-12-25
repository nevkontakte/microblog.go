// Translated from app/source.py.

package app

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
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

// Python's \w is [\p{L}\p{N}_] and its \d is \p{Nd}. matchURL is the port of _URL_REGEX,
// and the url expressions are its parts.
var (
	urlDomainRegex = regexp.MustCompile(`^[-a-zA-Z0-9@:%._+~#=]*`)
	urlTLDRegex    = regexp.MustCompile(`^[a-zA-Z0-9()]{0,6}`)
	urlPathRegex   = regexp.MustCompile(`^[-a-zA-Z0-9()@:%_+.~#?&/=]*`)
	urlWordRegex   = regexp.MustCompile(`^[\p{L}\p{N}_]`)
	hashtagRegex   = regexp.MustCompile(`(#[\p{Nd}\p{L}\p{N}_]+)`)
	mentionRegex   = regexp.MustCompile(
		`(@[\p{Nd}\p{L}\p{N}_.+-]+@[\p{Nd}\p{L}\p{N}_-]+\.[\p{Nd}\p{L}\p{N}_\-.]+)`)
)

// matchURL matches the URL pattern of the original at the start of s:
//
//	https?://(?:www\.)?[-a-zA-Z0-9@:%._\+~#=]{1,256}\.[a-zA-Z0-9()]{1,6}\b[-a-zA-Z0-9()@:%_\+.~#?&/=]*
//
// It returns the length of the match, or -1 when s does not start with a match. The \b of
// Python is Unicode and the one of RE2 is ASCII, so this function tries the choices in the
// order of Python's backtracking.
func matchURL(s []byte) int {
	var scheme int
	switch {
	case bytes.HasPrefix(s, []byte("https://")):
		scheme = len("https://")
	case bytes.HasPrefix(s, []byte("http://")):
		scheme = len("http://")
	default:
		return -1
	}
	domainStarts := []int{scheme}
	if bytes.HasPrefix(s[scheme:], []byte("www.")) {
		domainStarts = []int{scheme + len("www."), scheme}
	}

	for _, start := range domainStarts {
		// The domain has 1 to 256 characters. RE2 limits a repeat to 1000, and the slice
		// keeps the limit of the pattern.
		rest := s[start:]
		longest := len(urlDomainRegex.Find(rest[:min(len(rest), 256)]))
		for domain := longest; domain >= 1; domain-- {
			dot := start + domain
			if dot >= len(s) || s[dot] != '.' {
				continue
			}
			for tld := len(urlTLDRegex.Find(s[dot+1:])); tld >= 1; tld-- {
				end := dot + 1 + tld
				// The boundary of \b: a word character on one side only.
				if urlWordRegex.Match(s[end-1:end]) == urlWordRegex.Match(s[end:]) {
					continue
				}
				return end + len(urlPathRegex.Find(s[end:]))
			}
		}
	}
	return -1
}

// AutoLink is the node of a URL in a text.
type AutoLink struct {
	ast.BaseInline
	// Target is the URL, as the text has it.
	Target string
}

// KindAutoLink is the kind of AutoLink.
var KindAutoLink = ast.NewNodeKind("MicroblogAutoLink")

// Kind implements ast.Node.
func (n *AutoLink) Kind() ast.NodeKind {
	return KindAutoLink
}

// Dump implements ast.Node.
func (n *AutoLink) Dump(source []byte, level int) {
	ast.DumpHelper(n, source, level, map[string]string{"Target": n.Target}, nil)
}

// Mention is the node of a mention, "@user@host", in a text.
type Mention struct {
	ast.BaseInline
	// Target is the mention. It can end with a dot.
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

// autoLinkParser finds the URLs of a text. goldmark calls an inline parser only at a
// punctuation character or a space, so the parser starts at the ":" of the scheme and
// takes "http" or "https" back from the text before it.
type autoLinkParser struct {
	renderer *CustomRenderer
}

// Trigger implements parser.InlineParser.
func (p autoLinkParser) Trigger() []byte {
	return []byte{':'}
}

// Parse implements parser.InlineParser.
func (p autoLinkParser) Parse(parent ast.Node, block gmtext.Reader, pc parser.Context) ast.Node {
	_, segment := block.PeekLine()
	before, ok := parent.LastChild().(*ast.Text)
	if !ok || before.Segment.Stop != segment.Start {
		// As in mistletoe, a hashtag or a mention that holds the scheme wins over the URL.
		return nil
	}
	source := block.Source()
	var scheme int
	switch value := source[before.Segment.Start:before.Segment.Stop]; {
	case bytes.HasSuffix(value, []byte("https")):
		scheme = len("https")
	case bytes.HasSuffix(value, []byte("http")):
		scheme = len("http")
	default:
		return nil
	}
	line := source[segment.Start-scheme : segment.Stop]
	end := matchURL(line)
	if end < 0 {
		return nil
	}

	// In mistletoe, a URL has the lowest precedence. Emphasis or strikethrough that
	// ends in the URL replaces it.
	// TODO(port): in mistletoe, emphasis or strikethrough that starts in the URL and ends
	// after it also replaces it, as in "http://a.com/_foo bar_". Here the URL stays, and
	// the closing "_" or "~~" is text.
	if closesEmphasis(line, end, pc) {
		return nil
	}

	// A hashtag or a mention that starts in the URL and ends after it replaces the URL
	// too.
	for i := 1; i < end; i++ {
		var pattern *regexp.Regexp
		switch {
		case line[i] == '#' && p.renderer.enableHashtagify:
			pattern = hashtagRegex
		case line[i] == '@' && p.renderer.enableMentionify:
			pattern = mentionRegex
		default:
			continue
		}
		if loc := pattern.FindIndex(line[i:]); loc != nil && loc[0] == 0 && i+loc[1] > end {
			// mistletoe drops the tokens that are wholly in the URL, so the text up
			// to the token stays text.
			block.Advance(i - scheme)
			return ast.NewTextSegment(gmtext.NewSegment(segment.Start, segment.Start-scheme+i))
		}
	}

	before.Segment = before.Segment.WithStop(segment.Start - scheme)
	block.Advance(end - scheme)
	return &AutoLink{Target: string(line[:end])}
}

// urlDelimiters lets parser.ScanDelimiter read the runs of "_" and "~" in a URL. It only
// reads them, so it makes no node.
type urlDelimiters struct{}

// IsDelimiter implements parser.DelimiterProcessor.
func (urlDelimiters) IsDelimiter(b byte) bool {
	return b == '_' || b == '~'
}

// CanOpenCloser implements parser.DelimiterProcessor.
func (urlDelimiters) CanOpenCloser(opener, closer *parser.Delimiter) bool {
	return opener.Char == closer.Char
}

// OnMatch implements parser.DelimiterProcessor.
func (urlDelimiters) OnMatch(int) ast.Node {
	return nil
}

// closesEmphasis tells if a run of "_" or "~~" in the URL, line[:end], closes emphasis or
// strikethrough that is open before the URL. pc holds the delimiters before the URL.
func closesEmphasis(line []byte, end int, pc parser.Context) bool {
	var openers []parser.Delimiter
	for d := pc.FirstDelimiter(); d != nil; d = d.NextDelimiter {
		openers, _ = matchDelimiter(openers, *d)
	}
	before := len(openers)
	for i := 1; i < end; i++ {
		if line[i] == line[i-1] {
			continue
		}
		run := parser.ScanDelimiter(line[i:], rune(line[i-1]), 1, urlDelimiters{})
		// mistletoe reads "~~" only.
		if run == nil || run.Char == '~' && run.Length != 2 {
			continue
		}
		var first int
		openers, first = matchDelimiter(openers, *run)
		if first < before {
			return true
		}
	}
	return false
}

// matchDelimiter adds the run d to the open delimiters, as parser.ProcessDelimiters
// reads it. It returns the new open delimiters, and the index of the first opener that d
// closes. When d closes none, the index is len(openers).
func matchDelimiter(openers []parser.Delimiter, d parser.Delimiter) ([]parser.Delimiter, int) {
	first := len(openers)
	for i := len(openers) - 1; i >= 0 && d.CanClose && d.Length > 0; i-- {
		if openers[i].Char != d.Char {
			continue
		}
		n := openers[i].CalcComsumption(&d)
		if n == 0 {
			continue
		}
		openers[i].ConsumeCharacters(n)
		d.ConsumeCharacters(n)
		first = i
		if openers[i].Length == 0 {
			openers = openers[:i]
			continue
		}
		// The rest of this opener can match the rest of d.
		openers = openers[:i+1]
		i++
	}
	if d.CanOpen && d.Length > 0 {
		openers = append(openers, d)
	}
	return openers, first
}

// tokenParser finds the mentions or the hashtags of a text.
type tokenParser struct {
	// mark is the first byte of the token.
	mark byte
	// pattern is the pattern of the token.
	pattern *regexp.Regexp
	// newNode makes the node of a token.
	newNode func(target string) ast.Node
}

// Trigger implements parser.InlineParser.
func (p tokenParser) Trigger() []byte {
	return []byte{p.mark, '\\'}
}

// Parse implements parser.InlineParser.
func (p tokenParser) Parse(parent ast.Node, block gmtext.Reader, _ parser.Context) ast.Node {
	line, segment := block.PeekLine()
	// In mistletoe, a token has a higher precedence than an escape sequence, so
	// "\#tag" gives a backslash and a hashtag.
	start := 0
	if line[0] == '\\' {
		start = 1
	}
	if len(line) <= start || line[start] != p.mark {
		return nil
	}
	loc := p.pattern.FindIndex(line[start:])
	if loc == nil || loc[0] != 0 {
		return nil
	}
	if start > 0 {
		ast.MergeOrAppendTextSegment(parent, segment.WithStop(segment.Start+start))
	}
	block.Advance(start + loc[1])
	return p.newNode(string(line[start : start+loc[1]]))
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
	// altTextErr is the failure for a token in the alternative text of an image.
	altTextErr error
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
	parsers := []util.PrioritizedValue{util.Prioritized(autoLinkParser{renderer: r}, 150)}
	if r.enableMentionify {
		parsers = append(parsers, util.Prioritized(tokenParser{
			mark:    '@',
			pattern: mentionRegex,
			newNode: func(target string) ast.Node { return &Mention{Target: target} },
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
		parser.WithASTTransformers(util.Prioritized(altTextTransformer{renderer: r}, 100)),
	)
	// A lower number than that of goldmark's HTML renderer (1000) replaces its functions.
	m.Renderer().AddOptions(renderer.WithNodeRenderers(util.Prioritized(r, 100)))
}

// altTextTransformer prepares the alternative text of each image. goldmark calls no render
// function for the nodes in it.
type altTextTransformer struct {
	renderer *CustomRenderer
}

// Transform implements parser.ASTTransformer.
func (t altTextTransformer) Transform(doc *ast.Document, reader gmtext.Reader, _ parser.Context) {
	var autoLinks []*ast.AutoLink
	images := 0
	// The function returns no error, so Walk returns none.
	_ = ast.Walk(doc, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if _, ok := node.(*ast.Image); ok {
			if entering {
				images++
			} else {
				images--
			}
			return ast.WalkContinue, nil
		}
		if images == 0 || !entering {
			return ast.WalkContinue, nil
		}
		switch n := node.(type) {
		case *ast.AutoLink:
			autoLinks = append(autoLinks, n)
		case *AutoLink, *Mention, *Hashtag:
			// BUG(port): a URL, a mention or a hashtag in the alternative text of an
			// image makes the rendering fail (AttributeError in the original).
			t.renderer.altTextErr = fmt.Errorf(
				"render the alternative text of an image: it cannot hold a %s", n.Kind())
		}
		return ast.WalkContinue, nil
	})

	// goldmark drops a <...> autolink from the alternative text, and mistletoe keeps its
	// text. The nodes change after the walk, which cannot follow a removed node.
	for _, link := range autoLinks {
		label := ast.NewString(util.EscapeHTML(link.Label(reader.Source())))
		label.SetCode(true) // The label is escaped.
		link.Parent().ReplaceChild(link.Parent(), link, label)
	}
}

// RegisterFuncs implements renderer.NodeRenderer.
func (r *CustomRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(ast.KindDocument, r.renderDocument)
	reg.Register(KindAutoLink, r.RenderAutoLink)
	// The original has one class name for its AutoLink and for the <...> autolink of
	// mistletoe, so one method renders both.
	reg.Register(ast.KindAutoLink, r.RenderAutoLink)
	reg.Register(KindMention, r.RenderMention)
	reg.Register(KindHashtag, r.RenderHashtag)
	reg.Register(ast.KindFencedCodeBlock, r.RenderBlockCode)
	reg.Register(ast.KindCodeBlock, r.RenderBlockCode)
}

// renderDocument fails the rendering when altTextTransformer found a failure.
func (r *CustomRenderer) renderDocument(
	_ util.BufWriter, _ []byte, _ ast.Node, _ bool,
) (ast.WalkStatus, error) {
	if r.altTextErr != nil {
		return ast.WalkStop, r.altTextErr
	}
	return ast.WalkContinue, nil
}

// RenderAutoLink writes the link of a URL or of a <...> autolink. node is an *AutoLink or
// an *ast.AutoLink, and source is the text that holds it. It writes when entering is true.
// It returns no error.
func (r *CustomRenderer) RenderAutoLink(
	w util.BufWriter, source []byte, node ast.Node, entering bool,
) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	var target []byte
	switch n := node.(type) {
	case *AutoLink:
		// The characters of the URL pattern need no percent-encoding.
		target = []byte(n.Target)
	case *ast.AutoLink:
		// BUG(port): an email autolink gets no "mailto:".
		target = util.URLEscape(n.URL(source), false)
	}
	target = util.EscapeHTML(target)
	// A write error stays in w, and Convert returns it.
	_, _ = fmt.Fprintf(w, `<a href="%s" rel="noopener">%s</a>`, target, target)
	return ast.WalkContinue, nil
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
	suffix := ""
	if strings.HasSuffix(mention, ".") {
		mention = mention[:len(mention)-1]
		suffix = "."
	}
	actor, ok := r.mentionedActors[mention]
	if !ok {
		// BUG(port): the final dot of an unknown mention is lost.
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
		`<span class="h-card"><a href="%s" class="u-url mention">%s</a></span>%s`,
		util.EscapeHTML([]byte(actorURL)), util.EscapeHTML([]byte(actor.Handle())), suffix)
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

	var code []byte
	lines := node.Lines()
	for i := range lines.Len() {
		line := lines.At(i)
		code = append(code, line.Value(source)...)
	}
	// mistletoe adds a newline to the last line of a text that has none.
	if len(code) > 0 && code[len(code)-1] != '\n' {
		code = append(code, '\n')
	}
	// BUG(port): the code is not escaped, so "<" and "&" in it are read as HTML.
	// The last newline is the one that mistletoe puts after each block.
	_, _ = fmt.Fprintf(w, "<pre><code%s>\n%s\n</code></pre>\n", lexerAttr, code)
	return ast.WalkContinue, nil
}

// prefetchMentionedActors finds the actors of the mentions in content. It fetches and
// saves an actor that is not saved. It does not commit.
//
// It returns the actors by mention, and the same actors in the order of their first
// mention. It logs and skips a mention whose actor it cannot get. It returns an error only
// when ctx is done.
func prefetchMentionedActors(
	ctx context.Context, dbSession *database.Session, content string,
) (map[string]*Actor, []*Actor, error) {
	actors := map[string]*Actor{}
	ordered := []*Actor{}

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
				return nil, nil, fmt.Errorf("prefetch the actor of %s: %w", mention, err)
			}
			slog.ErrorContext(ctx, "Failed to prefetch "+mention, "error", err)
			continue
		}
		if actor == nil {
			continue
		}

		// A second lookup of one mention, as "@a@b.c." after "@a@b.c", keeps its first
		// position, as in a dict.
		if previous, ok := actors[mention]; ok {
			ordered[slices.Index(ordered, previous)] = actor
		} else {
			ordered = append(ordered, actor)
		}
		actors[mention] = actor
	}

	return actors, ordered, nil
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
// each URL. It returns the HTML and the tags of the content: a Hashtag tag for each
// hashtag, and an Emoji tag for each custom emoji. A tag can be in the list more than
// once (see DedupTags).
//
// It panics when the alternative text of an image holds a URL or a hashtag, where the
// original fails.
func Hashtagify(content string) (string, []RawObject) {
	tags := []RawObject{}
	r := NewCustomRenderer(nil, false, true)
	var renderedContent bytes.Buffer
	if err := markdown.New(r).Convert([]byte(content), &renderedContent); err != nil {
		// Without mentions, only a token in an alternative text fails, and a Buffer has
		// no write error.
		panic(fmt.Sprintf("render the Markdown text: %v", err))
	}
	tags = append(tags, r.tags...)

	// Handle custom emoji
	for _, tag := range emoji.Tags(content) {
		tags = append(tags, tag)
	}

	return renderedContent.String(), tags
}

// Markdownify renders content, a Markdown text, to HTML, with a link for each URL, and
// for each mention and hashtag when enableMentionify and enableHashtagify are true. It
// fetches and saves the mentioned actors that are not saved, and it does not commit.
//
// It returns the HTML, the tags of the content (Mention, Hashtag and Emoji, without
// duplicates) and the mentioned actors in the order of their first mention. A mention
// whose actor it cannot get stays text. It returns an error when ctx is done during the
// lookup of the actors, when a mentioned actor has no usable URL, or when the alternative
// text of an image holds a URL, a mention or a hashtag.
func Markdownify(
	ctx context.Context,
	dbSession *database.Session,
	content string,
	enableMentionify bool,
	enableHashtagify bool,
) (string, []RawObject, []*Actor, error) {
	tags := []RawObject{}
	mentionedActors := map[string]*Actor{}
	ordered := []*Actor{}
	if enableMentionify {
		var err error
		mentionedActors, ordered, err = prefetchMentionedActors(ctx, dbSession, content)
		if err != nil {
			return "", nil, nil, fmt.Errorf("prefetch the mentioned actors: %w", err)
		}
	}

	r := NewCustomRenderer(mentionedActors, enableMentionify, enableHashtagify)
	var renderedContent bytes.Buffer
	if err := markdown.New(r).Convert([]byte(content), &renderedContent); err != nil {
		return "", nil, nil, fmt.Errorf("render the Markdown text: %w", err)
	}
	tags = append(tags, r.tags...)

	// Handle custom emoji
	for _, tag := range emoji.Tags(content) {
		tags = append(tags, tag)
	}

	return renderedContent.String(), DedupTags(tags), ordered, nil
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

// PORT STATUS: confidence=medium todos=1
