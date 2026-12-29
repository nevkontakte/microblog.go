package templates_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/nevkontakte/microblog.go/internal/templates"
)

// pageLayout gives the Layout of a visitor's request of a page, with a local actor.
func pageLayout(t testing.TB) templates.Layout {
	t.Helper()
	layout := requestLayout(localURL, localURL+"/page")
	layout.LocalActor = localActor(t, nil)
	layout.CSRFToken = "csrfToken"
	return layout
}

// executePage executes the page name of the embedded templates with data. It gives each
// run of white space as one space, as renderPart does.
func executePage(t testing.TB, name string, data any) string {
	t.Helper()
	tmpl, err := templates.Load(templates.Embedded(), templates.Funcs())
	if err != nil {
		t.Fatalf("want: templates.Load() loads the embedded templates; got: %v", err)
	}
	var b strings.Builder
	if err := tmpl.Execute(&b, name, data); err != nil {
		t.Fatalf("want: Templates.Execute(%q) returns no error; got: %v", name, err)
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

func TestErrorPage(t *testing.T) {
	tests := []struct {
		name  string
		title string
		want  []string
	}{
		{
			name:  "a title with HTML",
			title: "<em>Gone</em>",
			want: []string{
				`<title>&lt;em&gt;Gone&lt;/em&gt;</title>`,
				`<h1 class="error-title"><em>Gone</em></h1>`,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setConfig(t)
			data := templates.ErrorPage{Layout: pageLayout(t), Title: tt.title}

			got := executePage(t, "error.html", data)

			want := append([]string{`<!DOCTYPE HTML>`, `<main class="main-flex">`, `</html>`},
				tt.want...)
			checkFragments(t, `Templates.Execute("error.html")`, got, want,
				[]string{`<header id="header">`})
		})
	}
}

func TestRedirectPages(t *testing.T) {
	const (
		redirectText = "You are being redirected to: "
		remoteText   = "You are being redirected to your instance: "
	)
	tests := []struct {
		name string
		page string
		url  string
		// wantLink is the paragraph with the link.
		wantLink string
	}{
		{
			// html/template would percent-encode these characters in the href.
			name: "a URL that only needs HTML escapes", page: "redirect.html",
			url: `https://remote.example/é\%zz?state=a "b'(c)`,
			wantLink: redirectText +
				`<a href="https://remote.example/é\%zz?state=a &#34;b&#39;(c)">` +
				`https://remote.example/é\%zz?state=a &#34;b&#39;(c)</a>`,
		},
		{
			name: "redirect to a remote instance", page: "redirect_to_remote_instance.html",
			url: "https://remote.example/follow",
			wantLink: remoteText + `<a href="https://remote.example/follow">` +
				`https://remote.example/follow</a>`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setConfig(t)
			data := templates.RedirectPage{Layout: pageLayout(t), URL: tt.url}

			got := executePage(t, tt.page, data)

			checkFragments(t, fmt.Sprintf("Templates.Execute(%q)", tt.page), got, []string{
				`<!DOCTYPE HTML>`,
				`<title>Alice's microblog - Redirect</title>`,
				`<main> <header id="header">`,
				`<p>` + tt.wantLink + `</p>`,
				`</html>`,
			}, []string{"main-flex"})
		})
	}
}

func TestLoginPage(t *testing.T) {
	const errorText = `<p class="primary-color">Invalid password.</p>`
	tests := []struct {
		name     string
		error    string
		redirect string
		want     []string
		notWant  []string
	}{
		{
			name:    "first visit",
			want:    []string{`<input type="hidden" name="redirect" value="">`},
			notWant: []string{errorText},
		},
		{
			name:     "invalid password",
			error:    "Invalid password",
			redirect: `/admin/stream?a="b"`,
			want: []string{
				errorText,
				`<input type="hidden" name="redirect" value="/admin/stream?a=&#34;b&#34;">`,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setConfig(t)
			data := templates.LoginPage{
				Layout: pageLayout(t), Error: tt.error, Redirect: tt.redirect,
			}

			got := executePage(t, "login.html", data)

			want := append([]string{
				`<!DOCTYPE HTML>`,
				`<meta name="robots" content="noindex, nofollow"> </head>`,
				`<main class="main-flex">`,
				`<form class="form" action="https://me.example/admin/login" method="POST">`,
				`<input type="hidden" name="csrf_token" value="csrfToken">`,
				`</html>`,
			}, tt.want...)
			notWant := append([]string{`<header id="header">`, "<title>"}, tt.notWant...)
			checkFragments(t, `Templates.Execute("login.html")`, got, want, notWant)
		})
	}
}
