// The data types of the admin pages and of the notifications (ADR 0076). No file of the
// original: they hold the arguments that the routes of app/admin.py give to
// render_template.

package templates

import (
	"fmt"
	"html/template"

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

// AdminProfilePage is the data of "admin_profile.html", the admin page of a saved actor
// with their posts and shares. The route is GET /admin/profile.
type AdminProfilePage struct {
	Layout

	// Actor is the actor of the "actor_id" query parameter. It is never nil, because the
	// route gives a 404 for an unknown actor.
	Actor *app.Actor
	// ActorsMetadata holds the relations of Actor, by the ID of the actor.
	ActorsMetadata app.ActorsMetadata
	// InboxObjects are the objects of Actor, the newest first. The route gives 20 at most,
	// of the types "Note", "Article", "Video", "Page" and "Announce". Each one must have
	// its actor loaded. An "Announce" must have the object that it shares loaded: an inbox
	// object with its actor, or an outbox object with its attachments. It can be empty.
	InboxObjects []*app.InboxObject
	// NextCursor is the "cursor" query parameter of the next page, or "" when there is no
	// next page.
	NextCursor string
}

// DetailedActor is display_actor(actor, actors_metadata, with_details=True). Actor must
// not be nil.
func (p AdminProfilePage) DetailedActor() ActorBox {
	box := p.ActorBox(p.Actor, p.ActorsMetadata)
	box.WithDetails = true
	return box
}

// SharedBox returns the box of the object that the activity announce shares. That object
// can be an *app.InboxObject or an *app.OutboxObject. SharedBox returns nil when announce
// has no such object, or when the object is not loaded. Then the page shows no box, as in
// the original.
func (p AdminProfilePage) SharedBox(announce *app.InboxObject) *ObjectBox {
	shared := announce.RelatesToAnyboxObject()
	if shared == nil {
		return nil
	}
	box := p.ObjectBox(shared)
	return &box
}

// SeeMoreURL returns the target of the "See more" link: a query with the "actor_id"
// parameter of the request and NextCursor. The link is relative to the page. The original
// writes request.url._path before the query, but the URL of Starlette has no such
// attribute, so Jinja writes "".
//
// The type is template.URL, because html/template takes the ":" of an actor ID as the end
// of a scheme and drops the link. The value starts with "?", so it cannot have a scheme.
func (p AdminProfilePage) SeeMoreURL() template.URL {
	// BUG(port): as in the original, the values are not encoded, so an ID with & or #
	// breaks the link.
	return template.URL("?actor_id=" + p.queryParam("actor_id") + "&cursor=" + p.NextCursor)
}

// AdminDirectMessagesPage is the data of "admin_direct_messages.html", the list of the
// threads of direct messages. The route is GET /admin/direct_messages.
type AdminDirectMessagesPage struct {
	Layout

	// Threads are the threads, the one with the newest message first. It can be empty.
	Threads []DirectMessageThread
}

// DirectMessageThread is one thread of AdminDirectMessagesPage. The original also gives
// the page the counts and the dates of the thread (convo). The page does not use them, so
// this type leaves them out.
type DirectMessageThread struct {
	// Object is the last message of the thread. It is never nil. An inbox object must have
	// its actor loaded, and an outbox object must have its attachments loaded.
	Object app.AnyboxObject
	// Actors are the actors of the other servers in the thread. When nobody answered a
	// message of the local actor, they are the actors that the message mentions. It can be
	// empty.
	Actors []*app.Actor
}

// PORT STATUS: confidence=high todos=0
