package form_test

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/nevkontakte/microblog.go/internal/form"
)

func TestRemoveFiles(t *testing.T) {
	// mime/multipart makes its temporary files in os.TempDir, which reads TMPDIR.
	tmpDir := t.TempDir()
	t.Setenv("TMPDIR", tmpDir)

	// A file larger than form.MaxMemory goes to a temporary file.
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("upload", "large.bin")
	if err != nil {
		t.Fatalf("multipart.Writer.CreateFormFile: %v", err)
	}
	if _, err := part.Write(make([]byte, form.MaxMemory+1)); err != nil {
		t.Fatalf("write the file part: %v", err)
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("multipart.Writer.Close: %v", err)
	}

	var filesDuringHandler int
	handler := form.RemoveFiles(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(form.MaxMemory); err != nil {
			t.Errorf("r.ParseMultipartForm: %v", err)
			return
		}
		filesDuringHandler = len(readDir(t, tmpDir))
	}))
	r := httptest.NewRequest(http.MethodPost, "/", &body)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	handler.ServeHTTP(httptest.NewRecorder(), r)

	if filesDuringHandler == 0 {
		t.Fatalf("want: r.ParseMultipartForm writes a temporary file in %s; got: no file",
			tmpDir)
	}
	if got := readDir(t, tmpDir); len(got) != 0 {
		t.Errorf("want: form.RemoveFiles removes the temporary files; got: %v", got)
	}
}

// readDir gives the names of the files in dir.
func readDir(t testing.TB, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("os.ReadDir(%q): %v", dir, err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}
