// Tests of codec.go, a library port with no Python file: the SQLite formats of
// SQLAlchemy 1.4.48 (rulebook §2, "Formats on disk").

package database_test

import (
	"context"
	"testing"
	"time"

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
			zone := time.FixedZone("x", 3600)
			for _, arg := range []any{tc.time, tc.time.In(zone), &tc.time} {
				if got := selectText(t, arg); got != tc.text {
					t.Errorf("write %T: got %q, want %q", arg, got, tc.text)
				}
			}
			var got time.Time
			if err := database.Time(&got).Scan(tc.text); err != nil || !got.Equal(tc.time) {
				t.Errorf("read: got %v, %v; want %v", got, err, tc.time)
			}
		})
	}

	var got time.Time
	if err := database.Time(&got).Scan("2024-03-05 07:08:09"); err != nil || !got.Equal(tests[1].time) {
		t.Errorf("read without fraction: got %v, %v", got, err)
	}
	if err := database.Time(&got).Scan("garbage"); err == nil {
		t.Error("read garbage: want an error")
	}
}

func TestNullTimeCodec(t *testing.T) {
	setup(t)
	if got := selectText(t, (*time.Time)(nil)); got != "NULL" {
		t.Errorf("write nil: got %q", got)
	}
	var got *time.Time
	if err := database.NullTime(&got).Scan(nil); err != nil || got != nil {
		t.Errorf("read NULL: got %v, %v", got, err)
	}
	want := time.Date(2024, 3, 5, 7, 8, 9, 12000, time.UTC)
	if err := database.NullTime(&got).Scan("2024-03-05 07:08:09.000012"); err != nil || !got.Equal(want) {
		t.Errorf("read text: got %v, %v", got, err)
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
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := selectText(t, tc.arg); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// The inputs are the texts that json.dumps writes. Probe: json.dumps({"b": 1.0,
// "a": "é<", "c": None}) is `{"b": 1.0, "a": "é<", "c": null}`.
func TestJSONCodec(t *testing.T) {
	tests := []struct {
		name string
		text string
		want map[string]any
	}{
		{"python", `{"b": 1.0, "a": "é<", "c": null}`, map[string]any{"a": "é<", "b": 1.0, "c": nil}},
		{"escaped", `{"a": "é<"}`, map[string]any{"a": "é<"}},
		{"null", `null`, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var got map[string]any
			if err := database.JSON(&got).Scan(tc.text); err != nil {
				t.Fatal(err)
			}
			if len(got) != len(tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
			for k, v := range tc.want {
				if got[k] != v {
					t.Errorf("key %q: got %v, want %v", k, got[k], v)
				}
			}
		})
	}

	var got []string
	if err := database.JSON(&got).Scan(nil); err != nil || got != nil {
		t.Errorf("read NULL: got %v, %v", got, err)
	}
	if err := database.JSON(&got).Scan([]byte(`["a", "b"]`)); err != nil || len(got) != 2 {
		t.Errorf("read bytes: got %v, %v", got, err)
	}
	if err := database.JSON(&got).Scan(`{`); err == nil {
		t.Error("read bad JSON: want an error")
	}
}

func TestJSONRoundTrip(t *testing.T) {
	setup(t)
	in := map[string]any{"a": "é<", "n": []any{1.0, "x"}, "z": nil}
	var got map[string]any
	if err := database.JSON(&got).Scan(selectText(t, in)); err != nil {
		t.Fatal(err)
	}
	if got["a"] != "é<" || got["z"] != nil || len(got["n"].([]any)) != 2 {
		t.Errorf("got %v", got)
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
		t.Fatal(err)
	}
	return got
}
