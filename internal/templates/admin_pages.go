// The data types of the admin pages and of the notifications (ADR 0076). No file of the
// original: they hold the arguments that the routes of app/admin.py give to
// render_template.

package templates

import (
	"fmt"

	"github.com/nevkontakte/microblog.go/internal/app"
	"github.com/nevkontakte/microblog.go/internal/route"
)

// AdminStreamPage is the data of "admin_stream.html", the list of the bookmarked objects.
// The route is GET /admin/bookmarks. The route GET /admin/stream uses AdminInboxPage.
type AdminStreamPage struct {
	Layout

	// Stream are the bookmarked objects of the inbox that are not deleted, the newest
	// first. The route gives 20 at most. The page shows the types
	// "Article", "Note", "Video" and "Announce", and skips the others. Each object must
	// have its actor loaded. An "Announce" must have the object that it shares loaded: an
	// inbox object with its actor, or an outbox object with its attachments. The page
	// shows nothing for a share without a loaded object. It can be empty.
	Stream []*app.InboxObject
}

// AdminInboxPage is the data of "admin_inbox.html", the received activities and objects.
// The routes are GET /admin/stream and GET /admin/inbox.
type AdminInboxPage struct {
	Layout

	// Inbox are the rows of the page, the newest first. Each one must have its actor
	// loaded. An "Announce" or a "Like" must also have its related object loaded: an inbox
	// object with its actor, or an outbox object with its attachments. The page shows no
	// box for a related object that is not loaded. When Inbox is empty, the page says that
	// there is nothing to see.
	Inbox []*app.InboxObject
	// ActorsMetadata holds the relations of the actors of the "Follow" rows, by the ID of
	// the actor. It can be nil.
	ActorsMetadata app.ActorsMetadata
	// NextCursor is the pagination cursor of the next page, or "" when there is none.
	NextCursor string
	// ShowFilters adds the menu that filters by type. It is true for GET /admin/inbox and
	// false for GET /admin/stream.
	ShowFilters bool
}

// SeeMoreURL returns the target of the "See more" link. NextCursor must not be "". The
// URL is relative, as "?cursor=…". The original starts it with request.url._path, which
// Starlette 0.19.1 does not have, so Jinja writes "" for it.
func (p AdminInboxPage) SeeMoreURL() string {
	return p.filteredPageURL("", p.NextCursor)
}

// AdminOutboxPage is the data of "admin_outbox.html", the activities and objects of the
// local actor. The route is GET /admin/outbox.
type AdminOutboxPage struct {
	Layout

	// Outbox are the rows of the page, the newest first. Each object must have its
	// attachments loaded. An "Announce" or a "Like" must have its related object loaded:
	// an inbox object with its actor, or an outbox object with its attachments. The page
	// shows no box for a related object that is not loaded. A "Follow" must have
	// RelatesToActor loaded. It can be empty.
	Outbox []*app.OutboxObject
	// ActorsMetadata holds the relations of the followed actors, by the ID of the actor.
	// It can be nil.
	ActorsMetadata app.ActorsMetadata
	// NextCursor is the pagination cursor of the next page, or "" when there is none.
	NextCursor string
}

// FollowedActorBox is display_actor(outbox_object.relates_to_actor, actors_metadata): the
// box of the actor that follow, a "Follow" of the outbox, follows. It returns an error
// when follow has no loaded actor.
func (p AdminOutboxPage) FollowedActorBox(follow *app.OutboxObject) (ActorBox, error) {
	// A nil *app.Actor in an app.BaseActor is not nil, so ActorBox cannot take it.
	if follow.RelatesToActor == nil {
		return ActorBox{}, fmt.Errorf("show the actor of the Follow %s: the actor is not loaded",
			follow.APIDColumn)
	}
	return p.ActorBox(follow.RelatesToActor, p.ActorsMetadata), nil
}

// SeeMoreURL returns the target of the "See more" link. NextCursor must not be "".
func (p AdminOutboxPage) SeeMoreURL() string {
	return p.filteredPageURL(p.URLFor(route.AdminOutbox), p.NextCursor)
}

// filteredPageURL returns the URL of the page at cursor of the list at listURL. It keeps
// the filter_by query parameter of the request.
func (l Layout) filteredPageURL(listURL, cursor string) string {
	// BUG(port): as in ProfileURL, the values are not encoded.
	pageURL := listURL + "?cursor=" + cursor
	if filterBy := l.queryParam("filter_by"); filterBy != "" {
		pageURL += "&filter_by=" + filterBy
	}
	return pageURL
}

// PORT STATUS: confidence=high todos=0
