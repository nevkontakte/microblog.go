// Translated from app/templates/utils.html.

package templates

import (
	"fmt"
	"html/template"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/nevkontakte/microblog.go/internal/app"
	"github.com/nevkontakte/microblog.go/internal/route"
)

// RequestURL is request.url of the templates: the full URL of the request of the page,
// with its path and query.
func (l Layout) RequestURL() string {
	return route.RequestURL(l.Request)
}

// RedirectURL is the value of the macro embed_redirect_url: the URL where the browser goes
// after a POST. It is RequestURL, then "#" and fragmentID. fragmentID is the HTML id of
// an element of the page, or "" for no fragment.
func (l Layout) RedirectURL(fragmentID string) string {
	if fragmentID == "" {
		return l.RequestURL()
	}
	return l.RequestURL() + "#" + fragmentID
}

// queryParam returns the value of the query parameter name of the request, or "" when the
// request does not have it. The last value wins, as in query_params of Starlette.
func (l Layout) queryParam(name string) string {
	values := l.Request.URL.Query()[name]
	if len(values) == 0 {
		return ""
	}
	return values[len(values)-1]
}

// PostButton is the data of the template "post_button": a form with one button, which
// sends a POST to an action of the admin.
type PostButton struct {
	// Action is the full URL of the action route.
	Action string
	// Class is the class of the form, or "" for no class.
	Class string
	// CSRFToken is the signed token of the form.
	CSRFToken string
	// RedirectURL is where the browser goes after the action, as a full URL.
	RedirectURL string
	// Name and Value are the hidden field that names the subject of the action, as
	// "ap_object_id" and the ID of the object.
	Name, Value string
	// Label is the text of the button.
	Label string
}

// postButton makes the button of the route action. fragmentID is as in RedirectURL.
func (l Layout) postButton(
	action route.Name, class, name, value, label, fragmentID string,
) PostButton {
	return PostButton{
		Action:      l.URLFor(action),
		Class:       class,
		CSRFToken:   l.CSRFToken,
		RedirectURL: l.RedirectURL(fragmentID),
		Name:        name,
		Value:       value,
		Label:       label,
	}
}

// BlockButton is the macro admin_block_button. It returns the button that
// blocks the actor with the ID apActorID.
func (l Layout) BlockButton(apActorID string) PostButton {
	return l.postButton(route.AdminActionsBlock, "", "ap_actor_id", apActorID, "block", "")
}

// UnblockButton is the macro admin_unblock_button. It returns the button that
// unblocks the actor with the ID apActorID.
func (l Layout) UnblockButton(apActorID string) PostButton {
	return l.postButton(route.AdminActionsUnblock, "", "ap_actor_id", apActorID, "unblock", "")
}

// HideSharesButton is the macro admin_hide_shares_button. It returns the button that
// hides the shares of the actor with the ID apActorID.
func (l Layout) HideSharesButton(apActorID string) PostButton {
	return l.postButton(
		route.AdminActionsHideAnnounces, "", "ap_actor_id", apActorID, "hide shares", "")
}

// ShowSharesButton is the macro admin_show_shares_button. It returns the button that
// shows the shares of the actor with the ID apActorID.
func (l Layout) ShowSharesButton(apActorID string) PostButton {
	return l.postButton(
		route.AdminActionsShowAnnounces, "", "ap_actor_id", apActorID, "show shares", "")
}

// FollowButton is the macro admin_follow_button. It returns the button that
// follows the actor with the ID apActorID.
func (l Layout) FollowButton(apActorID string) PostButton {
	return l.postButton(route.AdminActionsFollow, "", "ap_actor_id", apActorID, "follow", "")
}

// AcceptFollowButton is the macro admin_accept_incoming_follow_button. It returns the
// button that accepts the follow request of the notification notificationID.
func (l Layout) AcceptFollowButton(notificationID int64) PostButton {
	id := strconv.FormatInt(notificationID, 10)
	return l.postButton(route.AdminActionsAcceptIncomingFollow, "",
		"notification_id", id, "accept follow", "")
}

