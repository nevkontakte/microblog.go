// Translated from app/utils/datetime.py.

// Package datetime has the time helpers of the original.
package datetime

import (
	"fmt"
	"time"
)

// isoLayouts are the forms that the callers of ParseIsoformat receive (see the
// inventory row of parse_isoformat): a date, then optionally a T or a space, the time
// with or without seconds, and an optional zone. time.Parse also reads a fraction of
// the seconds of any length.
var isoLayouts = []string{
	"2006-01-02T15:04:05Z07:00",
	"2006-01-02T15:04:05-0700",
	"2006-01-02T15:04:05-07",
	"2006-01-02T15:04:05",
	"2006-01-02T15:04Z07:00",
	"2006-01-02T15:04-0700",
	"2006-01-02T15:04-07",
	"2006-01-02T15:04",
	"2006-01-02 15:04:05Z07:00",
	"2006-01-02 15:04:05-0700",
	"2006-01-02 15:04:05-07",
	"2006-01-02 15:04:05",
	"2006-01-02 15:04Z07:00",
	"2006-01-02 15:04-0700",
	"2006-01-02 15:04-07",
	"2006-01-02 15:04",
	"2006-01-02",
}

// ParseIsoformat parses an ISO 8601 date-time and returns it in UTC. A value without a
// zone is UTC. Python keeps the microseconds and truncates the rest of the fraction.
func ParseIsoformat(isodate string) (time.Time, error) {
	for _, layout := range isoLayouts {
		t, err := time.Parse(layout, isodate)
		if err != nil {
			continue
		}
		// Python's datetime has the years 1 to 9999 only, before and after the change to UTC.
		if utc := t.UTC(); t.Year() < 1 || utc.Year() < 1 || utc.Year() > 9999 {
			return time.Time{}, fmt.Errorf("date value out of range: %q", isodate)
		}
		return t.UTC().Truncate(time.Microsecond), nil
	}
	return time.Time{}, fmt.Errorf("invalid isoformat string: %q", isodate)
}

// Isoformat is datetime.isoformat() of Python for a time without a zone, as
// "2006-01-02T15:04:05". It adds 6 digits of microseconds only when they are not 0. It
// drops the nanoseconds below one microsecond, and it does not write the zone of dt. So dt
// must be in UTC, as the database gives it.
func Isoformat(dt time.Time) string {
	layout := "2006-01-02T15:04:05"
	if dt.Nanosecond() >= int(time.Microsecond) {
		layout = "2006-01-02T15:04:05.000000"
	}
	return dt.Format(layout)
}

// Now returns the current time in UTC.
func Now() time.Time {
	return time.Now().UTC()
}

// AsUTC gives dt the UTC zone without a change of its fields.
func AsUTC(dt time.Time) time.Time {
	y, mo, d := dt.Date()
	h, mi, s := dt.Clock()
	return time.Date(y, mo, d, h, mi, s, dt.Nanosecond(), time.UTC)
}

// PORT STATUS: confidence=high todos=0
