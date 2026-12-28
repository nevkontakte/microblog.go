// Translated from app/lookup.py.

// Package lookup finds the actor or the object that a search query names: a URL or the
// handle of an account.
package lookup

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"golang.org/x/net/html"
	"willnorris.com/go/microformats"

	"github.com/nevkontakte/microblog.go/internal/app"
	"github.com/nevkontakte/microblog.go/internal/database"
	"github.com/nevkontakte/microblog.go/internal/webfinger"
)

// Lookup finds the actor or the object that query names. query is a URL, or the handle of
// an account as "@user@host" or "user@host". Lookup ignores the space around it.
//
// When err is nil, one of actor and object is not nil: actor when the query names an
// actor, object in all other cases. For a Create activity, object is the object of the
// activity.
//
// It returns an *app.NotAnObjectError when WebFinger gives no actor URL for a handle, and
// when the document at the URL is not an ActivityPub object and links to none. It wraps
// the errors of webfinger.GetActorURL, app.Fetch, app.NewRemoteActor, app.GetObject and
// app.RemoteObjectFromRawObject, and it returns an error when the object has no type.
//
// TODO(port): the original returns "Actor | RemoteObject", and the rulebook has no
// translation for a union. Are two results, of which one is nil, correct?
func Lookup(
	ctx context.Context, dbSession *database.Session, query string,
) (actor app.BaseActor, object *app.RemoteObject, err error) {
	query = strings.TrimSpace(query)
	// re.match finds a match only at the start of the text.
	match := app.MentionRegex.FindStringIndex("@" + query)
	if strings.HasPrefix(query, "@") || match != nil && match[0] == 0 {
		actorURL, err := webfinger.GetActorURL(ctx, query)
		if err != nil {
			return nil, nil, fmt.Errorf("resolve the handle %s for the lookup: %w", query, err)
		}
		query = actorURL

		if query == "" {
			return nil, nil, &app.NotAnObjectError{URL: query}
		}
	}

	apObj, err := app.Fetch(ctx, query, nil, false)
	if err != nil {
		var notAnObjectError *app.NotAnObjectError
		if !errors.As(err, &notAnObjectError) {
			return nil, nil, fmt.Errorf("fetch the looked up URL %s: %w", query, err)
		}
		resp := notAnObjectError.Resp
		if resp == nil {
			return nil, nil, &app.NotAnObjectError{URL: query}
		}

		var alternateObj app.RawObject
		if strings.HasPrefix(resp.Header.Get("Content-Type"), "text/html") {
			// TODO(port): the "alternates" of mf2py also have the <area> elements, and each
			// link of a repeated URL with its own type. This library keeps the type of the
			// first link of a URL only. Is this difference acceptable?
			// html5lib, the parser of mf2py, parses the content of <noscript> as elements.
			doc, err := html.ParseWithOptions(
				strings.NewReader(resp.Text()), html.ParseOptionEnableScripting(false))
			if err != nil {
				return nil, nil, fmt.Errorf("parse the HTML of the looked up URL %s: %w", query, err)
			}
			data := microformats.ParseNode(doc, nil)
			for _, alternateURL := range data.Rels["alternate"] {
				if data.RelURLs[alternateURL].Type == "application/activity+json" {
					alternateObj, err = app.Fetch(ctx, alternateURL, nil, false)
					if err != nil {
						return nil, nil, fmt.Errorf("fetch the alternate %s: %w", alternateURL, err)
					}
				}
			}
		}

		if len(alternateObj) == 0 {
			return nil, nil, fmt.Errorf("find an ActivityPub alternate of %s: %w", query, notAnObjectError)
		}
		apObj = alternateObj
	}

	rawType, ok := apObj["type"]
	if !ok {
		// BUG(port): a document without a "type" is a KeyError in the original.
		return nil, nil, fmt.Errorf("No type in %v", apObj)
	}
	apTypes := app.AsList(rawType)
	if len(apTypes) == 0 {
		// BUG(port): an empty "type" list is an IndexError in the original.
		return nil, nil, fmt.Errorf("Empty type list in %v", apObj)
	}

	// A first type that is not a string is equal to no name of a type.
	apType, ok := apTypes[0].(string)
	if ok && slices.Contains(app.ActorTypes, apType) {
		remoteActor, err := app.NewRemoteActor(ctx, apObj, nil)
		if err != nil {
			return nil, nil, fmt.Errorf("make the actor of %s: %w", query, err)
		}
		return remoteActor, nil, nil
	}

	// Some software return objects wrapped in a Create activity (like python-federation)
	if apType == "Create" {
		apObj, err = app.GetObject(ctx, apObj)
		if err != nil {
			return nil, nil, fmt.Errorf("get the object of the Create activity %s: %w", query, err)
		}
	}

	remoteObject, err := app.RemoteObjectFromRawObject(ctx, apObj, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("make the object of %s: %w", query, err)
	}
	return nil, remoteObject, nil
}

// PORT STATUS: confidence=medium todos=2
