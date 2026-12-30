package templates_test

import (
	"context"
	"maps"
	"testing"
	"time"

	"github.com/nevkontakte/microblog.go/internal/app"
	"github.com/nevkontakte/microblog.go/internal/templates"
)

const followID = localURL + "/o/follow"

// boxActor gives the remote actor "@alice@remote.example" with the other properties of its
// ActivityPub object from properties.
func boxActor(t testing.TB, properties app.RawObject) *app.RemoteActor {
	t.Helper()
	raw := app.RawObject{"id": remoteActorID, "type": "Person", "preferredUsername": "alice"}
	maps.Copy(raw, properties)
	handle := "@alice@remote.example"
	actor, err := app.NewRemoteActor(context.Background(), raw, &handle)
	if err != nil {
		t.Fatalf("want: app.NewRemoteActor(%v) returns no error; got: %v", raw, err)
	}
	return actor
}

// savedBoxActor gives the actor of boxActor as a saved actor.
func savedBoxActor(t testing.TB, properties app.RawObject) *app.Actor {
	t.Helper()
	remote := boxActor(t, properties)
	handle := remote.Handle()
	return &app.Actor{
		APIDColumn:   remote.APID(),
		ActorObject:  remote.ActorObject,
		APTypeColumn: remote.APType(),
		HandleColumn: &handle,
	}
}

func TestActorBoxActions(t *testing.T) {
	const (
		movedToID = "https://new.example/users/alice"

		follow     = `action="https://me.example/admin/actions/follow"`
		undo       = `action="https://me.example/admin/actions/undo"`
		block      = `action="https://me.example/admin/actions/block"`
		unblock    = `action="https://me.example/admin/actions/unblock"`
		hideShares = `action="https://me.example/admin/actions/hide_announces"`
		showShares = `action="https://me.example/admin/actions/show_announces"`
		profile    = `action="https://me.example/admin/profile"`

		remoteProfile = `class="label-btn">remote profile</a>`
	)
	tests := []struct {
		name     string
		metadata app.ActorMetadata
		// saved makes the actor a saved actor. blocked and hidesShares are its flags.
		saved, blocked, hidesShares bool
		// movedTo is the ID of the actor that the actor moved to, or "".
		movedTo     string
		withDetails bool
		want        []string
		notWant     []string
	}{
		{
			name: "no relation",
			want: []string{
				follow, hideShares,
				`name="with_content" value="@alice@remote.example"`,
			},
			notWant: []string{
				undo, block, unblock, profile, showShares, remoteProfile,
				"follows you", "has moved to", "blocked",
			},
		},
		{
			name: "following",
			metadata: app.ActorMetadata{
				IsFollowing: true, OutboxFollowAPID: new(followID),
			},
			want: []string{
				"<li>already following</li>",
				`value="https://me.example/o/follow"> <input type="submit" value="unfollow">`,
				profile,
			},
			notWant: []string{follow},
		},
		{
			name: "follow request sent",
			metadata: app.ActorMetadata{
				IsFollowRequestSent: true, OutboxFollowAPID: new(followID),
			},
			want: []string{
				"<li>follow request sent</li>",
				`value="https://me.example/o/follow"> <input type="submit" value="undo follow">`,
			},
			notWant: []string{follow, "rejected"},
		},
		{
			name: "follow request rejected",
			metadata: app.ActorMetadata{
				IsFollowRequestSent: true, IsFollowRequestRejected: true,
			},
			want:    []string{"<li>follow request rejected</li>", follow},
			notWant: []string{undo},
		},
		{
			name: "follow request rejected by an actor that blocked the admin",
			metadata: app.ActorMetadata{
				IsFollowRequestSent: true, IsFollowRequestRejected: true,
				HasBlockedLocalActor: true,
			},
			want:    []string{"<li>blocked you</li>", "<li>follow request rejected</li>"},
			notWant: []string{follow},
		},
		{
			name:    "moved to an actor that is not saved",
			movedTo: movedToID,
			want: []string{
				`has moved to <a href="https://me.example/admin/lookup?query=` +
					`https://new.example/users/alice">https://new.example/users/alice</a>`,
			},
			notWant: []string{follow},
		},
		{
			name:    "moved to a saved actor",
			movedTo: movedToID,
			metadata: app.ActorMetadata{MovedTo: &app.Actor{
				APIDColumn:   movedToID,
				HandleColumn: new("@alice@new.example"),
			}},
			want: []string{
				`has moved to <a href="https://me.example/admin/profile?actor_id=` +
					`https://new.example/users/alice">@alice@new.example</a>`,
			},
		},
		{
			name:     "a follower",
			metadata: app.ActorMetadata{IsFollower: true},
			want:     []string{"<li>follows you</li>", profile},
		},
		{
			name:  "a saved actor",
			saved: true,
			want:  []string{block, profile},
			notWant: []string{
				unblock, "<li>blocked</li>",
			},
		},
		{
			name:        "a blocked actor with hidden shares",
			saved:       true,
			blocked:     true,
			hidesShares: true,
			want:        []string{"<li>blocked</li>", unblock, showShares},
			notWant:     []string{block, hideShares},
		},
		{
			name:        "a follower on the profile page",
			saved:       true,
			metadata:    app.ActorMetadata{IsFollower: true},
			withDetails: true,
			want:        []string{"<li>follows you</li>", remoteProfile},
			notWant:     []string{profile},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setConfig(t)
			properties := app.RawObject{}
			if tt.movedTo != "" {
				properties["movedTo"] = tt.movedTo
			}
			var actor app.BaseActor = boxActor(t, properties)
			if tt.saved {
				saved := savedBoxActor(t, properties)
				saved.IsBlocked = tt.blocked
				saved.AreAnnouncesHiddenFromStream = tt.hidesShares
				actor = saved
			}
			layout := requestLayout(localURL, localURL+"/admin/profile")
			layout.IsAdmin = true
			box := layout.ActorBox(actor, app.ActorsMetadata{remoteActorID: tt.metadata})
			box.WithDetails = tt.withDetails

			got := renderPart(t, "actor", box)

			checkFragments(t, `Templates.Render("actor")`, got, tt.want, tt.notWant)
		})
	}
}

