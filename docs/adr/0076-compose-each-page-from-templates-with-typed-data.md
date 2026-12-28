# 76. Compose each page from templates with typed data

Date: 2026-12-28

## Status

Accepted

## Context

The original renders its HTML pages with Jinja2. `app/templates/` has 24 templates (1,767
lines):

- `layout.html`, the layout. It has the blocks `head`, `main_tag` and `content`, and one
  macro of its own (`admin_link`).
- `utils.html`, 37 macros. Each page imports it "with context", so a macro reads the
  variables of the page and its own arguments. The macros have arguments with default
  values and are called with keyword arguments.
- `header.html`, which 6 pages include.
- 21 pages. Each page extends `layout.html` and fills some of its blocks.

`render_template` gives each template a dictionary: about 20 variables that all pages
share (`is_admin`, `csrf_token`, `local_actor` and others), and the variables of the
route.

Go's `html/template` has no inheritance, no macros and no keyword arguments. It has
`{{define}}`, `{{template "name" value}}`, which takes one value, and functions.

The feasibility report and the rulebook (§2, "Jinja2") let the view layer differ from the
original if the page keeps its design. The judge compares HTML pages by their
microformats. ADR 0005 embeds the templates and lets the owner of a server replace all of
them with a directory. A server cannot replace only some templates.

The first version of this ADR kept Jinja's inheritance, with one template set for each
page and a `map[string]any` as the data. The owner asked for the design below in the
review of [#136](https://github.com/nevkontakte/microblog.go/pull/136).

## Decision

1. **The page is the entry point.** For the login page, `Templates.Execute` executes
   `login.html`. So the page controls all of its presentation, for example whether it
   shows the header or the footer.
2. **One set.** `templates.Load` parses all the templates into one set. So a template can
   call each `{{define}}` of each file, and a new template needs no change of the loader.
3. **Composition, not inheritance.** A page calls the parts of the layout that it needs:
   the start of the document, the admin menu, the header, the footer. `layout.html`
   becomes a file of these parts.
4. **Typed data.** Each template has a data type: a Go struct with all that the template
   needs. The struct is the API of the template. Two templates can have the same data type
   if they need the same data. A part that many pages use, as the layout, the header or a
   post, has a type of its own. The data type of a page holds it as a field or by
   embedding.
5. **Logic in Go.** A data type can have helper methods. Logic that is complex in a
   template goes into a method, where it is easier to read, test and use again. A URL that
   the original makes with `url_for` is a field or a method of the data type.
6. **Macros.** A macro becomes a `{{define}}` with a data type of its own, or a function
   that returns `template.HTML`, the output of its own template (`Templates.Render`). A
   function can be tested alone, and its template is a detail of its implementation. The
   batch that translates `utils.html` selects the form of each macro.
7. **Errors.** `Templates.Execute` writes the page to a buffer, and copies it to the
   response only when the execution succeeds. So a failed template gives a clean 500, as
   in the original, which renders the page before it sends the response.
8. **Files.** The templates are in `internal/templates/html/`, with the names of the
   original. The batch that translates them embeds the directory.

## Consequences

- The data types document what each template uses. A field that a template reads and the
  type does not have is an error at the first execution, so the test of each page must
  execute it.
- `render_template` does not translate one to one. The port makes the data that all pages
  share as a value of the layout's data type. Each route makes the data of its page.
- A page repeats the calls of the layout parts that it uses. Each page shows its whole
  structure.
- A Jinja template of a customized server does not work in the port. ADR 0005 already says
  this.
