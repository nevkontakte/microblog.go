// Translated from app/utils/pagination.py.

// Package pagination makes and reads the cursors of the next-page links.
package pagination

import (
	"encoding/base64"
	"fmt"
	"regexp"
	"time"
	"unicode/utf8"
)

// EncodeCursor returns the cursor for val, the time of the last row of a page: the padded
// URL-safe base64 of the text "YYYY-MM-DDTHH:MM:SS.ffffff". The text has no fraction when
// the microseconds of val are 0, and it never has a zone. So val must be in UTC, as the
// database gives it.
func EncodeCursor(val time.Time) string {
	// The layouts are those of Python's datetime.isoformat for a naive value. The cursors
	// are in public links, so old links must continue to work.
	layout := "2006-01-02T15:04:05"
	if val.Nanosecond() >= int(time.Microsecond) {
		layout = "2006-01-02T15:04:05.000000"
	}
	return base64.URLEncoding.EncodeToString([]byte(val.Format(layout)))
}

// cursorTimeRegex matches the text of a cursor. time.Parse alone also accepts a one-digit
// hour, a comma before the fraction and more than 6 fraction digits.
var cursorTimeRegex = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d{1,6})?$`)

// DecodeCursor returns the time of a cursor that EncodeCursor made, in UTC. cursor comes
// from the query of a request. It returns an error when cursor is not padded URL-safe
// base64 of a date and time of the form "YYYY-MM-DDTHH:MM:SS", with an optional fraction
// of the seconds. The empty cursor is also an error.
//
// BUG(port): a bad ?cursor= gives a 500, because no handler catches this error.
func DecodeCursor(cursor string) (time.Time, error) {
	data, err := base64.URLEncoding.DecodeString(cursor)
	if err != nil {
		return time.Time{}, fmt.Errorf("base64.URLEncoding.DecodeString of cursor %q: %w", cursor, err)
	}
	if !utf8.Valid(data) {
		return time.Time{}, fmt.Errorf("decode cursor %q: not UTF-8", cursor)
	}
	if !cursorTimeRegex.Match(data) {
		return time.Time{}, fmt.Errorf(
			"decode cursor %q: not of the form YYYY-MM-DDTHH:MM:SS[.ffffff]", cursor)
	}
	// time.Parse also reads a fraction that the layout does not have.
	val, err := time.Parse("2006-01-02T15:04:05", string(data))
	if err != nil {
		return time.Time{}, fmt.Errorf("time.Parse of cursor %q: %w", cursor, err)
	}
	// Python keeps the microseconds only.
	return val.Truncate(time.Microsecond), nil
}

// PORT STATUS: confidence=high todos=0
