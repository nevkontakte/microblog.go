// Tests of codec.go, a library port with no Python file: the SQLite formats of
// SQLAlchemy 1.4.48 (rulebook §2, "Formats on disk").

package database_test

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/nevkontakte/microblog.go/internal/config"
	"github.com/nevkontakte/microblog.go/internal/database"
)

type color string

func ptr[T any](v T) *T { return &v }

// The expected texts come from a probe of SQLAlchemy 1.4 on Python 3.11:
// datetime(2024, 3, 5, 7, 8, 9, 12, tzinfo=timezone.utc) is stored as
// "2024-03-05 07:08:09.000012", and with 0 microseconds as "2024-03-05 07:08:09.000000".
func TestTimeCodec(t *testing.T) {
	setup(t)
	tests := []struct {
		name string
		text string
		time time.Time
	}{
		{"micros", "2024-03-05 07:08:09.000012", time.Date(2024, 3, 5, 7, 8, 9, 12000, time.UTC)},
		{"no micros", "2024-03-05 07:08:09.000000", time.Date(2024, 3, 5, 7, 8, 9, 0, time.UTC)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			args := []any{tc.time, tc.time.In(time.FixedZone("x", 3600)), &tc.time}
			for _, arg := range args {
				if got := selectText(t, arg); got != tc.text {
					t.Errorf("want: the session writes %v (%T) as %q; got: %q", arg, arg, tc.text, got)
				}
			}
			var got time.Time
			if err := database.Time(&got).Scan(tc.text); err != nil || !got.Equal(tc.time) {
				t.Errorf("want: database.Time().Scan(%q) reads %v; got: %v, error %v", tc.text, tc.time, got, err)
			}
		})
	}

	var got time.Time
	if err := database.Time(&got).Scan("garbage"); err == nil {
		t.Error(`want: database.Time().Scan("garbage") returns an error; got: no error`)
	}
}

func TestNullTimeCodec(t *testing.T) {
	setup(t)
	if got := selectText(t, (*time.Time)(nil)); got != "NULL" {
		t.Errorf("want: the session writes a nil *time.Time as NULL; got: %q", got)
	}
	var got *time.Time
	if err := database.NullTime(&got).Scan(nil); err != nil || got != nil {
		t.Errorf("want: database.NullTime().Scan(nil) reads nil; got: %v, error %v", got, err)
	}
	want := time.Date(2024, 3, 5, 7, 8, 9, 12000, time.UTC)
	if err := database.NullTime(&got).Scan("2024-03-05 07:08:09.000012"); err != nil || !got.Equal(want) {
		t.Errorf("want: database.NullTime().Scan() reads %v; got: %v, error %v", want, got, err)
	}
}

func TestToDB(t *testing.T) {
	setup(t)
	tests := []struct {
		name string
		arg  any
		want string
	}{
		{"nil", nil, "NULL"},
		{"enum", color("RED"), "RED"},
		{"enum pointer", ptr(color("RED")), "RED"},
		{"nil pointer", (*string)(nil), "NULL"},
		{"string", "a", "a"},
		{"bool true", true, "1"},
		{"bool false", false, "0"},
		{"int", 42, "42"},
		{"bytes", []byte("abc"), "abc"},
		{"nil map", map[string]any(nil), "NULL"},
		{"nil slice", []string(nil), "NULL"},
		{"empty slice", []string{}, "[]"},
		{"map", map[string]any{"b": 1, "a": "é<&", "c": nil}, `{"a":"é<&","b":1,"c":null}`},
		{"slice", []any{1.5, "x", map[string]any{"k": true}}, `[1.5,"x",{"k":true}]`},
		{"map pointer", &map[string]any{"a": 1}, `{"a":1}`},
		{"map of bytes", map[string]uint8{"a": 1}, `{"a":1}`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := selectText(t, tc.arg); got != tc.want {
				t.Errorf("want: the session writes %#v as %q; got: %q", tc.arg, tc.want, got)
			}
		})
	}
}

