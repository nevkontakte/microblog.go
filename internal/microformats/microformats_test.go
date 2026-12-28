package microformats_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/nevkontakte/microblog.go/internal/httpclient"
	"github.com/nevkontakte/microblog.go/internal/microformats"
	"github.com/nevkontakte/microblog.go/internal/testserver"
)

const card = `<a class="h-card" href="https://a.example/">Alice</a>`

// parsedCard is what the tests compare of the h-card item of a page. TestParse checks the
// form of the data.
type parsedCard struct {
	Type, Properties any
}

// cardOf is the parsedCard of an h-card with a name and the URL https://a.example/.
func cardOf(name string) parsedCard {
	return parsedCard{
		Type: []any{"h-card"},
		Properties: map[string]any{
			"name": []any{name},
			"url":  []any{"https://a.example/"},
		},
	}
}

func TestFetchAndParse(t *testing.T) {
	// The expected data comes from the probe mf2py.parse(doc=text) with mf2py 1.1.3, and
	// the expected text of the Latin-1 page from the probe
	// httpx.Response(200, headers={"Content-Type": contentType}, content=body).text.
	tests := []struct {
		name   string
		routes map[string]testserver.Response
		// wantText is the text of the page that the request for /page ends at.
		wantText  string
		wantCards []parsedCard
		wantRels  any
	}{
		{
			name: "h-card and rel link",
			routes: map[string]testserver.Response{
				"/page": {Body: `<link rel="me" href="https://a.example/me">` + card},
			},
			wantText:  `<link rel="me" href="https://a.example/me">` + card,
			wantCards: []parsedCard{cardOf("Alice")},
			wantRels:  map[string]any{"me": []any{"https://a.example/me"}},
		},
		{
			name: "h-card in noscript",
			routes: map[string]testserver.Response{
				"/page": {Body: `<body><noscript>` + card + `</noscript>`},
			},
			wantText:  `<body><noscript>` + card + `</noscript>`,
			wantCards: []parsedCard{cardOf("Alice")},
			wantRels:  map[string]any{},
		},
		{
			name: "charset of the Content-Type header",
			routes: map[string]testserver.Response{
				"/page": {
					Header: http.Header{"Content-Type": {"text/html; charset=iso-8859-1"}},
					Body:   "<a class=\"h-card\" href=\"https://a.example/\">Ren\xe9e</a>",
				},
			},
			wantText:  `<a class="h-card" href="https://a.example/">Renée</a>`,
			wantCards: []parsedCard{cardOf("Renée")},
			wantRels:  map[string]any{},
		},
		{
			name: "redirect",
			routes: map[string]testserver.Response{
				"/page":  {Status: http.StatusFound, Header: http.Header{"Location": {"/moved"}}},
				"/moved": {Body: card},
			},
			wantText:  card,
			wantCards: []parsedCard{cardOf("Alice")},
			wantRels:  map[string]any{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			url := testserver.New(t, tt.routes).URL("/page")

			data, text, err := microformats.FetchAndParse(context.Background(), url)
			if err != nil {
				t.Fatalf("want: FetchAndParse(%q) returns no error; got: %v", url, err)
			}
			if diff := cmp.Diff(tt.wantText, text); diff != "" {
				t.Errorf("FetchAndParse(%q) returned a text with diff (-want,+got):\n%s", url, diff)
			}
			items, ok := data["items"].([]any)
			if !ok {
				t.Fatalf("want: FetchAndParse(%q) returns a []any at \"items\"; got: %#v", url, data["items"])
			}
			var cards []parsedCard
			for _, item := range items {
				fields, ok := item.(map[string]any)
				if !ok {
					t.Fatalf("want: FetchAndParse(%q) returns a map[string]any for each item; got: %#v", url, item)
				}
				cards = append(cards, parsedCard{Type: fields["type"], Properties: fields["properties"]})
			}
			if diff := cmp.Diff(tt.wantCards, cards); diff != "" {
				t.Errorf("FetchAndParse(%q) returned items with diff (-want,+got):\n%s", url, diff)
			}
			if diff := cmp.Diff(tt.wantRels, data["rels"]); diff != "" {
				t.Errorf("FetchAndParse(%q) returned rels with diff (-want,+got):\n%s", url, diff)
			}
		})
	}
}

