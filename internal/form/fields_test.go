package form_test

import (
	"bytes"
	"errors"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"

	"github.com/nevkontakte/microblog.go/internal/form"
	"github.com/nevkontakte/microblog.go/internal/httperror"
)

// postRequest returns a POST of body with the content type contentType.
func postRequest(target, contentType, body string) *http.Request {
	r := httptest.NewRequest(http.MethodPost, target, strings.NewReader(body))
	r.Header.Set("Content-Type", contentType)
	return r
}

func TestParse(t *testing.T) {
	var multipartBody bytes.Buffer
	mw := multipart.NewWriter(&multipartBody)
	if err := mw.WriteField("name", "from the body"); err != nil {
		t.Fatalf("want: multipart.Writer.WriteField() returns no error; got: %v", err)
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("want: multipart.Writer.Close() returns no error; got: %v", err)
	}
	const urlEncoded = "application/x-www-form-urlencoded"
	fromBody := url.Values{"name": {"from the body"}}

	tests := []struct {
		name        string
		query       string
		contentType string
		body        string
		want        url.Values
	}{
		{"URL-encoded body", "", urlEncoded, "name=from+the+body", fromBody},
		{"multipart body", "", mw.FormDataContentType(), multipartBody.String(), fromBody},
		{"body of another type", "", "application/json", `{"name": "x"}`, url.Values{}},
		{"query is not a field", "?other=1", urlEncoded, "name=from+the+body", fromBody},
		{"invalid query", "?%zz", urlEncoded, "name=from+the+body", fromBody},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := postRequest("/"+tt.query, tt.contentType, tt.body)
			wantQuery := r.URL.RawQuery

			if err := form.Parse(r); err != nil {
				t.Fatalf("want: form.Parse() returns no error; got: %v", err)
			}

			if diff := cmp.Diff(tt.want, r.PostForm); diff != "" {
				t.Errorf("form.Parse() r.PostForm returned diff (-want,+got):\n%s", diff)
			}
			if r.URL.RawQuery != wantQuery {
				t.Errorf("want: form.Parse() keeps the query %q; got: %q",
					wantQuery, r.URL.RawQuery)
			}
		})
	}
}

func TestParseInvalidBody(t *testing.T) {
	// A multipart body without a part.
	r := postRequest("/", "multipart/form-data; boundary=x", "not a part")

	err := form.Parse(r)

	serverErr, ok := errors.AsType[*httperror.ServerError](err)
	if !ok {
		t.Fatalf("want: form.Parse() returns a *httperror.ServerError; got: %v", err)
	}
	want := &httperror.ServerError{
		Status: http.StatusBadRequest,
		Detail: "There was an error parsing the body",
	}
	if diff := cmp.Diff(want, serverErr); diff != "" {
		t.Errorf("form.Parse() error returned diff (-want,+got):\n%s", diff)
	}
}

func TestParseFields(t *testing.T) {
	r := postRequest("/", "application/x-www-form-urlencoded", "name=a&name=b")

	fields := form.ParseFields(r)
	got := fields.Required("name")

	if err := fields.Err(); err != nil {
		t.Fatalf("want: Fields.Err() after form.ParseFields() returns no error; got: %v", err)
	}
	if want := "b"; got != want {
		t.Errorf("want: Fields.Required(%q) returns %q; got: %q", "name", want, got)
	}
}

func TestParseFieldsInvalidBody(t *testing.T) {
	// A multipart body without a part.
	r := postRequest("/", "multipart/form-data; boundary=x", "not a part")

	fields := form.ParseFields(r)
	// The missing field adds no error after the error of the parse.
	fields.Required("name")
	err := fields.Err()

	serverErr, ok := errors.AsType[*httperror.ServerError](err)
	if !ok {
		t.Fatalf("want: Fields.Err() after form.ParseFields() returns a "+
			"*httperror.ServerError; got: %v", err)
	}
	if want := http.StatusBadRequest; serverErr.Status != want {
		t.Errorf("want: Fields.Err() returns the status %d; got: %d", want, serverErr.Status)
	}
}

