// Port of the template loader of Jinja2Templates in app/templates.py (ADR 0076). No file
// of the original.

// Package templates renders the HTML pages. It holds the port of app/templates.py and of
// the Jinja templates of app/templates/.
package templates

import (
	"bytes"
	"embed"
	"fmt"
	"html/template"
	"io"
	"io/fs"
)

//go:embed html/*.html
var embedded embed.FS

// Embedded returns the templates that are part of the binary, for Load. Each file is at
// the root of the file system, as "layout.html".
func Embedded() fs.FS {
	html, err := fs.Sub(embedded, "html")
	if err != nil {
		// fs.Sub fails only for a path that is not valid, and this constant path is valid.
		panic(fmt.Sprintf("open the embedded templates: %v", err))
	}
	return html
}

// Templates holds all the templates in one set: the pages and the parts that they
// compose. It is safe for concurrent use.
type Templates struct {
	set *template.Template
}

// Load parses each file of fsys whose name ends in ".html" into one set. A file is a
// template with the name of the file, as "login.html", and its {{define}} blocks are
// templates of the same set. funcs are the functions that the templates call. fsys is the
// embedded copy, or the directory that the owner of the server dumped and changed (ADR
// 0005).
//
// A function of funcs can call Render on the result of Load: it reads the result when the
// template calls it, after Load returns. Load returns an error when a file does not parse,
// and when fsys has no template.
func Load(fsys fs.FS, funcs template.FuncMap) (*Templates, error) {
	set, err := template.New("").Funcs(funcs).ParseFS(fsys, "*.html")
	if err != nil {
		return nil, fmt.Errorf("parse the templates: %w", err)
	}
	return &Templates{set: set}, nil
}

// Execute writes the page name, as "login.html", with data to w. data is a value of the
// data type of the page.
//
// Execute writes nothing to w when the template fails, so that the caller can still send
// an error page. It returns an error when no template has the name, when the template
// fails, and when the write to w fails.
func (t *Templates) Execute(w io.Writer, name string, data any) error {
	var buf bytes.Buffer
	if err := t.set.ExecuteTemplate(&buf, name, data); err != nil {
		return fmt.Errorf("execute the template %s: %w", name, err)
	}
	if _, err := buf.WriteTo(w); err != nil {
		return fmt.Errorf("write the template %s: %w", name, err)
	}
	return nil
}

// Render gives the output of the template name with data, as HTML. A function that a
// template calls uses it to render a part of the page with its own template, as a Jinja
// macro does. The output is safe only as the content of an element, not in an attribute
// or a script. Render returns an error when no template has the name, and when the
// template fails.
func (t *Templates) Render(name string, data any) (template.HTML, error) {
	var buf bytes.Buffer
	if err := t.set.ExecuteTemplate(&buf, name, data); err != nil {
		return "", fmt.Errorf("render the template %s: %w", name, err)
	}
	// html/template escaped each value, so the output is safe HTML.
	return template.HTML(buf.String()), nil
}

// PORT STATUS: confidence=high todos=0
