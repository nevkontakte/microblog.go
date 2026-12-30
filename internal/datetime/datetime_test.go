package datetime_test

import (
	"testing"
	"time"

	"github.com/nevkontakte/microblog.go/internal/datetime"
)

func TestParseIsoformat(t *testing.T) {
	// Probe: `parse_isoformat(s).isoformat()` with TZ=UTC, in Python 3.11. Python leaves
	// out a zero fraction, the test always writes six digits. An empty `want` stands for
	// a ValueError of Python.
	tests := []struct{ name, in, want string }{
		{"Z", "2024-01-02T03:04:05Z", "2024-01-02T03:04:05.000000+00:00"},
		{"offset with colon", "2024-01-02T03:04:05+05:30", "2024-01-01T21:34:05.000000+00:00"},
		{"offset without colon", "2024-01-02T03:04:05-0530", "2024-01-02T08:34:05.000000+00:00"},
		{"offset of hours", "2024-01-02T03:04:05+05", "2024-01-01T22:04:05.000000+00:00"},
		{"no zone is UTC", "2024-01-02T03:04:05", "2024-01-02T03:04:05.000000+00:00"},
		{"fraction of 1 digit", "2024-01-02T03:04:05.1Z", "2024-01-02T03:04:05.100000+00:00"},
		{"fraction of 3 digits", "2024-01-02T03:04:05.123Z", "2024-01-02T03:04:05.123000+00:00"},
		{"fraction of 6 digits", "2024-01-02T03:04:05.123456Z", "2024-01-02T03:04:05.123456+00:00"},
		{"fraction of 10 digits is truncated", "2024-01-02T03:04:05.1234567890Z", "2024-01-02T03:04:05.123456+00:00"},
		{"fraction of 7 digits is truncated, not rounded", "2024-01-02T03:04:05.1234569Z", "2024-01-02T03:04:05.123456+00:00"},
		{"space separator", "2024-01-02 03:04:05Z", "2024-01-02T03:04:05.000000+00:00"},
		{"space separator with offset", "2024-01-02 03:04:05+02:00", "2024-01-02T01:04:05.000000+00:00"},
		{"space separator without zone", "2024-01-02 03:04", "2024-01-02T03:04:00.000000+00:00"},
		{"date only", "2024-01-02", "2024-01-02T00:00:00.000000+00:00"},
		{"no seconds", "2024-01-02T03:04Z", "2024-01-02T03:04:00.000000+00:00"},
		{"no seconds, offset without colon", "2024-01-02T03:04+0200", "2024-01-02T01:04:00.000000+00:00"},
		{"leap day", "2024-02-29T00:00:00Z", "2024-02-29T00:00:00.000000+00:00"},

		{"day out of range", "2024-02-30T00:00:00Z", ""},
		// Probe: isoparse(s).astimezone(timezone.utc) raises for year 0 (ValueError) and for an
		// offset that moves the time out of the years 1 to 9999 (OverflowError).
		{"year 0", "0000-01-01T00:00:00Z", ""},
		{"before year 1 in UTC", "0001-01-01T00:00:00+01:00", ""},
		{"after year 9999 in UTC", "9999-12-31T23:59:59-01:00", ""},
		{"no leap day", "2023-02-29", ""},
		{"offset of one digit", "2024-01-02 03:04+2:00", ""},
		{"seconds out of range", "2024-01-02T03:04:60Z", ""},
		{"space before the zone", "2024-01-02T03:04:05 Z", ""},
		{"not a date", "not a date", ""},
		{"empty", "", ""},

		// Known and accepted difference (ADR 0038): for "2024-01-02 3:04" Python
		// raises a ValueError, and the port accepts a one-digit hour, as time.Parse does.
		// The test asserts the behavior of the port.
		{"one-digit hour (differs from Python)", "2024-01-02 3:04", "2024-01-02T03:04:00.000000+00:00"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := datetime.ParseIsoformat(tt.in)
			if tt.want == "" {
				if err == nil {
					t.Errorf("want: datetime.ParseIsoformat(%q) returns an error; got: %v", tt.in, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("want: datetime.ParseIsoformat(%q) returns no error; got: %v", tt.in, err)
			}
			if s := got.Format("2006-01-02T15:04:05.000000-07:00"); s != tt.want {
				t.Errorf("want: datetime.ParseIsoformat(%q) returns %s; got: %s", tt.in, tt.want, s)
			}
			if got.Location() != time.UTC {
				t.Errorf("want: datetime.ParseIsoformat(%q) returns the zone UTC; got: %v", tt.in, got.Location())
			}
		})
	}
}

func TestIsoformat(t *testing.T) {
	// The expected values are datetime.datetime(2024, 1, 2, 3, 4, 5, us).isoformat().
	tests := []struct {
		name  string
		nanos int
		want  string
	}{
		{name: "no fraction", want: "2024-01-02T03:04:05"},
		// A datetime of Python has no unit below the microsecond.
		{name: "less than one microsecond", nanos: 999, want: "2024-01-02T03:04:05"},
		{name: "microseconds with final zeros", nanos: 120_000_000, want: "2024-01-02T03:04:05.120000"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dt := time.Date(2024, time.January, 2, 3, 4, 5, tt.nanos, time.UTC)
			if got := datetime.Isoformat(dt); got != tt.want {
				t.Errorf("want: datetime.Isoformat(%v) returns %q; got: %q", dt, tt.want, got)
			}
		})
	}
}

func TestAsUTC(t *testing.T) {
	// Probe: `as_utc(dt).isoformat()`, with `dt = datetime(2024, 1, 2, 3, 4, 5, 6, tzinfo=...)`.
	// It keeps the fields and replaces the zone, so the instant changes.
	tests := []struct {
		name string
		zone *time.Location
		want string
	}{
		{"UTC", time.UTC, "2024-01-02T03:04:05.000006+00:00"},
		{"zone east of UTC (+05:00)", time.FixedZone("", 5*3600), "2024-01-02T03:04:05.000006+00:00"},
		{"zone west of UTC (-03:30)", time.FixedZone("", -(3*3600 + 1800)), "2024-01-02T03:04:05.000006+00:00"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := datetime.AsUTC(time.Date(2024, 1, 2, 3, 4, 5, 6000, tt.zone))
			if s := got.Format("2006-01-02T15:04:05.000000-07:00"); s != tt.want {
				t.Errorf("want: datetime.AsUTC() returns %s; got: %s", tt.want, s)
			}
			if got.Location() != time.UTC {
				t.Errorf("want: datetime.AsUTC() returns the zone UTC; got: %v", got.Location())
			}
		})
	}
}
