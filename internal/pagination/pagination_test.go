package pagination_test

import (
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/nevkontakte/microblog.go/internal/pagination"
)

func TestEncodeCursor(t *testing.T) {
	// The expected values are
	// app.utils.pagination.encode_cursor(datetime.datetime(2021, 2, 3, 4, 5, 6, us)).
	tests := []struct {
		name string
		val  time.Time
		want string
	}{
		{
			name: "no fraction",
			val:  time.Date(2021, time.February, 3, 4, 5, 6, 0, time.UTC),
			want: "MjAyMS0wMi0wM1QwNDowNTowNg==",
		},
		{
			// A datetime of Python has no unit below the microsecond.
			name: "less than one microsecond",
			val:  time.Date(2021, time.February, 3, 4, 5, 6, 999, time.UTC),
			want: "MjAyMS0wMi0wM1QwNDowNTowNg==",
		},
		{
			name: "fraction with final zeros",
			val:  time.Date(2021, time.February, 3, 4, 5, 6, 120_000_000, time.UTC),
			want: "MjAyMS0wMi0wM1QwNDowNTowNi4xMjAwMDA=",
		},
		{
			name: "one microsecond and more",
			val:  time.Date(2021, time.February, 3, 4, 5, 6, 1_999, time.UTC),
			want: "MjAyMS0wMi0wM1QwNDowNTowNi4wMDAwMDE=",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := pagination.EncodeCursor(tt.val); got != tt.want {
				t.Errorf("want: pagination.EncodeCursor(%v) returns %q; got: %q", tt.val, tt.want, got)
			}
		})
	}
}

func TestDecodeCursor(t *testing.T) {
	// The expected values are app.utils.pagination.decode_cursor(cursor).
	tests := []struct {
		name   string
		cursor string
		want   time.Time
	}{
		{
			name:   "no fraction",
			cursor: "MjAyMS0wMi0wM1QwNDowNTowNg==", // 2021-02-03T04:05:06
			want:   time.Date(2021, time.February, 3, 4, 5, 6, 0, time.UTC),
		},
		{
			name:   "fraction of one digit",
			cursor: "MjAyMS0wMi0wM1QwNDowNTowNi41", // 2021-02-03T04:05:06.5
			want:   time.Date(2021, time.February, 3, 4, 5, 6, 500_000_000, time.UTC),
		},
		{
			name:   "fraction of six digits",
			cursor: "MjAyMS0wMi0wM1QwNDowNTowNi4wMDAwMDE=", // 2021-02-03T04:05:06.000001
			want:   time.Date(2021, time.February, 3, 4, 5, 6, 1_000, time.UTC),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := pagination.DecodeCursor(tt.cursor)
			if err != nil {
				t.Fatalf("pagination.DecodeCursor(%q) returned an error: %v", tt.cursor, err)
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("pagination.DecodeCursor(%q) returned diff (-want,+got):\n%s", tt.cursor, diff)
			}
			// cmp.Diff compares the instants only.
			if got.Location() != time.UTC {
				t.Errorf("want: pagination.DecodeCursor(%q) returns a time in UTC; got: %v",
					tt.cursor, got.Location())
			}
		})
	}
}

func TestDecodeCursorError(t *testing.T) {
	// app.utils.pagination.decode_cursor(cursor) also raises for these cursors, unless a
	// comment says that the original accepts one.
	tests := []struct {
		name   string
		cursor string
	}{
		{name: "empty", cursor: ""},
		{name: "no padding", cursor: "MjAyMS0wMi0wM1QwNDowNTowNg"},
		{name: "standard base64 alphabet", cursor: "++//"},
		{name: "not UTF-8", cursor: "__4="},                          // b"\xff\xfe"
		{name: "not a time", cursor: "bm90IGEgZGF0ZQ=="},             // not a date
		{name: "one-digit hour", cursor: "MjAyMS0wMi0wM1Q0OjA1OjA2"}, // 2021-02-03T4:05:06
		{name: "final newline", cursor: "MjAyMS0wMi0wM1QwNDowNTowNgo="},
		// The original accepts the next three. EncodeCursor makes none of them.
		{name: "zone", cursor: "MjAyMS0wMi0wM1QwNDowNTowNlo="},                          // 2021-02-03T04:05:06Z
		{name: "comma before the fraction", cursor: "MjAyMS0wMi0wM1QwNDowNTowNiw1"},     // 2021-02-03T04:05:06,5
		{name: "seven fraction digits", cursor: "MjAyMS0wMi0wM1QwNDowNTowNi4xMjM0NTY3"}, // 2021-02-03T04:05:06.1234567
		{name: "month out of range", cursor: "MjAyMS0xMy0wM1QwNDowNTowNg=="},            // 2021-13-03T04:05:06
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got, err := pagination.DecodeCursor(tt.cursor); err == nil {
				t.Errorf("want: pagination.DecodeCursor(%q) returns an error; got: %v", tt.cursor, got)
			}
		})
	}
}
