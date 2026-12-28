package bleach_test

import (
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/nevkontakte/microblog.go/internal/bleach"
)

func TestPrepare(t *testing.T) {
	// The HTML is the input of the bluemonday policy, so it is not the text of
	// bleach.clean. The policy of the caller then removes the attributes that it does not
	// allow.
	tests := []struct {
		name      string
		content   string
		tags      []string
		want      string
		wantAttrs []string
	}{
		{
			name:    "a tag that is not allowed leaves its text",
			content: "<p>a</p><font>b</font>",
			tags:    []string{"p"},
			want:    "<p>a</p>b",
		},
		{
			name:    "a script leaves its text",
			content: "<script>x()</script>",
			tags:    []string{"p"},
			want:    "x()",
		},
		{
			name:    "a block element becomes a newline",
			content: "<p>a</p><section>b</section>",
			tags:    []string{"p"},
			want:    "<p>a</p>\nb",
		},
		{
			name:    "references",
			content: "<p>a &amp; b &copy;</p>",
			tags:    []string{"p"},
			want:    "<p>a &amp; b ©</p>",
		},
		{
			name:    "control character",
			content: "<p>a\x01b</p>",
			tags:    []string{"p"},
			want:    "<p>a?b</p>",
		},
		{
			name:      "https link",
			content:   `<a href="https://remote.example/" title="t">l</a>`,
			tags:      []string{"a"},
			want:      `<a href="https://remote.example/" title="t">l</a>`,
			wantAttrs: []string{"href", "title"},
		},
		{
			name:    "javascript link",
			content: `<a href="JavaScript:alert(1)">l</a>`,
			tags:    []string{"a"},
			want:    "<a>l</a>",
		},
		{
			name:    "host with one bracket",
			content: `<a href="http://[::1/">l</a>`,
			tags:    []string{"a"},
			want:    "<a>l</a>",
		},
		{
			name:    "host that gets a slash in NFKC",
			content: "<a href=\"http://a\u2100b.example/\">l</a>",
			tags:    []string{"a"},
			want:    "<a>l</a>",
		},
		{
			name:      "style is emptied and the first of two attributes stays",
			content:   `<p style="color: red" title="a" title="b">x</p>`,
			tags:      []string{"p"},
			want:      `<p style="" title="a">x</p>`,
			wantAttrs: []string{"style", "title"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, gotAttrs, err := bleach.Prepare(tt.content, tt.tags)
			if err != nil {
				t.Fatalf("bleach.Prepare(%q, %q) returned error: %v", tt.content, tt.tags, err)
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("bleach.Prepare(%q, %q) returned HTML diff (-want,+got):\n%s",
					tt.content, tt.tags, diff)
			}
			if diff := cmp.Diff(tt.wantAttrs, gotAttrs); diff != "" {
				t.Errorf("bleach.Prepare(%q, %q) returned attribute names diff (-want,+got):\n%s",
					tt.content, tt.tags, diff)
			}
		})
	}
}
