// Port of the Form(...) parameters of FastAPI 0.78.0 and of the str validators of pydantic
// 1.10 for a form field (rulebook §2, "Forms"). No file of the original.

package form

import (
	"errors"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"

	"github.com/nevkontakte/microblog.go/internal/httperror"
	"github.com/nevkontakte/microblog.go/internal/text"
)

// Parse parses the body of r, as FastAPI does before a route with Form(...) parameters.
// Then r.PostForm holds the fields of the body. A body that is not multipart is parsed as
// URL-encoded, and a body of another type gives no fields. Parse returns an
// *httperror.ServerError with the status 400 when a multipart body does not parse. A
// second call on the same request does nothing.
//
// TODO(port): Go drops a pair of a URL-encoded body that does not decode, and gives no
// error. Examples are "a=%zz" and "a=1;b=2". Starlette keeps the text of such a pair.
//
// Parse does not parse the query of r, so r.Form holds only the fields of the body. Read
// the query with r.URL.Query().
func Parse(r *http.Request) error {
	// ParseMultipartForm parses the query first. It stops at an invalid query, before it
	// reads the body. Starlette parses only the body.
	rawQuery := r.URL.RawQuery
	r.URL.RawQuery = ""
	err := r.ParseMultipartForm(MaxMemory)
	r.URL.RawQuery = rawQuery
	if err != nil && !errors.Is(err, http.ErrNotMultipart) {
		return &httperror.ServerError{
			Status: http.StatusBadRequest,
			Detail: "There was an error parsing the body",
		}
	}
	return nil
}

// Last returns the last value of key in values, or "" when values has no key. It is
// form[key] and query_params[key] of Starlette, which keep the last of repeated keys.
func Last(values url.Values, key string) string {
	all := values[key]
	if len(all) == 0 {
		return ""
	}
	return all[len(all)-1]
}

// Fields reads the fields of a parsed form as the Form(...) parameters of a route. Each
// method reads one field. A missing or invalid field adds a FieldError, and Err returns
// all of them, in the order of the reads. So read the fields in the order of the
// parameters of the original.
type Fields struct {
	values url.Values
	errors []FieldError
	// parseErr is the error of Parse in ParseFields, or nil.
	parseErr error
}

// NewFields returns the Fields of values, usually r.PostForm after Parse.
func NewFields(values url.Values) *Fields {
	return &Fields{values: values}
}

// ParseFields parses the body of r with Parse, and returns the Fields of r.PostForm. When
// the body does not parse, the Fields have no values, and Err returns the error of Parse.
func ParseFields(r *http.Request) *Fields {
	if err := Parse(r); err != nil {
		return &Fields{parseErr: err}
	}
	return NewFields(r.PostForm)
}

// Optional is a parameter `str | None = Form(None)`. It returns the last value of name, or
// "" when the form has none. FastAPI gives None for an empty value too, so "" stands for
// both.
func (f *Fields) Optional(name string) string {
	return Last(f.values, name)
}

// Required is a parameter `str = Form()`. It returns the last value of name. A missing or
// empty value adds the error "field required" and gives "".
func (f *Fields) Required(name string) string {
	value := Last(f.values, name)
	if value == "" {
		f.add(name, "field required", "value_error.missing")
	}
	return value
}

// RequiredInt is a parameter `int = Form()`. It returns the last value of name as an int,
// parsed with strconv.ParseInt. A missing or empty value adds the error "field required".
// Another value that is not an int64 adds the error "value is not a valid integer". Both
// errors give 0.
//
// The original parses with int() of Python, which also allows spaces around the number,
// the digits of all scripts and an "_" between two digits, and has no limit. The forms
// of the admin send an int in a hidden input or a select, so the port does not copy
// int(), as the owner decided in the review.
func (f *Fields) RequiredInt(name string) int64 {
	value := Last(f.values, name)
	if value == "" {
		f.add(name, "field required", "value_error.missing")
		return 0
	}
	n, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		f.add(name, "value is not a valid integer", "type_error.integer")
	}
	return n
}

// Bool is a parameter `bool = Form(def)`. It returns the last value of name as a bool, as
// pydantic parses it. The parse ignores case:
//   - "0", "off", "f", "false", "n" and "no" are false.
//   - "1", "on", "t", "true", "y" and "yes" are true.
//
// A missing or empty value gives def. Another value adds the error "value could not be
// parsed to a boolean", and gives def.
func (f *Fields) Bool(name string, def bool) bool {
	value := Last(f.values, name)
	if value == "" {
		return def
	}
	switch text.PyLower(value) {
	case "0", "off", "f", "false", "n", "no":
		return false
	case "1", "on", "t", "true", "y", "yes":
		return true
	}
	f.add(name, "value could not be parsed to a boolean", "type_error.bool")
	return def
}

// Uploads is a parameter `list[UploadFile] = []`. It returns the files of name in mf, the
// parsed multipart form of the request. mf is nil for a body that is not multipart.
//
// A text value of name adds the error "Expected UploadFile, received: <class 'str'>". Go
// gives a part with an empty file name as the text value "". Such a part is an empty
// upload in a multipart form, and not an error.
//
// TODO(port): the index in the location of the error counts only the text values. FastAPI
// counts all the parts of name.
func (f *Fields) Uploads(mf *multipart.Form, name string) []*multipart.FileHeader {
	for i, value := range f.values[name] {
		if value != "" || mf == nil {
			f.errors = append(f.errors, FieldError{
				Loc:  []any{"body", name, i},
				Msg:  "Expected UploadFile, received: <class 'str'>",
				Type: "value_error",
			})
		}
	}
	if mf == nil {
		return nil
	}
	return mf.File[name]
}

// Err returns the *httperror.ServerError of Parse when the body of ParseFields did not
// parse. Else it returns a *ValidationError with the errors of the reads, or nil when all
// fields are valid.
func (f *Fields) Err() error {
	if f.parseErr != nil {
		return f.parseErr
	}
	if len(f.errors) == 0 {
		return nil
	}
	return &ValidationError{Errors: f.errors}
}

func (f *Fields) add(name, msg, errorType string) {
	f.errors = append(f.errors, FieldError{Loc: []any{"body", name}, Msg: msg, Type: errorType})
}
