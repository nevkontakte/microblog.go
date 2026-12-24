// Library port, no Python file (SOURCE `-`): the SQLite formats of SQLAlchemy 1.4.48
// (rulebook §2, "Formats on disk").

package database

import (
	"bytes"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"time"

	"github.com/nevkontakte/microblog.go/internal/config"
)

// This file has the codecs for the formats that SQLAlchemy 1.4 writes (rulebook §2,
// "Formats on disk"). Enums, bools and ints scan directly with database/sql, so they
// have no scanner here.

// timeLayout is the datetime text that SQLAlchemy writes: always six fraction digits,
// with trailing zeros. The original writes every datetime through SQLAlchemy, and no
// column has a server default, so the database has only this form.
const timeLayout = "2006-01-02 15:04:05.000000"

// toDB converts a query argument to the value that SQLAlchemy writes, where the default
// of database/sql and the driver differs:
//
//   - A time becomes SQLAlchemy's text in UTC. The driver writes
//     "2006-01-02 15:04:05.999999999-07:00". The original converts every time to UTC
//     before it stores it (now, parse_isoformat), and SQLAlchemy drops the zone.
//   - A map or a slice becomes its JSON text, as in a JSON column. database/sql refuses
//     them. A nil map or slice becomes SQL NULL.
//   - A pointer is followed, so that a *time.Time also becomes SQLAlchemy's text. A nil
//     pointer becomes SQL NULL.
//
// Other values go to database/sql unchanged. The defaults of database/sql and the driver
// match SQLAlchemy: an enum (a named string type) becomes its string, and a bool becomes
// 1 or 0. database/sql calls the Value method of a driver.Valuer, such as a Duration.
func toDB(v any) (any, error) {
	switch x := v.(type) {
	case nil:
		return nil, nil
	case time.Time:
		return x.UTC().Format(timeLayout), nil
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Pointer:
		if rv.IsNil() {
			return nil, nil
		}
		return toDB(rv.Elem().Interface())
	case reflect.Map, reflect.Slice:
		if rv.IsNil() {
			return nil, nil
		}
		if rv.Kind() == reflect.Slice && rv.Type().Elem().Kind() == reflect.Uint8 {
			return v, nil
		}
		return encodeJSON(v)
	}
	return v, nil
}

// encodeJSON writes compact JSON with sorted keys, without HTML escaping.
func encodeJSON(v any) (string, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return "", fmt.Errorf("encode JSON: %w", err)
	}
	return string(bytes.TrimSuffix(buf.Bytes(), []byte("\n"))), nil
}

// text returns the text of a column value.
func text(src any) (string, error) {
	switch x := src.(type) {
	case string:
		return x, nil
	case []byte:
		return string(x), nil
	}
	return "", fmt.Errorf("cannot read %T as text", src)
}

// parseTime reads a datetime column in UTC, as the original reads it (as_utc). For a
// column that is declared DATETIME, the driver gives a time.Time, which it parses in UTC
// with the DSN of Init. For any other column, it gives the text.
func parseTime(src any) (time.Time, error) {
	if t, ok := src.(time.Time); ok {
		return t, nil
	}
	s, err := text(src)
	if err != nil {
		return time.Time{}, err
	}
	t, err := time.Parse(timeLayout, s)
	if err != nil {
		return time.Time{}, fmt.Errorf("parse datetime: %w", err)
	}
	return t, nil
}

type timeScanner struct{ dst *time.Time }

func (s timeScanner) Scan(src any) error {
	t, err := parseTime(src)
	if err != nil {
		return err
	}
	*s.dst = t
	return nil
}

// Time scans a datetime column that is not NULL into dst.
func Time(dst *time.Time) sql.Scanner { return timeScanner{dst} }

type nullTimeScanner struct{ dst **time.Time }

func (s nullTimeScanner) Scan(src any) error {
	if src == nil {
		*s.dst = nil
		return nil
	}
	t, err := parseTime(src)
	if err != nil {
		return err
	}
	*s.dst = &t
	return nil
}

// NullTime scans a datetime column into dst. NULL gives nil.
func NullTime(dst **time.Time) sql.Scanner { return nullTimeScanner{dst} }

type jsonScanner struct{ dst any }

func (s jsonScanner) Scan(src any) error {
	// json.Unmarshal keeps the keys of a map that it decodes into, so a reused dst would
	// keep the values of the previous row.
	reflect.ValueOf(s.dst).Elem().SetZero()
	if src == nil {
		return nil
	}
	data, err := text(src)
	if err != nil {
		return err
	}
	if err := json.Unmarshal([]byte(data), s.dst); err != nil {
		return fmt.Errorf("decode JSON: %w", err)
	}
	return nil
}

// JSON scans a JSON column into dst, which is a non-nil pointer. SQL NULL and the JSON
// value null give the zero value.
func JSON(dst any) sql.Scanner { return jsonScanner{dst} }

// Duration is a duration that an integer column stores as a number of units, for example
// Duration[config.Seconds]. It implements driver.Valuer and sql.Scanner.
type Duration[U config.Unit] struct{ time.Duration }

// Value returns the duration as an integer number of units. It returns an error when the
// duration is not a whole number of units, because the column cannot store the rest.
func (d Duration[U]) Value() (driver.Value, error) {
	var u U
	if d.Duration%u.Size() != 0 {
		return nil, fmt.Errorf("store %v: not a whole number of %T", d.Duration, u)
	}
	return int64(d.Duration / u.Size()), nil
}

// Scan reads an integer number of units. A time.Duration holds about 292 years, so a
// larger value is an error.
func (d *Duration[U]) Scan(src any) error {
	n, ok := src.(int64)
	if !ok {
		return fmt.Errorf("scan duration: %T is not an integer", src)
	}
	var u U
	unit := int64(u.Size())
	if n > math.MaxInt64/unit || n < math.MinInt64/unit {
		return fmt.Errorf("scan duration: %d is too large", n)
	}
	d.Duration = time.Duration(n * unit)
	return nil
}

// PORT STATUS: confidence=high todos=0
