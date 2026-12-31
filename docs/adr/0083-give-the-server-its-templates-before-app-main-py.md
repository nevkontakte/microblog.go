# 83. Give the server its templates before app/main.py

Date: 2026-12-30

## Status

Accepted

Amends [0074](0074-declare-the-core-of-the-http-server-before-the-route-files.md)

## Context

ADR 0074 lets the route files translate before `app/main.py`. `Server` has no fields until
the port of `app/main.py` adds them. A route that needs a dependency of the server takes
it from the request context or from a package, or writes a `TODO(port)`.

Most routes of `app/admin.py` render a page. The original calls
`templates.render_template`, which uses the Jinja environment of the module
`app/templates.py`. In the port, the templates are a value: `templates.Load` returns a
`*templates.Templates` ([0076](0076-compose-each-page-from-templates-with-typed-data.md)).
A package variable would be new global state (`STYLE.md`, rule 2.4). A `TODO(port)` in
each route would stop the tests of the pages.

## Decision

`Server` gets its first field now: `Templates *templates.Templates`, the template set that
the routes render. The port of `app/admin.py` adds it. The port of `app/main.py` sets it
when it makes the server, and adds the other fields.

## Consequences

- The routes of `app/admin.py`, `app/indieauth.py` and `app/micropub.py` render their
  pages with `s.Templates.RenderTemplate`.
- A test makes a server with the embedded templates: `&web.Server{Templates: t}`.
- The other dependencies of the server stay as ADR 0074 says.
