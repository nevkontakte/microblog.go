package templates_test

import (
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/nevkontakte/microblog.go/internal/app"
	"github.com/nevkontakte/microblog.go/internal/route"
	"github.com/nevkontakte/microblog.go/internal/templates"
)

const remoteObjectID = remoteActorID + "/note"

func TestLayoutRedirectURL(t *testing.T) {
	tests := []struct{ name, fragmentID, want string }{
		{name: "no permalink ID", want: "https://me.example/admin/stream?page=2"},
		{
			name:       "a permalink ID",
			fragmentID: "note-1",
			want:       "https://me.example/admin/stream?page=2#note-1",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			layout := requestLayout(localURL, localURL+"/admin/stream?page=2")

			if got := layout.RedirectURL(tt.fragmentID); got != tt.want {
				t.Errorf("want: Layout.RedirectURL(%q) returns %q; got: %q",
					tt.fragmentID, tt.want, got)
			}
		})
	}
}

func TestLayoutDeleteButton(t *testing.T) {
	const publicID = "abc"
	tests := []struct{ name, target, want string }{
		{
			name:   "the page of the object",
			target: localURL + "/o/abc",
			want:   "https://me.example/",
		},
		{
			name:   "the admin page of the object",
			target: localURL + "/admin/object?ap_id=https://me.example/o/abc",
			want:   "https://me.example/",
		},
		{
			name:   "another page",
			target: localURL + "/admin/stream",
			want:   "https://me.example/admin/stream",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			layout := requestLayout(localURL, tt.target)

			want := templates.PostButton{
				Action:      "https://me.example/admin/actions/delete",
				Class:       "object-delete-form",
				RedirectURL: tt.want,
				Name:        "ap_object_id",
				Value:       localURL + "/o/abc",
				Label:       "delete",
			}

			got := layout.DeleteButton(localURL+"/o/abc", publicID)

			if diff := cmp.Diff(want, got); diff != "" {
				t.Errorf("Layout.DeleteButton() on %q returned diff (-want,+got):\n%s",
					tt.target, diff)
			}
		})
	}
}

func TestPostButton(t *testing.T) {
	const fields = `<input type="hidden" name="csrf_token" value="csrfToken"> ` +
		`<input type="hidden" name="redirect_url" ` +
		`value="https://me.example/admin/stream#note-1"> ` +
		`<input type="hidden" name="ap_object_id" value="https://remote.example/users/alice/note"> `
	tests := []struct {
		name   string
		button func(templates.Layout, string, string) templates.PostButton
		want   string
	}{
		{
			name:   "a form without a class",
			button: templates.Layout.LikeButton,
			want: `<form action="https://me.example/admin/actions/like" method="POST"> ` +
				fields + `<input type="submit" value="like"> </form>`,
		},
		{
			name:   "a form with a class",
			button: templates.Layout.ForceDeleteButton,
			want: `<form action="https://me.example/admin/actions/force_delete" ` +
				`class="object-delete-form" method="POST"> ` +
				fields + `<input type="submit" value="local delete"> </form>`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			layout := requestLayout(localURL, localURL+"/admin/stream")
			layout.CSRFToken = "csrfToken"

			got := renderPart(t, "post_button", tt.button(layout, remoteObjectID, "note-1"))

			checkFragments(t, `Templates.Render("post_button")`, got, []string{tt.want}, nil)
		})
	}
}

func TestGetButton(t *testing.T) {
	layout := requestLayout(localURL, localURL+"/admin/stream")

	got := renderPart(t, "get_button", layout.DMButton("@alice@remote.example"))

	checkFragments(t, `Templates.Render("get_button")`, got, []string{
		`<form action="https://me.example/admin/new" method="GET"> ` +
			`<input type="hidden" name="with_content" value="@alice@remote.example"> ` +
			`<input type="hidden" name="with_visibility" value="DIRECT"> ` +
			`<button type="submit">direct message</button> </form>`,
	}, nil)
}

func TestLayoutBoxFilters(t *testing.T) {
	const (
		likeLink       = `<a href="https://me.example/admin/inbox?filter_by=Like">Like</a>`
		activeLikeLink = `<a href="https://me.example/admin/inbox?filter_by=Like" ` +
			`class="active">Like</a>`
		resetLink = `<a href="https://me.example/admin/inbox">Reset filter</a>`
	)
	tests := []struct {
		name    string
		query   string
		want    []string
		notWant []string
	}{
		{
			name:    "no filter",
			want:    []string{likeLink},
			notWant: []string{"active", "Reset filter"},
		},
		{
			// As in the original, the last value of the parameter wins.
			name:  "a filter",
			query: "?filter_by=Note&filter_by=Like",
			want: []string{
				activeLikeLink,
				`<a href="https://me.example/admin/inbox?filter_by=Note">Note</a>`,
				resetLink,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			layout := requestLayout(localURL, localURL+"/admin/inbox"+tt.query)

			got := renderPart(t, "box_filters", layout.BoxFilters(route.AdminInbox))

			checkFragments(t, `Templates.Render("box_filters")`, got, tt.want, tt.notWant)
		})
	}
}

func TestLayoutActorAction(t *testing.T) {
	// The media proxy keeps a URL of this server, so the page has this URL as it is.
	const iconURL = localURL + "/icon.png"
	const (
		profileLink = `<a href="https://me.example/admin/profile?actor_id=` +
			`https://remote.example/users/alice">`
		name = `Alice <b>A.</b> </a> liked ` +
			`<span title="2024-01-02T03:04:05">`
		icon = `<img class="tiny-actor-icon" src="https://me.example/icon.png" alt="">`
	)
	tests := []struct {
		name     string
		withIcon bool
		want     []string
		notWant  []string
	}{
		{
			name:    "without the icon",
			want:    []string{profileLink + " " + name, "ago</span>"},
			notWant: []string{"<img"},
		},
		{
			name:     "with the icon",
			withIcon: true,
			want:     []string{profileLink + " " + icon + " " + name},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setConfig(t)
			layout := requestLayout(localURL, localURL+"/admin/notifications")
			object := &app.InboxObject{
				APPublishedAtColumn: time.Date(2024, time.January, 2, 3, 4, 5, 0, time.UTC),
				ActorRelation: &app.Actor{
					APIDColumn: remoteActorID,
					ActorObject: app.ActorObject{
						"name": "Alice <b>A.<script>alert(1)</script>",
						"icon": map[string]any{"url": iconURL},
					},
				},
			}

			action, err := layout.ActorAction(object, "liked", tt.withIcon)
			if err != nil {
				t.Fatalf("want: Layout.ActorAction(withIcon=%t) returns no error; got: %v",
					tt.withIcon, err)
			}
			got := renderPart(t, "actor_action", action)

			checkFragments(t, `Templates.Render("actor_action")`, got, tt.want, tt.notWant)
		})
	}
}

func TestLayoutActorActionWithoutTheActor(t *testing.T) {
	layout := requestLayout(localURL, localURL+"/admin/notifications")
	object := &app.InboxObject{APIDColumn: remoteObjectID}

	if got, err := layout.ActorAction(object, "liked", false); err == nil {
		t.Errorf("want: Layout.ActorAction() without the actor returns an error; got: %+v", got)
	}
}
