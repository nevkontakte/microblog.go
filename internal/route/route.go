// Port of the route names of app/main.py, app/admin.py, app/indieauth.py, app/micropub.py
// and app/webmentions.py, and of url_for and url_path_for of Starlette (ADR 0081). No file
// of the original.

// Package route holds the table of the routes: the name and the path of each route. A
// template and a handler make the URL of a route from its name, as url_for does in the
// original.
package route

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/nevkontakte/microblog.go/internal/config"
)

// Name is the name of a route: the name of its function in the original, as "json_feed".
type Name string

const (
	// app/main.py
	Index                    Name = "index"
	Articles                 Name = "articles"
	Followers                Name = "followers"
	Following                Name = "following"
	Outbox                   Name = "outbox"
	PostOutbox               Name = "post_outbox"
	Featured                 Name = "featured"
	OutboxByPublicID         Name = "outbox_by_public_id"
	ArticleBySlug            Name = "article_by_slug"
	OutboxActivityByPublicID Name = "outbox_activity_by_public_id"
	TagByName                Name = "tag_by_name"
	EmojiByName              Name = "emoji_by_name"
	GetInbox                 Name = "get_inbox"
	Inbox                    Name = "inbox"
	GetRemoteFollow          Name = "get_remote_follow"
	PostRemoteFollow         Name = "post_remote_follow"
	RemoteInteraction        Name = "remote_interaction"
	PostRemoteInteraction    Name = "post_remote_interaction"
	WellKnownWebFinger       Name = "wellknown_webfinger"
	WellKnownNodeInfo        Name = "well_known_nodeinfo"
	NodeInfo                 Name = "nodeinfo"
	ServeProxyMedia          Name = "serve_proxy_media"
	ServeProxyMediaResized   Name = "serve_proxy_media_resized"
	ServeAttachment          Name = "serve_attachment"
	ServeAttachmentThumbnail Name = "serve_attachment_thumbnail"
	RobotsFile               Name = "robots_file"
	JSONFeed                 Name = "json_feed"
	RSSFeed                  Name = "rss_feed"
	AtomFeed                 Name = "atom_feed"

	// app/admin.py
	GetLookup                         Name = "get_lookup"
	AdminNew                          Name = "admin_new"
	AdminBookmarks                    Name = "admin_bookmarks"
	AdminStream                       Name = "admin_stream"
	AdminInbox                        Name = "admin_inbox"
	AdminDirectMessages               Name = "admin_direct_messages"
	AdminOutbox                       Name = "admin_outbox"
	GetNotifications                  Name = "get_notifications"
	AdminObject                       Name = "admin_object"
	AdminProfile                      Name = "admin_profile"
	AdminActionsForceDelete           Name = "admin_actions_force_delete"
	AdminActionsForceDeleteWebmention Name = "admin_actions_force_delete_webmention"
	AdminActionsFollow                Name = "admin_actions_follow"
	AdminActionsBlock                 Name = "admin_actions_block"
	AdminActionsUnblock               Name = "admin_actions_unblock"
	AdminActionsHideAnnounces         Name = "admin_actions_hide_announces"
	AdminActionsShowAnnounces         Name = "admin_actions_show_announces"
	AdminActionsDelete                Name = "admin_actions_delete"
	AdminActionsAcceptIncomingFollow  Name = "admin_actions_accept_incoming_follow"
	AdminActionsRejectIncomingFollow  Name = "admin_actions_reject_incoming_follow"
	AdminActionsLike                  Name = "admin_actions_like"
	AdminActionsUndo                  Name = "admin_actions_undo"
	AdminActionsAnnounce              Name = "admin_actions_announce"
	AdminActionsBookmark              Name = "admin_actions_bookmark"
	AdminActionsUnbookmark            Name = "admin_actions_unbookmark"
	AdminActionsPin                   Name = "admin_actions_pin"
	AdminActionsUnpin                 Name = "admin_actions_unpin"
	AdminActionsNew                   Name = "admin_actions_new"
	AdminActionsVote                  Name = "admin_actions_vote"
	Login                             Name = "login"
	LoginValidation                   Name = "login_validation"
	Logout                            Name = "logout"

	// app/indieauth.py
	WellKnownAuthorizationServer   Name = "well_known_authorization_server"
	OAuthRegistrationEndpoint      Name = "oauth_registration_endpoint"
	IndieAuthAuthorizationEndpoint Name = "indieauth_authorization_endpoint"
	IndieAuthFlow                  Name = "indieauth_flow"
	IndieAuthReedemAuthCode        Name = "indieauth_reedem_auth_code"
	IndieAuthTokenEndpoint         Name = "indieauth_token_endpoint"
	IndieAuthRevocationEndpoint    Name = "indieauth_revocation_endpoint"
	OAuthIntrospectionEndpoint     Name = "oauth_introspection_endpoint"

	// app/micropub.py
	MicropubEndpoint     Name = "micropub_endpoint"
	PostMicropubEndpoint Name = "post_micropub_endpoint"

	// app/webmentions.py
	WebmentionEndpoint Name = "webmention_endpoint"
)