func TestActorBoxWithoutActions(t *testing.T) {
	tests := []struct {
		name     string
		isAdmin  bool
		metadata app.ActorsMetadata
	}{
		{name: "a visitor", metadata: app.ActorsMetadata{remoteActorID: {}}},
		{name: "no metadata of the actor", isAdmin: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setConfig(t)
			layout := requestLayout(localURL, localURL+"/admin/notifications")
			layout.IsAdmin = tt.isAdmin
			box := layout.ActorBox(boxActor(t, nil), tt.metadata)
			box.PendingFollow = &app.Notification{ID: 7}

			got := renderPart(t, "actor", box)

			checkFragments(t, `Templates.Render("actor")`, got,
				[]string{`<div class="actor-handle p-name">@alice@remote.example</div>`},
				[]string{"<nav", "<form"})
		})
	}
}

func TestActorBoxPendingFollow(t *testing.T) {
	const (
		accept = `action="https://me.example/admin/actions/accept_incoming_follow"`
		reject = `action="https://me.example/admin/actions/reject_incoming_follow"`
	)
	tests := []struct {
		name                   string
		isAccepted, isRejected *bool
		want                   []string
		notWant                []string
	}{
		{
			name: "no answer",
			want: []string{
				accept, reject, `name="notification_id" value="7"`,
			},
			notWant: []string{"<li>accepted</li>", "<li>rejected</li>"},
		},
		{
			name:       "accepted",
			isAccepted: new(true),
			want:       []string{"<li>accepted</li>"},
			notWant:    []string{accept, reject, "<li>rejected</li>"},
		},
		{
			// A template takes a pointer to false as true, so the box must read the value.
			name:       "rejected",
			isAccepted: new(false),
			isRejected: new(true),
			want:       []string{"<li>rejected</li>"},
			notWant:    []string{accept, reject, "<li>accepted</li>"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setConfig(t)
			layout := requestLayout(localURL, localURL+"/admin/notifications")
			layout.IsAdmin = true
			box := layout.ActorBox(boxActor(t, nil), app.ActorsMetadata{remoteActorID: {}})
			box.PendingFollow = &app.Notification{
				ID: 7, IsAccepted: tt.isAccepted, IsRejected: tt.isRejected,
			}

			got := renderPart(t, "actor", box)

			checkFragments(t, `Templates.Render("actor")`, got, tt.want, tt.notWant)
		})
	}
}

