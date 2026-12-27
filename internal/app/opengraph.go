// Translated from app/utils/opengraph.py.

package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"mime"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"golang.org/x/net/html"

	"github.com/nevkontakte/microblog.go/internal/database"
	"github.com/nevkontakte/microblog.go/internal/httpclient"
	"github.com/nevkontakte/microblog.go/internal/text"
	"github.com/nevkontakte/microblog.go/internal/urlcheck"
)

// ogPropertyRegex matches the property names of Open Graph. titleSpaceRegex matches the
// white space that Python's str.strip removes at the ends of a string.
var (
	ogPropertyRegex = regexp.MustCompile(`^og`)
	titleSpaceRegex = regexp.MustCompile(`^[` + text.PySpace + `]+|[` + text.PySpace + `]+$`)
)

// errScrapTimeout is the error of ScrapOGMeta when the scrape takes more than 5 seconds.
var errScrapTimeout = errors.New("scraping of the OG meta timed out")

// OpenGraphMeta is the preview data of a web page, from its Open Graph properties.
type OpenGraphMeta struct {
	// URL is the URL of the page.
	URL   string `json:"url"`
	Title string `json:"title"`
	// Image is the absolute URL of the preview image, or nil.
	Image       *string `json:"image"`
	Description *string `json:"description"`
	// SiteName is the name of the site. It is the host name of the page when the page
	// gives no name.
	SiteName string `json:"site_name"`
}

// Validate returns an error when SiteName is empty: the page gives no site name, and its
// URL has no host name.
func (m *OpenGraphMeta) Validate() error {
	if m.SiteName == "" {
		return fmt.Errorf("validate the OG meta of %s: site_name is missing", m.URL)
	}
	return nil
}

// scrapOGMeta reads the Open Graph data of the page htmlText at rawURL. It makes the url
// and image values absolute, and drops the ones that urlcheck.CheckURL refuses. It
// returns an error when the page has no title, when a value does not parse as a URL, when
// CheckURL fails for another reason than a refusal, and when the result is not valid.
func scrapOGMeta(ctx context.Context, rawURL, htmlText string) (*OpenGraphMeta, error) {
	doc, err := html.ParseWithOptions(strings.NewReader(htmlText), html.ParseOptionEnableScripting(false))
	if err != nil {
		return nil, fmt.Errorf("parse the page %s as HTML: %w", rawURL, err)
	}
	var head, titleNode *html.Node
	for node := range doc.Descendants() {
		if node.Type != html.ElementNode {
			continue
		}
		if node.Data == "head" && head == nil {
			head = node
		}
		if node.Data == "title" && titleNode == nil {
			titleNode = node
		}
	}
	if head == nil {
		return nil, fmt.Errorf("find the head of the page %s: there is none", rawURL)
	}
	ogs := map[string]string{}
	for node := range head.Descendants() {
		if node.Type != html.ElementNode {
			continue
		}
		var property, content string
		var hasProperty, hasContent bool
		// html5lib keeps the first of two attributes with the same name.
		for _, attr := range node.Attr {
			switch {
			case attr.Namespace != "":
			case attr.Key == "property" && !hasProperty:
				property, hasProperty = attr.Val, true
			case attr.Key == "content" && !hasContent:
				content, hasContent = attr.Val, true
			}
		}
		if hasProperty && ogPropertyRegex.MatchString(property) {
			ogs[property] = content
		}
	}
	// FIXME some page have no <title>
	if titleNode == nil {
		return nil, fmt.Errorf("find the title of the page %s: there is none", rawURL)
	}
	var title strings.Builder
	for node := range titleNode.Descendants() {
		if node.Type == html.TextNode {
			title.WriteString(node.Data)
		}
	}
	// A missing key is the None of the original.
	raw := map[string]string{
		"url":   rawURL,
		"title": titleSpaceRegex.ReplaceAllString(title.String(), ""),
	}
	// A URL that does not parse has no host (ADR 0030).
	if parsedURL, err := url.Parse(rawURL); err == nil {
		if hostname := text.PyLower(parsedURL.Hostname()); hostname != "" {
			raw["site_name"] = hostname
		}
	}
	for _, field := range []string{"url", "title", "image", "description", "site_name"} {
		ogField := "og:" + field
		if ogs[ogField] != "" {
			raw[field] = ogs[ogField]
		}
	}

	// The original returns None here. raw always has a title, so this path is dead.
	if _, ok := raw["title"]; !ok {
		return nil, nil
	}

	for _, maybeRel := range []string{"url", "image"} {
		if u := raw[maybeRel]; u != "" {
			absURL, err := urlcheck.MakeAbs(u, rawURL)
			if err != nil {
				// A URL that does not parse takes the path of an invalid URL (ADR 0030).
				slog.InfoContext(ctx, "Invalid url "+u)
				if maybeRel == "url" {
					raw["url"] = rawURL
				} else if maybeRel == "image" {
					delete(raw, "image")
				}
				continue
			}
			raw[maybeRel] = absURL

			err = urlcheck.CheckURL(ctx, raw[maybeRel])
			var invalidURLErr *urlcheck.InvalidURLError
			switch {
			case errors.As(err, &invalidURLErr):
				slog.InfoContext(ctx, "Invalid url "+raw[maybeRel])
				if maybeRel == "url" {
					raw["url"] = rawURL
				} else if maybeRel == "image" {
					delete(raw, "image")
				}
			case err != nil:
				return nil, fmt.Errorf("check the OG %s of %s: %w", maybeRel, rawURL, err)
			}
		}
	}

	meta := &OpenGraphMeta{URL: raw["url"], Title: raw["title"], SiteName: raw["site_name"]}
	if image, ok := raw["image"]; ok {
		meta.Image = &image
	}
	if description, ok := raw["description"]; ok {
		meta.Description = &description
	}
	if err := meta.Validate(); err != nil {
		return nil, fmt.Errorf("make the OG meta of %s: %w", rawURL, err)
	}
	return meta, nil
}