// paths holds the path pattern of each route, except Index (see Path). A parameter of a
// pattern is in braces, as Starlette writes it: "/o/{public_id}".
var paths = map[Name]string{
	Articles:                          "/articles",
	Followers:                         "/followers",
	Following:                         "/following",
	Outbox:                            "/outbox",
	PostOutbox:                        "/outbox",
	Featured:                          "/featured",
	OutboxByPublicID:                  "/o/{public_id}",
	ArticleBySlug:                     "/articles/{short_id}/{slug}",
	OutboxActivityByPublicID:          "/o/{public_id}/activity",
	TagByName:                         "/t/{tag}",
	EmojiByName:                       "/e/{name}",
	GetInbox:                          "/inbox",
	Inbox:                             "/inbox",
	GetRemoteFollow:                   "/remote_follow",
	PostRemoteFollow:                  "/remote_follow",
	RemoteInteraction:                 "/remote_interaction",
	PostRemoteInteraction:             "/remote_interaction",
	WellKnownWebFinger:                "/.well-known/webfinger",
	WellKnownNodeInfo:                 "/.well-known/nodeinfo",
	NodeInfo:                          "/nodeinfo",
	ServeProxyMedia:                   "/proxy/media/{exp}/{sig}/{encoded_url}",
	ServeProxyMediaResized:            "/proxy/media/{exp}/{sig}/{encoded_url}/{size}",
	ServeAttachment:                   "/attachments/{content_hash}/{filename}",
	ServeAttachmentThumbnail:          "/attachments/thumbnails/{content_hash}/{filename}",
	RobotsFile:                        "/robots.txt",
	JSONFeed:                          "/feed.json",
	RSSFeed:                           "/feed.rss",
	AtomFeed:                          "/feed.atom",
	GetLookup:                         "/admin/lookup",
	AdminNew:                          "/admin/new",
	AdminBookmarks:                    "/admin/bookmarks",
	AdminStream:                       "/admin/stream",
	AdminInbox:                        "/admin/inbox",
	AdminDirectMessages:               "/admin/direct_messages",
	AdminOutbox:                       "/admin/outbox",
	GetNotifications:                  "/admin/notifications",
	AdminObject:                       "/admin/object",
	AdminProfile:                      "/admin/profile",
	AdminActionsForceDelete:           "/admin/actions/force_delete",
	AdminActionsForceDeleteWebmention: "/admin/actions/force_delete_webmention",
	AdminActionsFollow:                "/admin/actions/follow",
	AdminActionsBlock:                 "/admin/actions/block",
	AdminActionsUnblock:               "/admin/actions/unblock",
	AdminActionsHideAnnounces:         "/admin/actions/hide_announces",
	AdminActionsShowAnnounces:         "/admin/actions/show_announces",
	AdminActionsDelete:                "/admin/actions/delete",
	AdminActionsAcceptIncomingFollow:  "/admin/actions/accept_incoming_follow",
	AdminActionsRejectIncomingFollow:  "/admin/actions/reject_incoming_follow",
	AdminActionsLike:                  "/admin/actions/like",
	AdminActionsUndo:                  "/admin/actions/undo",
	AdminActionsAnnounce:              "/admin/actions/announce",
	AdminActionsBookmark:              "/admin/actions/bookmark",
	AdminActionsUnbookmark:            "/admin/actions/unbookmark",
	AdminActionsPin:                   "/admin/actions/pin",
	AdminActionsUnpin:                 "/admin/actions/unpin",
	AdminActionsNew:                   "/admin/actions/new",
	AdminActionsVote:                  "/admin/actions/vote",
	Login:                             "/admin/login",
	LoginValidation:                   "/admin/login",
	Logout:                            "/admin/logout",
	WellKnownAuthorizationServer:      "/.well-known/oauth-authorization-server",
	OAuthRegistrationEndpoint:         "/oauth/register",
	IndieAuthAuthorizationEndpoint:    "/auth",
	IndieAuthFlow:                     "/admin/indieauth",
	IndieAuthReedemAuthCode:           "/auth",
	IndieAuthTokenEndpoint:            "/token",
	IndieAuthRevocationEndpoint:       "/revoke_token",
	OAuthIntrospectionEndpoint:        "/token_introspection",
	MicropubEndpoint:                  "/micropub",
	PostMicropubEndpoint:              "/micropub",
	WebmentionEndpoint:                "/webmentions",
}