func TestFetchAndParseBaseURL(t *testing.T) {
	// The original gives mf2py no base URL, so mf2py keeps "me". The port resolves it
	// against the URL after the redirects (ADR 0073).
	server := testserver.New(t, map[string]testserver.Response{
		"/page":      {Status: http.StatusFound, Header: http.Header{"Location": {"/dir/moved"}}},
		"/dir/moved": {Body: `<link rel="me" href="me">`},
	})
	url := server.URL("/page")

	data, _, err := microformats.FetchAndParse(context.Background(), url)
	if err != nil {
		t.Fatalf("want: FetchAndParse(%q) returns no error; got: %v", url, err)
	}
	want := map[string]any{"me": []any{server.URL("/dir/me")}}
	if diff := cmp.Diff(want, data["rels"]); diff != "" {
		t.Errorf("FetchAndParse(%q) returned rels with diff (-want,+got):\n%s", url, diff)
	}
}

func TestFetchAndParseError(t *testing.T) {
	tests := []struct {
		name     string
		response testserver.Response
		// wantNotFound is true for a *URLNotFoundOrGoneError.
		wantNotFound bool
		// wantStatus is the status of the *httpclient.ClientError, or 0 for another error.
		wantStatus    int
		wantHTTPError bool
	}{
		{
			name:         "404 Not Found",
			response:     testserver.Response{Status: http.StatusNotFound, Body: card},
			wantNotFound: true,
		},
		{
			name:         "410 Gone",
			response:     testserver.Response{Status: http.StatusGone},
			wantNotFound: true,
		},
		{
			name:          "500 Internal Server Error",
			response:      testserver.Response{Status: http.StatusInternalServerError, Body: card},
			wantStatus:    http.StatusInternalServerError,
			wantHTTPError: true,
		},
		{
			name:          "connection closed without a response",
			response:      testserver.Response{Status: testserver.StatusAbort},
			wantHTTPError: true,
		},
		{
			// golang.org/x/net/html refuses more than 512 open elements. mf2py also fails on
			// this page, with a RecursionError: mf2py.parse(doc="<div>" * 1500).
			name:     "HTML nested too deeply",
			response: testserver.Response{Body: strings.Repeat("<div>", 1500)},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			url := testserver.New(t, map[string]testserver.Response{"/page": tt.response}).URL("/page")

			data, text, err := microformats.FetchAndParse(context.Background(), url)
			if err == nil {
				t.Fatalf("want: FetchAndParse(%q) returns an error; got: nil", url)
			}
			var notFound *microformats.URLNotFoundOrGoneError
			if got := errors.As(err, &notFound); got != tt.wantNotFound {
				t.Errorf("want: FetchAndParse(%q) returns a URLNotFoundOrGoneError: %t; got: %v", url, tt.wantNotFound, err)
			}
			status := 0
			var clientErr *httpclient.ClientError
			if errors.As(err, &clientErr) {
				status = clientErr.Response.StatusCode
			}
			if status != tt.wantStatus {
				t.Errorf("want: FetchAndParse(%q) returns a ClientError with status %d; got: %d (%v)", url, tt.wantStatus, status, err)
			}
			if got := httpclient.IsHTTPError(err); got != tt.wantHTTPError {
				t.Errorf("want: httpclient.IsHTTPError of the error of FetchAndParse(%q) is %t; got: %t (%v)", url, tt.wantHTTPError, got, err)
			}
			if data != nil || text != "" {
				t.Errorf("want: FetchAndParse(%q) returns no data and no text; got: %v, %q", url, data, text)
			}
		})
	}
}