// ScrapOGMeta returns the Open Graph data of the page htmlText at rawURL. The scrape has a
// deadline of 5 seconds, as the process of the original. The deadline stops the checks of
// the URLs, not the parse of the HTML. It returns errScrapTimeout when the scrape fails
// after the deadline, the context error when ctx is done, and the other errors of the
// scrape, wrapped.
func ScrapOGMeta(ctx context.Context, rawURL, htmlText string) (*OpenGraphMeta, error) {
	scrapCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	meta, err := scrapOGMeta(scrapCtx, rawURL, htmlText)
	if err == nil {
		return meta, nil
	}
	if ctx.Err() != nil {
		return nil, fmt.Errorf("stop the scrape of the OG meta of %s: %w", rawURL, ctx.Err())
	}
	if scrapCtx.Err() != nil {
		return nil, errScrapTimeout
	}
	return nil, fmt.Errorf("scrape the OG meta of %s: %w", rawURL, err)
}

// ExternalURLs returns the set of the http and https links in the content of ro that
// point to other hosts than the host of ro. It leaves out the links to images, videos and
// audio, the links that urlcheck.CheckURL refuses, and the links of the tags and mentions
// of ro. It can fetch and save the mentioned actors with dbSession, and does not commit.
//
// It skips and logs a link that it cannot check. It returns an error when a tag of ro is
// not valid, when the fetch of a mentioned actor fails with another error than a
// *FetchError or a *NotAnObjectError, and when ctx is done.
func ExternalURLs(ctx context.Context, dbSession *database.Session, ro BaseObject) (map[string]struct{}, error) {
	apID, err := ro.APID()
	if err != nil {
		return nil, fmt.Errorf("read the ID of the object for its links: %w", err)
	}
	noteHost := ""
	// An ID that does not parse has no host (ADR 0030).
	if parsedID, err := url.Parse(apID); err == nil {
		noteHost = text.PyLower(parsedID.Hostname())
	}

	tagsHrefs := map[string]struct{}{}
	for _, tag := range ro.Tags() {
		if tag.Truthy("href") {
			tagHref, ok := tag["href"].(string)
			if !ok {
				return nil, fmt.Errorf("read the href of a tag of %s: %v is not a string", apID, tag["href"])
			}
			tagsHrefs[tagHref] = struct{}{}
		}
		if tag["type"] == "Mention" {
			// BUG(port): a Mention without href raises KeyError in the original.
			href, ok := tag["href"].(string)
			if !ok {
				return nil, fmt.Errorf("read the href of a mention of %s: %v is not a string", apID, tag["href"])
			}
			if href != LocalActor.APID() {
				mentionedActor, err := FetchActor(ctx, dbSession, href, true)
				var fetchErr *FetchError
				var notAnObjectErr *NotAnObjectError
				if errors.As(err, &fetchErr) || errors.As(err, &notAnObjectErr) {
					tagsHrefs[href] = struct{}{}
					continue
				}
				if err != nil {
					return nil, fmt.Errorf("fetch the mentioned actor %s: %w", href, err)
				}

				mentionedURL, err := mentionedActor.URL()
				if err != nil {
					return nil, fmt.Errorf("read the URL of the mentioned actor %s: %w", href, err)
				}
				tagsHrefs[mentionedURL] = struct{}{}
				tagsHrefs[mentionedActor.APID()] = struct{}{}
			} else {
				tagsHrefs[LocalActor.APID()] = struct{}{}
				localURL, err := LocalActor.URL()
				if err != nil {
					return nil, fmt.Errorf("read the URL of the local actor: %w", err)
				}
				tagsHrefs[localURL] = struct{}{}
			}
		}
	}

	urls := map[string]struct{}{}
	content, err := ro.Content()
	if err != nil {
		return nil, fmt.Errorf("read the content of %s for its links: %w", apID, err)
	}
	if content != nil && *content != "" {
		doc, err := html.ParseWithOptions(strings.NewReader(*content), html.ParseOptionEnableScripting(false))
		if err != nil {
			return nil, fmt.Errorf("parse the content of %s as HTML: %w", apID, err)
		}
		for link := range doc.Descendants() {
			if link.Type != html.ElementNode || link.Data != "a" {
				continue
			}
			h := ""
			for _, attr := range link.Attr {
				if attr.Namespace == "" && attr.Key == "href" {
					h = attr.Val
					break
				}
			}
			if h == "" {
				continue
			}

			ph, err := url.Parse(h)
			if err != nil {
				slog.ErrorContext(ctx, "Failed to check "+h, "err", err)
				continue
			}
			mimetype := mime.TypeByExtension(path.Ext(ph.Path))
			if (ph.Scheme == "http" || ph.Scheme == "https") && text.PyLower(ph.Hostname()) != noteHost {
				err := urlcheck.CheckURL(ctx, h)
				var invalidURLErr *urlcheck.InvalidURLError
				if errors.As(err, &invalidURLErr) {
					continue
				}
				if err != nil {
					if ctx.Err() != nil {
						return nil, fmt.Errorf("check the link %s of %s: %w", h, apID, err)
					}
					slog.ErrorContext(ctx, "Failed to check "+h, "err", err)
					continue
				}
				kind, _, _ := strings.Cut(mimetype, "/")
				if mimetype == "" || !slices.Contains([]string{"image", "video", "audio"}, kind) {
					urls[h] = struct{}{}
				}
			}
		}
	}

	for href := range tagsHrefs {
		delete(urls, href)
	}
	return urls, nil
}

