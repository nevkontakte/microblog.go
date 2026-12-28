package microformats_test

import (
	"net/url"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"golang.org/x/net/html"

	"github.com/nevkontakte/microblog.go/internal/microformats"
)

// parsedItem is what TestParse compares of an item. The other parts of an item differ from
// mf2py in ways that the owner accepted (the godoc of Parse).
type parsedItem struct {
	Type, Properties any
}

func TestParse(t *testing.T) {
	// The expected values come from the probe mf2py.parse(doc=html, url=base) with mf2py
	// 1.1.3: its "items" (type and properties only) and its "alternates".
	tests := []struct {
		name           string
		html           string
		base           string
		wantItems      []parsedItem
		wantAlternates any
	}{
		{
			name: "photo with an alt text",
			html: `<div class="h-card"><img class="u-photo" src="https://a.example/p.jpg" alt="Alice">` +
				`<span class="p-name">Alice</span></div>`,
			wantItems: []parsedItem{{
				Type: []any{"h-card"},
				Properties: map[string]any{
					"name":  []any{"Alice"},
					"photo": []any{"https://a.example/p.jpg"},
				},
			}},
		},
		{
			name: "photo with an alt text in a nested item",
			html: `<div class="h-entry"><div class="p-author h-card">` +
				`<img class="u-photo" src="https://a.example/p.jpg" alt="A">` +
				`<a class="p-name u-url" href="https://a.example/">Alice</a></div>` +
				`<p class="e-content">Hi</p></div>`,
			wantItems: []parsedItem{{
				Type: []any{"h-entry"},
				Properties: map[string]any{
					"author": []any{map[string]any{
						"type": []any{"h-card"},
						"properties": map[string]any{
							"name":  []any{"Alice"},
							"photo": []any{"https://a.example/p.jpg"},
							"url":   []any{"https://a.example/"},
						},
						"value": "Alice",
					}},
					"content": []any{map[string]any{"html": "Hi", "value": "Hi"}},
				},
			}},
		},
		{
			name: "relative photo with a base URL",
			html: `<div class="h-card"><img class="u-photo" src="p.jpg">` +
				`<span class="p-name">Alice</span></div>`,
			base: "https://a.example/posts/1",
			wantItems: []parsedItem{{
				Type: []any{"h-card"},
				Properties: map[string]any{
					"name":  []any{"Alice"},
					"photo": []any{"https://a.example/posts/p.jpg"},
				},
			}},
		},
		{
			name:      "dt-* with a 12-hour time",
			html:      published(`<time class="dt-published">2020-01-02 3:04:05 pm</time>`),
			wantItems: publishedItem("2020-01-02 15:04:05"),
		},
		{
			name:      "dt-* at noon",
			html:      published(`<time class="dt-published">2020-01-02T12 PM</time>`),
			wantItems: publishedItem("2020-01-02T12:00"),
		},
		{
			name: "dt-* with an ordinal date, midnight and a zone",
			html: published(
				`<time class="dt-published" datetime="2020-032T12:00 a.m.+0100">x</time>`),
			wantItems: publishedItem("2020-02-01T00:00+0100"),
		},
		{
			name:      "dt-* that is not a full date and time",
			html:      published(`<time class="dt-published">January 2</time>`),
			wantItems: publishedItem("January 2"),
		},
		{
			name: "backcompat dt-*",
			html: `<div class="hentry"><span class="entry-title">x</span>` +
				`<abbr class="published" title="2020-01-02 3:04 pm">x</abbr></div>`,
			wantItems: []parsedItem{{
				Type: []any{"h-entry"},
				Properties: map[string]any{
					"name":      []any{"x"},
					"published": []any{"2020-01-02 15:04"},
				},
			}},
		},
		{
			name: "alternates",
			html: `<link rel="alternate" type="application/activity+json" href="/ap">` +
				`<a rel="me alternate" hreflang="fr" title="T" media="print" href="fr"> Fran <b>cais</b> </a>` +
				`<map><area rel="alternate" href="https://b.example/x"></map>` +
				`<a rel="me" href="/me">me</a>`,
			base:      "https://a.example/posts/1",
			wantItems: []parsedItem{},
			wantAlternates: []any{
				map[string]any{
					"text": "", "type": "application/activity+json", "url": "https://a.example/ap",
				},
				map[string]any{
					"hreflang": "fr", "media": "print", "rel": "me", "text": "Fran cais", "title": "T",
					"url": "https://a.example/posts/fr",
				},
				map[string]any{"text": "", "url": "https://b.example/x"},
			},
		},
		{
			name:      "alternate without a base URL",
			html:      `<link rel="alternate" type="application/activity+json" href="ap">`,
			wantItems: []parsedItem{},
			wantAlternates: []any{map[string]any{
				"text": "", "type": "application/activity+json", "url": "ap",
			}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc, err := html.ParseWithOptions(
				strings.NewReader(tt.html), html.ParseOptionEnableScripting(false))
			if err != nil {
				t.Fatalf("want: html.ParseWithOptions(%q) returns no error; got: %v", tt.html, err)
			}
			var base *url.URL
			if tt.base != "" {
				if base, err = url.Parse(tt.base); err != nil {
					t.Fatalf("want: url.Parse(%q) returns no error; got: %v", tt.base, err)
				}
			}

			data, err := microformats.Parse(doc, base)
			if err != nil {
				t.Fatalf("want: microformats.Parse(%q) returns no error; got: %v", tt.html, err)
			}

			items := []parsedItem{}
			for _, item := range data["items"].([]any) {
				item := item.(map[string]any)
				items = append(items, parsedItem{Type: item["type"], Properties: item["properties"]})
			}
			if diff := cmp.Diff(tt.wantItems, items); diff != "" {
				t.Errorf("microformats.Parse(%q) returned items with diff (-want,+got):\n%s",
					tt.html, diff)
			}
			if diff := cmp.Diff(tt.wantAlternates, data["alternates"]); diff != "" {
				t.Errorf("microformats.Parse(%q) returned alternates with diff (-want,+got):\n%s",
					tt.html, diff)
			}
		})
	}
}

// published returns an h-entry with the name "x" and the element of its published time.
func published(element string) string {
	return `<div class="h-entry">` + element + `<span class="p-name">x</span></div>`
}

// publishedItem returns the item of published, with the published time value.
func publishedItem(value string) []parsedItem {
	return []parsedItem{{
		Type: []any{"h-entry"},
		Properties: map[string]any{
			"name":      []any{"x"},
			"published": []any{value},
		},
	}}
}
