// Tests of app/webmentions.py, translated in webmentions.go.

package web_test

import (
	"context"
	"testing"

	"github.com/nevkontakte/microblog.go/internal/testserver"
	"github.com/nevkontakte/microblog.go/internal/web"
)

const (
	baseURL      = "https://me.example"
	notePublicID = "0123456789abcdef0123456789abcdef"
	noteURL      = baseURL + "/o/" + notePublicID
)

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