func TestLast(t *testing.T) {
	tests := []struct {
		name   string
		values url.Values
		want   string
	}{
		{"repeated key", url.Values{"k": {"first", "last"}}, "last"},
		{"missing key", url.Values{}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := form.Last(tt.values, "k"); got != tt.want {
				t.Errorf("want: form.Last(%v, \"k\") returns %q; got: %q",
					tt.values, tt.want, got)
			}
		})
	}
}

// checkFieldErrors checks that err is a *form.ValidationError with the errors of want, or
// nil when want is empty.
func checkFieldErrors(t testing.TB, err error, want ...form.FieldError) {
	t.Helper()
	if len(want) == 0 {
		if err != nil {
			t.Errorf("want: Fields.Err() returns nil; got: %v", err)
		}
		return
	}
	validationErr, ok := errors.AsType[*form.ValidationError](err)
	if !ok {
		t.Fatalf("want: Fields.Err() returns a *form.ValidationError; got: %v", err)
	}
	if diff := cmp.Diff(want, validationErr.Errors); diff != "" {
		t.Errorf("Fields.Err() errors returned diff (-want,+got):\n%s", diff)
	}
}

// bodyError returns the FieldError of the form field name.
func bodyError(name, msg, errorType string) form.FieldError {
	return form.FieldError{Loc: []any{"body", name}, Msg: msg, Type: errorType}
}

// The table tests the paths of RequiredInt, not strconv.ParseInt.
func TestFieldsRequiredInt(t *testing.T) {
	missing := []form.FieldError{bodyError("n", "field required", "value_error.missing")}
	invalid := []form.FieldError{
		bodyError("n", "value is not a valid integer", "type_error.integer"),
	}
	tests := []struct {
		name       string
		value      string
		want       int64
		wantErrors []form.FieldError
	}{
		{"digits", "42", 42, nil},
		{"missing", "", 0, missing},
		// int() of Python accepts this value. See the godoc of RequiredInt.
		{"underscore between digits", "1_000", 0, invalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fields := form.NewFields(url.Values{"n": {tt.value}})

			got := fields.RequiredInt("n")

			// The number of an invalid value is not used.
			if tt.wantErrors == nil && got != tt.want {
				t.Errorf("want: Fields.RequiredInt() of %q returns %d; got: %d",
					tt.value, tt.want, got)
			}
			checkFieldErrors(t, fields.Err(), tt.wantErrors...)
		})
	}
}

// The values are the values of a bool field of pydantic 1.10.
func TestFieldsBool(t *testing.T) {
	invalid := []form.FieldError{
		bodyError("b", "value could not be parsed to a boolean", "type_error.bool"),
	}
	type testCase struct {
		value      string
		def        bool
		want       bool
		wantErrors []form.FieldError
	}
	tests := []testCase{
		{value: "", def: true, want: true},
		{value: "OFF", def: true, want: false},
		{value: "Yes", def: false, want: true},
		{value: "2", def: true, want: true, wantErrors: invalid},
		// pydantic does not remove the space.
		{value: " true", def: false, want: false, wantErrors: invalid},
	}
	for _, value := range []string{"0", "off", "f", "false", "n", "no"} {
		tests = append(tests, testCase{value: value, def: true, want: false})
	}
	for _, value := range []string{"1", "on", "t", "true", "y", "yes"} {
		tests = append(tests, testCase{value: value, def: false, want: true})
	}
	for _, tt := range tests {
		t.Run(tt.value, func(t *testing.T) {
			fields := form.NewFields(url.Values{"b": {tt.value}})

			got := fields.Bool("b", tt.def)

			if got != tt.want {
				t.Errorf("want: Fields.Bool(%q, %v) of %q returns %v; got: %v",
					"b", tt.def, tt.value, tt.want, got)
			}
			checkFieldErrors(t, fields.Err(), tt.wantErrors...)
		})
	}
}