// RejectFollowButton is the macro admin_reject_incoming_follow_button. It returns the
// button that rejects the follow request of the notification notificationID.
func (l Layout) RejectFollowButton(notificationID int64) PostButton {
	id := strconv.FormatInt(notificationID, 10)
	return l.postButton(route.AdminActionsRejectIncomingFollow, "",
		"notification_id", id, "reject follow", "")
}

// LikeButton is the macro admin_like_button. It returns the button that
// likes the object with the ID apObjectID. fragmentID is as in RedirectURL.
func (l Layout) LikeButton(apObjectID, fragmentID string) PostButton {
	return l.postButton(
		route.AdminActionsLike, "", "ap_object_id", apObjectID, "like", fragmentID)
}

// BookmarkButton is the macro admin_bookmark_button. It returns the button that
// bookmarks the object with the ID apObjectID. fragmentID is as in RedirectURL.
func (l Layout) BookmarkButton(apObjectID, fragmentID string) PostButton {
	return l.postButton(
		route.AdminActionsBookmark, "", "ap_object_id", apObjectID, "bookmark", fragmentID)
}

// UnbookmarkButton is the macro admin_unbookmark_button. It returns the button that
// removes the bookmark of the object with the ID apObjectID. fragmentID is as in RedirectURL.
func (l Layout) UnbookmarkButton(apObjectID, fragmentID string) PostButton {
	return l.postButton(
		route.AdminActionsUnbookmark, "", "ap_object_id", apObjectID, "unbookmark", fragmentID)
}

// PinButton is the macro admin_pin_button. It returns the button that
// pins the object with the ID apObjectID. fragmentID is as in RedirectURL.
func (l Layout) PinButton(apObjectID, fragmentID string) PostButton {
	return l.postButton(
		route.AdminActionsPin, "", "ap_object_id", apObjectID, "pin", fragmentID)
}

// UnpinButton is the macro admin_unpin_button. It returns the button that
// unpins the object with the ID apObjectID. fragmentID is as in RedirectURL.
func (l Layout) UnpinButton(apObjectID, fragmentID string) PostButton {
	return l.postButton(
		route.AdminActionsUnpin, "", "ap_object_id", apObjectID, "unpin", fragmentID)
}

// ForceDeleteButton is the macro admin_force_delete_button. It returns the button that
// deletes only the local copy of the object with the ID apObjectID. fragmentID is as in
// RedirectURL.
func (l Layout) ForceDeleteButton(apObjectID, fragmentID string) PostButton {
	return l.postButton(
		route.AdminActionsForceDelete, "object-delete-form",
		"ap_object_id", apObjectID, "local delete", fragmentID)
}

// ForceDeleteWebmentionButton is the macro admin_force_delete_webmention_button. It
// returns the button that deletes the Webmention webmentionID. fragmentID is as in
// RedirectURL.
func (l Layout) ForceDeleteWebmentionButton(webmentionID int64, fragmentID string) PostButton {
	return l.postButton(route.AdminActionsForceDeleteWebmention, "object-delete-form",
		"webmention_id", strconv.FormatInt(webmentionID, 10), "local delete", fragmentID)
}

// AnnounceButton is the macro admin_announce_button. It returns the button that
// shares the object with the ID apObjectID. fragmentID is as in RedirectURL.
func (l Layout) AnnounceButton(apObjectID, fragmentID string) PostButton {
	return l.postButton(
		route.AdminActionsAnnounce, "", "ap_object_id", apObjectID, "share", fragmentID)
}

// UndoButton is the macro admin_undo_button. It returns the button that undoes an action
// of the local actor. apObjectID is the ID of the activity of the outbox to undo (a
// Follow, a Like or an Announce), not the ID of its object. label is the text of the
// button, as "unlike", and fragmentID is as in RedirectURL.
func (l Layout) UndoButton(apObjectID, label, fragmentID string) PostButton {
	return l.postButton(route.AdminActionsUndo, "", "ap_object_id", apObjectID, label, fragmentID)
}