// Path is url_path_for of the original. It returns the path of the route name, with params
// in its pattern. params are pairs of a parameter name and its value: Path(TagByName,
// "tag", "go"). Path quotes each value with url.PathEscape.
//
// The path of Index is the "notes path" of the navigation bar: "/", or "/notes" when a
// custom page replaces the homepage.
//
// Path panics when no route has the name, and when params do not give each parameter of
// the pattern once. Both are defects of the caller, as NoMatchFound is in the original.
func Path(name Name, params ...string) string {
	path, ok := paths[name]
	if name == Index {
		path, ok = config.NavBar.NotesPath, true
	}
	if !ok {
		panic(fmt.Sprintf("route.Path: no route has the name %q", name))
	}
	if len(params)%2 != 0 {
		panic(fmt.Sprintf("route.Path(%q): params %q are not pairs", name, params))
	}
	for i := 0; i < len(params); i += 2 {
		parameter := "{" + params[i] + "}"
		if !strings.Contains(path, parameter) {
			panic(fmt.Sprintf("route.Path(%q): the pattern %q has no parameter %s", name, path, parameter))
		}
		path = strings.Replace(path, parameter, url.PathEscape(params[i+1]), 1)
	}
	if strings.Contains(path, "{") {
		panic(fmt.Sprintf("route.Path(%q): params %q do not give each parameter of the pattern", name, params))
	}
	return path
}

// URL is request.url_for of the original. It returns the absolute URL of the route name:
// the scheme and the host of r, then Path(name, params...). The host is the Host header of
// r, with its port. URL panics as Path does.
func URL(r *http.Request, name Name, params ...string) string {
	return origin(r) + Path(name, params...)
}

// RequestURL is str(request.url) of Starlette. It returns the absolute URL of r: the
// scheme and the host as in URL, then the path and the query of r. r.URL of a server
// request has no scheme and no host, so r.URL.String() gives only the path and the query.
// The path keeps the percent-encoding that the client sent. Starlette decodes it.
func RequestURL(r *http.Request) string {
	return origin(r) + r.URL.RequestURI()
}

// RequestBaseURL is str(request.base_url) of Starlette. It returns the scheme and the host
// of r as in URL, then "/".
func RequestBaseURL(r *http.Request) string {
	return origin(r) + "/"
}

// origin returns the scheme and the host of r, as "https://example.com:8000".
func origin(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	// TODO(port): take the scheme from X-Forwarded-Proto when the port of uvicorn's
	// ProxyHeadersMiddleware trusts the peer (rulebook §2, "ProxyHeaders"). That port
	// decides where the request keeps the scheme.
	return scheme + "://" + r.Host
}

// PORT STATUS: confidence=high todos=1