func TestFieldsStrings(t *testing.T) {
	fields := form.NewFields(url.Values{
		"repeated": {"first", "last"},
		"empty":    {""},
	})

	got := []string{
		fields.Required("repeated"),
		fields.Optional("repeated"),
		fields.Optional("missing"),
		fields.Required("empty"),
		fields.Required("missing"),
	}

	if diff := cmp.Diff([]string{"last", "last", "", "", ""}, got); diff != "" {
		t.Errorf("Fields.Required() and Fields.Optional() returned diff (-want,+got):\n%s", diff)
	}
	// The errors are in the order of the reads. An optional field adds none.
	checkFieldErrors(t, fields.Err(),
		bodyError("empty", "field required", "value_error.missing"),
		bodyError("missing", "field required", "value_error.missing"))
}

func TestFieldsUploads(t *testing.T) {
	textError := form.FieldError{
		Loc:  []any{"body", "files", 0},
		Msg:  "Expected UploadFile, received: <class 'str'>",
		Type: "value_error",
	}
	// A part is a part of the field "files" of a multipart body. A part with a nil filename
	// is a text value.
	type part struct {
		filename *string
		value    string
	}
	tests := []struct {
		name       string
		urlEncoded string
		parts      []part
		wantFiles  []string
		wantErrors []form.FieldError
	}{
		{name: "files", parts: []part{{new("a.txt"), "a"}, {new("b.txt"), "b"}},
			wantFiles: []string{"a.txt", "b.txt"}},
		{name: "text value", parts: []part{{nil, "abc"}}, wantErrors: []form.FieldError{textError}},
		// Go gives this part as the text value "".
		{name: "empty upload", parts: []part{{new(""), ""}}},
		{name: "empty value of a URL-encoded body", urlEncoded: "files=",
			wantErrors: []form.FieldError{textError}},
		{name: "no field in a URL-encoded body", urlEncoded: "other=1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var body bytes.Buffer
			contentType := "application/x-www-form-urlencoded"
			if tt.urlEncoded != "" {
				body.WriteString(tt.urlEncoded)
			} else {
				writer := multipart.NewWriter(&body)
				for _, p := range tt.parts {
					if p.filename == nil {
						if err := writer.WriteField("files", p.value); err != nil {
							t.Fatalf("want: Writer.WriteField() returns no error; got: %v", err)
						}
						continue
					}
					file, err := writer.CreateFormFile("files", *p.filename)
					if err != nil {
						t.Fatalf("want: Writer.CreateFormFile() returns no error; got: %v", err)
					}
					if _, err := file.Write([]byte(p.value)); err != nil {
						t.Fatalf("want: Write() of the file part returns no error; got: %v", err)
					}
				}
				if err := writer.Close(); err != nil {
					t.Fatalf("want: Writer.Close() returns no error; got: %v", err)
				}
				contentType = writer.FormDataContentType()
			}
			r := httptest.NewRequest(http.MethodPost, "/", &body)
			r.Header.Set("Content-Type", contentType)
			if err := form.Parse(r); err != nil {
				t.Fatalf("want: form.Parse() returns no error; got: %v", err)
			}
			fields := form.NewFields(r.PostForm)

			var files []string
			for _, f := range fields.Uploads(r.MultipartForm, "files") {
				files = append(files, f.Filename)
			}
			var gotErrors []form.FieldError
			if err := fields.Err(); err != nil {
				validationErr, ok := err.(*form.ValidationError)
				if !ok {
					t.Fatalf("want: Fields.Err() returns a *form.ValidationError; got: %v", err)
				}
				gotErrors = validationErr.Errors
			}

			if diff := cmp.Diff(tt.wantFiles, files, cmpopts.EquateEmpty()); diff != "" {
				t.Errorf("Fields.Uploads() returned diff (-want,+got):\n%s", diff)
			}
			if diff := cmp.Diff(tt.wantErrors, gotErrors); diff != "" {
				t.Errorf("Fields.Err() after Fields.Uploads() returned diff (-want,+got):\n%s", diff)
			}
		})
	}
}
