// Library port, no Python file (SOURCE `-`): the SQLite formats of SQLAlchemy 1.4.48
// (rulebook §2, "Formats on disk").

package database

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"reflect"
	"time"
)

// This file has the codecs for the formats that SQLAlchemy 1.4 writes (rulebook §2,
// "Formats on disk"). Enums, bools and ints scan directly with database/sql, so they
// have no scanner here.

// timeLayout is the datetime text of SQLAlchemy: UTC, six fraction digits.
const timeLayout = "2006-01-02 15:04:05.000000"

// readTimeLayout also reads text without a fraction.
const readTimeLayout = "2006-01-02 15:04:05.999999"

// toDB converts a query argument to the value that the driver writes.
//
// A time becomes its text, an enum (a named string type) its string, and a map or a
// slice its JSON text. A nil pointer, map or slice becomes SQL NULL. Other values go to
// the driver unchanged.
func toDB(v any) (any, error) {
	switch x := v.(type) {
	case nil:
		return nil, nil
	case time.Time:
		return x.UTC().Format(timeLayout), nil
	case []byte:
		return x, nil
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Pointer:
		if rv.IsNil() {
			return nil, nil
		}
		return toDB(rv.Elem().Interface())
	case reflect.String:
		return rv.String(), nil
	case reflect.Map, reflect.Slice:
		if rv.IsNil() {
			return nil, nil
		}
		if rv.Type().Elem().Kind() == reflect.Uint8 {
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

// parseTime reads a datetime column. The driver can give a time.Time for a column that
// is declared DATETIME, and text for any other column.
func parseTime(src any) (time.Time, error) {
	if t, ok := src.(time.Time); ok {
		return t.UTC(), nil
	}
	s, err := text(src)
	if err != nil {
		return time.Time{}, err
	}
	t, err := time.Parse(readTimeLayout, s)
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

// JSON scans a JSON column into dst, which is a pointer. SQL NULL and the JSON value
// null leave the zero value.
func JSON(dst any) sql.Scanner { return jsonScanner{dst} }

// PORT STATUS: confidence=high todos=0
