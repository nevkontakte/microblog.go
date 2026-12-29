# 81. Keep the route table in a package of its own

Date: 2026-12-28

## Status

Accepted

## Context

The original makes the URL of a route from the name of the route. A template calls
`url_for("json_feed")`, and Starlette finds the path in the routes of the FastAPI app. The
layout and the header make 19 URLs in this way, and other templates make more.

The rulebook put the route table in `internal/web/main.go`, and `Server.urlFor` was to
read it. But `internal/web` imports `internal/templates`, so a template cannot use a
function of `internal/web`. ADR 0076 says that a URL of `url_for` is a field or a method
of the data type of the template. That method needs the route table.

The original has 72 routes in `app/main.py`, `app/admin.py`, `app/indieauth.py`,
`app/micropub.py` and `app/webmentions.py`. The paths of 71 routes are constants. The path
of `index` is `/`, or `/notes` when a custom page replaces the homepage.

## Decision

- The package `internal/route` holds the table: the name and the path pattern of each
  route of the original. A script read the table from the decorators of the original.
- A name is a constant of the type `route.Name`, as `route.JSONFeed`, with the name of the
  function of the original as its value, as `"json_feed"`. The compiler finds a wrong
  name.
- `route.Path` is `url_path_for`, and `route.URL` is `request.url_for`. They panic for a
  name or for parameters that do not agree with the table. These are defects of the
  caller, as `NoMatchFound` is in the original.
- `internal/web` and `internal/templates` import `internal/route`. The port of
  `app/main.py` gets the path of each route from the table when it adds the route. This PR
  removes `Server.urlFor`.

## Consequences

- One table gives the paths to the router and to the URLs. A path changes in one place.
- The port of a route must use the name of its constant. A route that is not in the table
  has no URL.
- The paths of the table are in the syntax of Starlette (`/o/{public_id}`). The port of
  `app/main.py` changes them to the syntax of `net/http` when it adds the routes.
- The table does not include the mounts `/static` and `/custom_emoji`. The templates make
  these URLs from `BASE_URL`, as in the original.