// DeleteButton is the macro admin_delete_button. It returns the button that deletes the
// object with the ID apObjectID and the public ID publicID. After the action, the browser
// comes back to this page. When this page is the page of the object, the browser goes to
// the base URL of the request, because the page does not exist after the delete.
func (l Layout) DeleteButton(apObjectID, publicID string) PostButton {
	button := l.postButton(route.AdminActionsDelete, "object-delete-form",
		"ap_object_id", apObjectID, "delete", "")
	path, suffix := l.Request.URL.Path, "/"+publicID
	if strings.HasSuffix(path, suffix) || (path == route.Path(route.AdminObject) &&
		strings.HasSuffix(l.queryParam("ap_id"), suffix)) {
		button.RedirectURL = route.RequestBaseURL(l.Request)
	}
	return button
}

// GetButton is the data of the template "get_button": a form with one button, which sends
// a GET to a page of the admin.
type GetButton struct {
	// Action is the full URL of the page.
	Action string
	// Fields are the hidden fields of the form. They become the query of the URL. The
	// template writes them in the order of their names. Each button of the original has
	// its fields in that order.
	Fields url.Values
	// Label is the text of the button.
	Label string
}

// newPostURL returns the URL of the page where the admin writes a post, under BaseURL.
func (l Layout) newPostURL() string {
	return l.BaseURL + route.Path(route.AdminNew)
}

// ReplyButton is the macro admin_reply_button. It returns the button that starts a reply
// to the object with the ID apObjectID.
func (l Layout) ReplyButton(apObjectID string) GetButton {
	return GetButton{
		Action: l.newPostURL(),
		Fields: url.Values{"in_reply_to": {apObjectID}},
		Label:  "reply",
	}
}

// DMButton is the macro admin_dm_button. It returns the button that starts a direct
// message to the actor with the handle handle, as "@user@host".
func (l Layout) DMButton(handle string) GetButton {
	return GetButton{
		Action: l.newPostURL(),
		Fields: url.Values{
			"with_content":    {handle},
			"with_visibility": {string(app.VisibilityDirect)},
		},
		Label: "direct message",
	}
}

// MentionButton is the macro admin_mention_button. It returns the button that starts a
// post with a mention of the actor with the handle handle, as "@user@host".
func (l Layout) MentionButton(handle string) GetButton {
	return GetButton{
		Action: l.newPostURL(),
		Fields: url.Values{"with_content": {handle}},
		Label:  "mention",
	}
}

// ProfileButton is the macro admin_profile_button. It returns the button that opens the
// admin profile of the actor with the ID apActorID.
func (l Layout) ProfileButton(apActorID string) GetButton {
	return GetButton{
		Action: l.URLFor(route.AdminProfile),
		Fields: url.Values{"actor_id": {apActorID}},
		Label:  "profile",
	}
}

// ExpandButton is the macro admin_expand_button. It returns the button that opens the
// admin page of the object with the ID apObjectID.
func (l Layout) ExpandButton(apObjectID string) GetButton {
	return GetButton{
		Action: l.URLFor(route.AdminObject),
		Fields: url.Values{"ap_id": {apObjectID}},
		Label:  "expand",
	}
}

// BoxFilters is the data of the template "box_filters": the menu that filters a list of
// activities by their type.
type BoxFilters struct {
	// Filters has one link for each type, in the order of the menu.
	Filters []NavLink
	// ResetURL is the URL of the list without a filter, or "" when the request has no
	// filter.
	ResetURL string
}

