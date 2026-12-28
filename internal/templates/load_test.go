package templates_test

import (
	"errors"
	"html/template"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/google/go-cmp/cmp"

	"github.com/nevkontakte/microblog.go/internal/templates"
)

// Layout is the data of the parts of the layout that the pages compose.
type Layout struct {
	Title   string
	Version string
}

type person struct {
	Name string
}

// Greeting is a helper method: the logic stays in Go, not in the template.
func (p person) Greeting() string {
	return "Hello, " + p.Name
}

type indexPage struct {
	Layout
	People []person
	Author person
}

type loginPage struct {
	Layout
	Error string
}

// testFiles has the parts of a layout, a template of a macro, a template that a function
// renders, and two pages that compose the parts that they need.
func testFiles() fstest.MapFS {
	return fstest.MapFS{
		"layout.html": {Data: []byte(`{{define "head"}}<head><title>{{.Title}}</title></head>{{end}}` +
			`{{define "footer"}}<footer>{{.Version}}</footer>{{end}}`)},
		"utils.html": {Data: []byte(`{{define "greeting"}}<p>{{.Greeting}}</p>{{end}}` +
			`{{define "byline"}}<address>{{.Name}}</address>{{end}}`)},
		"index.html": {Data: []byte(`<html>{{template "head" .Layout}}<body>` +
			`{{range .People}}{{template "greeting" .}}{{end}}{{byline .Author}}` +
			`{{template "footer" .Layout}}</body></html>`)},
		"login.html": {Data: []byte(`<html>{{template "head" .Layout}}` +
			`<body class="main-flex">{{.Error}}</body></html>`)},
	}
}

func TestTemplatesExecute(t *testing.T) {
	// byline renders its own template, as a Jinja macro that becomes a function.
	var tmpl *templates.Templates
	funcs := template.FuncMap{"byline": func(p person) (template.HTML, error) {
		return tmpl.Render("byline", p)
	}}
	tmpl, err := templates.Load(testFiles(), funcs)
	if err != nil {
		t.Fatalf("templates.Load: %v", err)
	}
	layout := Layout{Title: "Home", Version: "2.0"}

	tests := []struct {
		page string
		data any
		want string
	}{
		{
			page: "index.html",
			data: indexPage{
				Layout: layout,
				People: []person{{"Alice"}, {"Bob"}},
				Author: person{"Carol"},
			},
			want: `<html><head><title>Home</title></head><body>` +
				`<p>Hello, Alice</p><p>Hello, Bob</p><address>Carol</address>` +
				`<footer>2.0</footer></body></html>`,
		},
		{
			// The login page composes no footer, and html/template escapes the error.
			page: "login.html",
			data: loginPage{Layout: layout, Error: "<bad password>"},
			want: `<html><head><title>Home</title></head>` +
				`<body class="main-flex">&lt;bad password&gt;</body></html>`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.page, func(t *testing.T) {
			var got strings.Builder
			if err := tmpl.Execute(&got, tt.page, tt.data); err != nil {
				t.Fatalf("Templates.Execute(%q): %v", tt.page, err)
			}
			if diff := cmp.Diff(tt.want, got.String()); diff != "" {
				t.Errorf("Templates.Execute(%q) returned diff (-want,+got):\n%s", tt.page, diff)
			}
		})
	}
}

func TestTemplatesExecuteWritesNothingOnError(t *testing.T) {
	errFail := errors.New("fail")
	files := fstest.MapFS{"index.html": {Data: []byte(`<p>before</p>{{fail}}`)}}
	tmpl, err := templates.Load(files, template.FuncMap{
		"fail": func() (string, error) { return "", errFail },
	})
	if err != nil {
		t.Fatalf("templates.Load: %v", err)
	}

	var got strings.Builder
	err = tmpl.Execute(&got, "index.html", nil)
	if !errors.Is(err, errFail) {
		t.Errorf("want: Templates.Execute returns an error that wraps %v; got: %v", errFail, err)
	}
	if got.Len() != 0 {
		t.Errorf("want: Templates.Execute writes nothing when the template fails; got: %q",
			got.String())
	}
}