// ogMetaFromURL gets the page at rawURL and returns its Open Graph data. It returns nil
// and no error when the page is not HTML, and when the scrape fails or times out. It
// returns an error when the request fails, an *httpclient.ClientError for a status that
// is not 2xx, and the context error when ctx is done.
func ogMetaFromURL(ctx context.Context, rawURL string) (*OpenGraphMeta, error) {
	client := httpclient.NewClient(5*time.Second, 0, true, true)
	defer client.CloseIdleConnections()
	resp, err := client.Get(ctx, rawURL, nil)
	if err != nil {
		return nil, fmt.Errorf("get the page for its OG meta: %w", err)
	}

	if err := resp.RaiseForStatus(); err != nil {
		return nil, fmt.Errorf("check the status of the page %s: %w", rawURL, err)
	}

	if ct := resp.Header.Get("Content-Type"); ct == "" || !strings.HasPrefix(ct, "text/html") {
		return nil, nil
	}

	meta, err := ScrapOGMeta(ctx, rawURL, resp.Text())
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("scrape the page %s: %w", rawURL, err)
		}
		if errors.Is(err, errScrapTimeout) {
			slog.InfoContext(ctx, "Timed out when scraping OG meta for "+rawURL)
			return nil, nil
		}
		slog.InfoContext(ctx, "Failed to scrap OG meta for "+rawURL)
		return nil, nil
	}
	return meta, nil
}

// OGMetaFromNote returns the Open Graph data of the pages that the content of ro links to
// (ExternalURLs), in the order of their URLs. Each entry has the keys "url", "title",
// "image", "description" and "site_name"; "image" and "description" are a string or nil.
// The result is empty, not nil, when there is no data. It skips a page that it cannot
// get. It returns the error of ExternalURLs, and the context error when ctx is done.
func OGMetaFromNote(ctx context.Context, dbSession *database.Session, ro *RemoteObject) ([]map[string]any, error) {
	ogMeta := []map[string]any{}
	urls, err := ExternalURLs(ctx, dbSession, ro)
	if err != nil {
		return nil, fmt.Errorf("find the links for the OG meta: %w", err)
	}
	// The order of a set is random in the original.
	sortedURLs := slices.Sorted(maps.Keys(urls))
	slog.DebugContext(ctx, fmt.Sprintf("Lookig OG metadata in urls=%q", sortedURLs))
	for _, pageURL := range sortedURLs {
		slog.DebugContext(ctx, "Processing "+pageURL)
		ogCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		maybeOGMeta, err := ogMetaFromURL(ogCtx, pageURL)
		cancel()
		if err != nil && ctx.Err() != nil {
			return nil, fmt.Errorf("get the OG meta of %s: %w", pageURL, err)
		}
		if errors.Is(ogCtx.Err(), context.DeadlineExceeded) {
			slog.InfoContext(ctx, "Timing out fetching "+pageURL)
		} else if err != nil {
			slog.ErrorContext(ctx, "Failed scrap OG meta for "+pageURL, "err", err)
		}

		if maybeOGMeta != nil {
			entry := map[string]any{
				"url":         maybeOGMeta.URL,
				"title":       maybeOGMeta.Title,
				"image":       nil,
				"description": nil,
				"site_name":   maybeOGMeta.SiteName,
			}
			if maybeOGMeta.Image != nil {
				entry["image"] = *maybeOGMeta.Image
			}
			if maybeOGMeta.Description != nil {
				entry["description"] = *maybeOGMeta.Description
			}
			ogMeta = append(ogMeta, entry)
		}
	}

	return ogMeta, nil
}

// PORT STATUS: confidence=medium todos=0