// BoxFilters is the macro display_box_filters. It returns the menu of the list at the
// route name. The query parameter filter_by of the request selects the active link. It
// panics as URLFor does.
func (l Layout) BoxFilters(name route.Name) BoxFilters {
	listURL, filterBy := l.URLFor(name), l.queryParam("filter_by")
	var filters BoxFilters
	apTypes := []string{"Note", "Article", "Page", "Question", "Like", "Announce", "Follow"}
	for _, apType := range apTypes {
		filters.Filters = append(filters.Filters, NavLink{
			URL:    listURL + "?filter_by=" + apType,
			Text:   apType,
			Active: filterBy == apType,
		})
	}
	if filterBy != "" {
		filters.ResetURL = listURL
	}
	return filters
}

// ProfileURL returns the URL of the admin profile of the actor with the ID apActorID.
func (l Layout) ProfileURL(apActorID string) string {
	// BUG(port): as in the original, the value is not encoded, so an ID with & or # breaks
	// the link.
	return l.URLFor(route.AdminProfile) + "?actor_id=" + apActorID
}

// LookupURL returns the URL of the admin page that looks up query: the ID or the URL of an
// actor or of an object, or the handle of an actor, as @user@example.com.
func (l Layout) LookupURL(query string) string {
	// BUG(port): as in ProfileURL, the value is not encoded.
	return l.URLFor(route.GetLookup) + "?query=" + query
}

// ActorAction is the data of the template "actor_action": a line that says what an actor
// did, and when.
type ActorAction struct {
	// ProfileURL is the URL of the admin profile of the actor.
	ProfileURL string
	// IconURL is the URL of the resized icon of the actor, or "" for no icon.
	IconURL string
	// DisplayName is the display name of the actor, safe for a page.
	DisplayName template.HTML
	// Text says what the actor did, as plain text, as "liked".
	Text string
	// Published is the time of the action.
	Published time.Time
}

// ActorAction is the macro actor_action. It returns the line that says that the actor of
// object did text. withIcon shows the icon of the actor. It returns an error when object
// has no loaded actor, when the name or the icon of the actor cannot be read, and when
// the name cannot be cleaned.
func (l Layout) ActorAction(
	object *app.InboxObject, text string, withIcon bool,
) (ActorAction, error) {
	actor := object.Actor()
	if actor == nil {
		return ActorAction{}, fmt.Errorf("show the action of %s: the actor is not loaded",
			object.APIDColumn)
	}
	// An InboxObject reads the time from its column, so there is always a time.
	published, _, err := object.APPublishedAt()
	if err != nil {
		return ActorAction{}, fmt.Errorf("read the time of %s: %w", object.APIDColumn, err)
	}
	line, err := l.actorActionAt(actor, text, withIcon, published)
	if err != nil {
		return ActorAction{}, fmt.Errorf("show the action of %s: %w", object.APIDColumn, err)
	}
	return line, nil
}

// actorActionAt returns the line that says that actor did text at the time published.
// actor must not be nil. withIcon and the errors are as in ActorAction.
func (l Layout) actorActionAt(
	actor app.BaseActor, text string, withIcon bool, published time.Time,
) (ActorAction, error) {
	name, err := actor.DisplayName()
	if err != nil {
		return ActorAction{}, fmt.Errorf("read the display name of %s: %w", actor.APID(), err)
	}
	cleanName, err := cleanHTML(name, actor)
	if err != nil {
		return ActorAction{}, fmt.Errorf("clean the display name of %s: %w", actor.APID(), err)
	}
	var iconURL string
	if withIcon {
		iconURL, err = actor.ResizedIconURL()
		if err != nil {
			return ActorAction{}, fmt.Errorf("get the icon of %s: %w", actor.APID(), err)
		}
	}
	return ActorAction{
		ProfileURL:  l.ProfileURL(actor.APID()),
		IconURL:     iconURL,
		DisplayName: safe(cleanName),
		Text:        text,
		Published:   published,
	}, nil
}

// WebmentionReplyBox is the data of the template "webmention_reply", the macro
// display_webmention_reply: a reply that a Webmention brought.
type WebmentionReplyBox struct {
	Layout

	// Reply is the reply. It is never nil.
	Reply *app.WebmentionReply
}

// PORT STATUS: confidence=high todos=0
