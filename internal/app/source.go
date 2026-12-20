// Translated from app/source.py.

package app

// Hashtagify renders content, a Markdown text, to HTML, with a link for each hashtag and
// each URL. It returns the HTML and the tags of the content: a Hashtag tag for each
// hashtag, and an Emoji tag for each custom emoji. A tag can be in the list more than
// once (see DedupTags).
func Hashtagify(content string) (string, []RawObject) {
	panic("TODO(port): declaration")
}

// DedupTags returns the tags without the tags whose type and name are the same as those
// of an earlier tag. The order of the tags does not change.
func DedupTags(tags []RawObject) []RawObject {
	panic("TODO(port): declaration")
}

// PORT STATUS: confidence=high todos=0 declarations-only
