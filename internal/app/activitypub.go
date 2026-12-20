// Translated from app/activitypub.py.

// Package app is the port of the app package of the original: the ActivityPub objects,
// the actors, the models, the boxes and the code that the web handlers share.
package app

// RawObject is an ActivityPub object as JSON decodes it: a JSON object whose values are
// string, float64, bool, nil, []any or map[string]any.
//
// TODO(port): this declaration comes before the cycle of activitypub.go (rulebook §4),
// because the declarations of actor.go, httpsig.go and source.go use it. The rest of
// app/activitypub.py comes with its translation.
type RawObject map[string]any

// PORT STATUS: confidence=high todos=1