func TestActorBoxProfileFields(t *testing.T) {
	setConfig(t)
	actor := boxActor(t, app.RawObject{"attachment": []any{
		map[string]any{"type": "PropertyValue", "name": "Website", "value": "<b>my site</b>"},
		// A remote actor can send a "type" that is a list. The original skips the entry.
		map[string]any{"type": []any{"PropertyValue"}, "name": "Listed", "value": "abc"},
	}})
	box := requestLayout(localURL, localURL+"/admin/profile").ActorBox(actor, nil)
	box.WithDetails = true

	got := renderPart(t, "actor", box)

	checkFragments(t, `Templates.Render("actor")`, got, []string{
		`<dl> <dt class="muted" title="Website">Website</dt> <dd><b>my site</b></dd> </dl> ` +
			`<dl> </dl>`,
	}, []string{"Listed"})
}

func TestActorBoxUndoFollowButtonWithoutTheFollowID(t *testing.T) {
	layout := requestLayout(localURL, localURL+"/admin/profile")
	box := layout.ActorBox(boxActor(t, nil),
		app.ActorsMetadata{remoteActorID: {IsFollowing: true}})

	// The original writes None.
	if got := box.UndoFollowButton("unfollow").Value; got != "None" {
		t.Errorf(`want: ActorBox.UndoFollowButton() sends the ID "None"; got: %q`, got)
	}
}

func TestWebmentionReply(t *testing.T) {
	const deleteButton = `action="https://me.example/admin/actions/force_delete_webmention"`
	tests := []struct {
		name    string
		isAdmin bool
		want    []string
		notWant []string
	}{
		{name: "a visitor", notWant: []string{deleteButton}},
		{
			name:    "the admin",
			isAdmin: true,
			want:    []string{deleteButton, `name="webmention_id" value="7"`},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setConfig(t)
			layout := requestLayout(localURL, localURL+"/o/abc")
			layout.IsAdmin = tt.isAdmin
			box := templates.WebmentionReplyBox{
				Layout: layout,
				Reply: &app.WebmentionReply{
					Face: &app.Face{
						URL: "https://remote.example/blog/2024/01/" +
							"a-very-long-title-of-a-reply-to-a-note",
						Name: "Bob",
					},
					PublishedAt:  time.Date(2024, time.January, 2, 3, 4, 5, 6000, time.UTC),
					WebmentionID: 7,
				},
			}

			got := renderPart(t, "webmention_reply", box)

			// The URL is the output of this Python, with url the URL of the face:
			// jinja2.Environment().from_string("{{ s | truncate(64, True) }}").render(s=url)
			want := append([]string{
				`<div class="actor-handle">` +
					`https://remote.example/blog/2024/01/a-very-long-title-of-a-re...</div>`,
				`datetime="2024-01-02T03:04:05" title="2024-01-02T03:04:05"`,
			}, tt.want...)
			checkFragments(t, `Templates.Render("webmention_reply")`, got, want, tt.notWant)
		})
	}
}