// The original stores IndieAuthAccessToken.expires_in as an integer of seconds: 3600 for
// one hour (indieauth.py).
func TestDurationCodec(t *testing.T) {
	setup(t)
	if got := selectText(t, database.Duration[config.Seconds]{time.Hour}); got != "3600" {
		t.Errorf("want: the session writes a Duration[config.Seconds] of 1h as %q; got: %q", "3600", got)
	}
	var got database.Duration[config.Seconds]
	if err := got.Scan(int64(3600)); err != nil || got.Duration != time.Hour {
		t.Errorf("want: Duration[config.Seconds].Scan(3600) reads 1h; got: %v, error %v", got.Duration, err)
	}
	if err := got.Scan("3600"); err == nil {
		t.Error(`want: Duration[config.Seconds].Scan("3600") returns an error; got: no error`)
	}
	if err := got.Scan(int64(math.MaxInt64)); err == nil {
		t.Error("want: Duration[config.Seconds].Scan(MaxInt64) returns an error; got: no error")
	}
	half := database.Duration[config.Seconds]{1500 * time.Millisecond}
	if _, err := half.Value(); err == nil {
		t.Error("want: Duration[config.Seconds]{1.5s}.Value() returns an error; got: no error")
	}
}

// The inputs are the texts that json.dumps writes. Probe: json.dumps({"b": 1.0,
// "a": "é<", "c": None}) is `{"b": 1.0, "a": "\u00e9<", "c": null}`: ASCII only, with
// the separators ", " and ": ".
func TestJSONCodec(t *testing.T) {
	tests := []struct {
		name string
		text string
		want map[string]any
	}{
		{"python", `{"b": 1.0, "a": "\u00e9<", "c": null}`, map[string]any{"a": "é<", "b": 1.0, "c": nil}},
		{"nested", `{"a": "\u2728", "b": [1, 2.0]}`, map[string]any{"a": "✨", "b": []any{1.0, 2.0}}},
		{"null", `null`, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var got map[string]any
			if err := database.JSON(&got).Scan(tc.text); err != nil {
				t.Fatalf("want: database.JSON().Scan(%q) returns no error; got: %v", tc.text, err)
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("database.JSON().Scan(%q) returned diff (-want,+got):\n%s", tc.text, diff)
			}
		})
	}

	var got []string
	if err := database.JSON(&got).Scan(nil); err != nil || got != nil {
		t.Errorf("want: database.JSON().Scan(nil) reads nil; got: %v, error %v", got, err)
	}
	if err := database.JSON(&got).Scan([]byte(`["a", "b"]`)); err != nil || len(got) != 2 {
		t.Errorf(`want: database.JSON().Scan() of bytes reads ["a", "b"]; got: %v, error %v`, got, err)
	}
	if err := database.JSON(&got).Scan(`{`); err == nil {
		t.Error("want: database.JSON().Scan() of bad JSON returns an error; got: no error")
	}

	// A reused destination keeps nothing of the previous row.
	var reused map[string]any
	if err := database.JSON(&reused).Scan(`{"a": 1}`); err != nil {
		t.Fatalf(`want: database.JSON().Scan({"a": 1}) returns no error; got: %v`, err)
	}
	if err := database.JSON(&reused).Scan(nil); err != nil || reused != nil {
		t.Errorf("want: database.JSON().Scan(nil) after a row reads nil; got: %v, error %v", reused, err)
	}
	if err := database.JSON(&reused).Scan(`{"a": 1}`); err != nil {
		t.Fatalf(`want: database.JSON().Scan({"a": 1}) returns no error; got: %v`, err)
	}
	if err := database.JSON(&reused).Scan(`{"b": 2}`); err != nil {
		t.Fatalf(`want: database.JSON().Scan({"b": 2}) returns no error; got: %v`, err)
	}
	if diff := cmp.Diff(map[string]any{"b": 2.0}, reused); diff != "" {
		t.Errorf(`database.JSON().Scan({"b": 2}) after {"a": 1} returned diff (-want,+got):\n%s`, diff)
	}
}

func TestJSONRoundTrip(t *testing.T) {
	setup(t)
	in := map[string]any{"a": "é<", "n": []any{1.0, "x"}, "z": nil}
	var got map[string]any
	text := selectText(t, in)
	if err := database.JSON(&got).Scan(text); err != nil {
		t.Fatalf("want: database.JSON().Scan(%q) returns no error; got: %v", text, err)
	}
	if diff := cmp.Diff(in, got); diff != "" {
		t.Errorf("database.JSON().Scan() of the written JSON returned diff (-want,+got):\n%s", diff)
	}
}

// selectText sends arg through the session and returns the text that SQLite stores.
func selectText(t *testing.T, arg any) string {
	t.Helper()
	var got string
	s := database.NewSession()
	defer s.Close()
	err := s.QueryRow(context.Background(), []any{&got},
		"SELECT COALESCE(CAST(? AS TEXT), 'NULL')", arg)
	if err != nil {
		t.Fatalf("want: Session.QueryRow() selects %#v as text with no error; got: %v", arg, err)
	}
	return got
}
