// Translated from app/utils/emoji.py.

// Package emoji loads the custom emoji and finds them in a text.
package emoji

import (
	"fmt"
	"mime"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

// EmojiRegex finds an emoji name. Python's \w is [\p{L}\p{N}_] and its \d is \p{Nd}.
var EmojiRegex = regexp.MustCompile(`(:[\p{Nd}\p{L}\p{N}_]+:)`)

// Emojis holds the emoji objects, keyed by file name.
var Emojis = map[string]map[string]any{}

// EmojisByName holds the emoji objects, keyed by name with its colons.
var EmojisByName = map[string]map[string]any{}

// LoadEmojis reads the emoji files of the static directory and of the custom directory.
// It does nothing when it has loaded them before.
func LoadEmojis(rootDir string, baseURL string) error {
	if len(Emojis) > 0 {
		return nil
	}
	dirs := []struct{ dir, path string }{
		{filepath.Join(rootDir, "app", "static", "emoji"), "static/emoji"},
		{filepath.Join(rootDir, "data", "custom_emoji"), "custom_emoji"},
	}
	for _, d := range dirs {
		// Python's iterdir gives the files in an arbitrary order, so the file that wins for
		// two files with one name before the first dot is arbitrary too. ReadDir sorts them
		// by name (ADR 0038).
		entries, err := os.ReadDir(d.dir)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			fileName := entry.Name()
			mt := mime.TypeByExtension(path.Ext(fileName))
			if mt == "" || !strings.HasPrefix(mt, "image/") {
				continue
			}
			name := strings.SplitN(fileName, ".", 2)[0]
			// re.match matches at the start of the text only.
			if loc := EmojiRegex.FindStringIndex(":" + name + ":"); loc == nil || loc[0] != 0 {
				continue
			}
			key := fmt.Sprintf(":%s:", name)
			apEmoji := map[string]any{
				"type":    "Emoji",
				"name":    key,
				"updated": "1970-01-01T00:00:00Z", // XXX: we don't track date
				"id":      fmt.Sprintf("%s/e/%s", baseURL, name),
				"icon": map[string]any{
					"mediaType": mt,
					"type":      "Image",
					"url":       fmt.Sprintf("%s/%s/%s", baseURL, d.path, fileName),
				},
			}
			Emojis[fileName] = apEmoji
			EmojisByName[key] = apEmoji
		}
	}
	return nil
}

// Tags gives the emoji objects of the names in the content, once for each name.
func Tags(content string) []map[string]any {
	tags := []map[string]any{}
	added := map[string]struct{}{}
	for _, e := range EmojiRegex.FindAllString(content, -1) {
		if _, ok := added[e]; ok {
			continue
		}
		if apEmoji, ok := EmojisByName[e]; ok {
			tags = append(tags, apEmoji)
			added[e] = struct{}{}
		}
	}
	return tags
}

// PORT STATUS: confidence=high todos=0
