// Tests of app/uploads.py, translated in uploads.go. The hash of the text file and the
// blurhash come from hashlib.blake2b(data, digest_size=32) and blurhash.encode(f,
// x_components=4, y_components=3) in the Python environment of the original.

package app

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"mime/multipart"
	"net/textproto"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"

	"github.com/nevkontakte/microblog.go/internal/database"
	"github.com/nevkontakte/microblog.go/internal/database/testdb"
	"github.com/nevkontakte/microblog.go/internal/pillow"
)

// setUploadDir gives the test its own empty UploadDir.
func setUploadDir(t testing.TB) {
	t.Helper()
	old := UploadDir
	t.Cleanup(func() { UploadDir = old })
	UploadDir = t.TempDir()
}

// uploadedFile returns the file of a form, as a request gives it.
func uploadedFile(t testing.TB, filename, contentType string, data []byte) *multipart.FileHeader {
	t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	header := textproto.MIMEHeader{}
	header.Set("Content-Disposition", `form-data; name="file"; filename="`+filename+`"`)
	header.Set("Content-Type", contentType)
	part, err := w.CreatePart(header)
	if err != nil {
		t.Fatalf("want: Writer.CreatePart() returns no error; got: %v", err)
	}
	if _, err := part.Write(data); err != nil {
		t.Fatalf("want: the write of the form part returns no error; got: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("want: Writer.Close() returns no error; got: %v", err)
	}
	form, err := multipart.NewReader(&body, w.Boundary()).ReadForm(1 << 20)
	if err != nil {
		t.Fatalf("want: Reader.ReadForm() returns no error; got: %v", err)
	}
	t.Cleanup(func() {
		if err := form.RemoveAll(); err != nil {
			t.Errorf("want: Form.RemoveAll() returns no error; got: %v", err)
		}
	})
	return form.File["file"][0]
}

// saveUpload calls SaveUpload, and stops the test when it fails.
func saveUpload(t testing.TB, s *database.Session, f *multipart.FileHeader) *Upload {
	t.Helper()
	upload, err := SaveUpload(context.Background(), s, f)
	if err != nil {
		t.Fatalf("want: SaveUpload(%s) returns no error; got: %v", f.Filename, err)
	}
	return upload
}

// storedFile returns the content of a file of UploadDir.
func storedFile(t testing.TB, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(UploadDir, name))
	if err != nil {
		t.Fatalf("want: os.ReadFile() reads the upload %s; got: %v", name, err)
	}
	return data
}

// decodedImage decodes a file of UploadDir.
func decodedImage(t testing.TB, name string) (image.Image, string) {
	t.Helper()
	img, format, err := pillow.Open(storedFile(t, name))
	if err != nil {
		t.Fatalf("want: pillow.Open() of the upload %s returns no error; got: %v", name, err)
	}
	return img, format
}

// solidPNG returns a PNG of one color.
func solidPNG(t testing.TB, w, h int, c color.Color) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Rect, image.NewUniform(c), image.Point{}, draw.Src)
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatalf("want: png.Encode() returns no error; got: %v", err)
	}
	return b.Bytes()
}

func TestSaveUploadStoresTheFileAsItIs(t *testing.T) {
	gif, err := os.ReadFile(filepath.Join("..", "pillow", "testdata", "color.gif"))
	if err != nil {
		t.Fatalf("want: os.ReadFile() reads color.gif; got: %v", err)
	}
	tests := []struct {
		name, contentType string
		data              []byte
	}{
		{"not an image", "application/pdf", []byte("%PDF-1.4 not a picture\n")},
		{"GIF", "image/gif", gif},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			testdb.Open(t)
			setUploadDir(t)
			s := newTestSession(t)

			got := saveUpload(t, s, uploadedFile(t, "file", tt.contentType, tt.data))

			want := &Upload{ContentType: tt.contentType, ContentHash: got.ContentHash}
			if diff := cmp.Diff(want, got, cmpopts.IgnoreFields(Upload{}, "ID", "CreatedAt")); diff != "" {
				t.Errorf("SaveUpload() returned diff (-want,+got):\n%s", diff)
			}
			if diff := cmp.Diff(tt.data, storedFile(t, got.ContentHash)); diff != "" {
				t.Errorf("SaveUpload() stored a file with diff (-want,+got):\n%s", diff)
			}
		})
	}
}

func TestSaveUploadNamesTheFileByItsHash(t *testing.T) {
	testdb.Open(t)
	setUploadDir(t)
	const want = "7244e46f617052d33df2f4014795c8d21dc0c310136a0206954acffe7b66029f"

	got := saveUpload(t, newTestSession(t),
		uploadedFile(t, "a.pdf", "application/pdf", []byte("%PDF-1.4 not a picture\n")))

	if got.ContentHash != want {
		t.Errorf("want: SaveUpload() gives the hash %s; got: %s", want, got.ContentHash)
	}
}

func TestSaveUploadImage(t *testing.T) {
	testdb.Open(t)
	setUploadDir(t)
	s := newTestSession(t)
	orange := color.RGBA{200, 100, 50, 255}
	data := solidPNG(t, 900, 600, orange)

	got := saveUpload(t, s, uploadedFile(t, "a.png", "image/png", data))

	blurhash, width, height := "L0M|T9xFfQxF$ifQfQfQfQfQfQfQ", int64(900), int64(600)
	want := &Upload{
		ContentType: "image/png", ContentHash: got.ContentHash, HasThumbnail: true,
		Blurhash: &blurhash, Width: &width, Height: &height,
	}
	if diff := cmp.Diff(want, got, cmpopts.IgnoreFields(Upload{}, "ID", "CreatedAt")); diff != "" {
		t.Errorf("SaveUpload() returned diff (-want,+got):\n%s", diff)
	}
	stored, format := decodedImage(t, got.ContentHash)
	if format != "png" || stored.Bounds() != image.Rect(0, 0, 900, 600) {
		t.Errorf("want: SaveUpload() stores a 900x600 png; got: %s %v", format, stored.Bounds())
	}
	if c := color.RGBAModel.Convert(stored.At(0, 0)); c != orange {
		t.Errorf("want: SaveUpload() stores the color %v; got: %v", orange, c)
	}
	thumbnail, format := decodedImage(t, got.ContentHash+"_resized")
	if format != "webp" || thumbnail.Bounds() != image.Rect(0, 0, 740, 493) {
		t.Errorf("want: SaveUpload() makes a 740x493 webp thumbnail; got: %s %v", format, thumbnail.Bounds())
	}

	// The same bytes again give the saved row, and write nothing.
	if err := os.Remove(filepath.Join(UploadDir, got.ContentHash)); err != nil {
		t.Fatalf("want: os.Remove() of the upload returns no error; got: %v", err)
	}
	again := saveUpload(t, s, uploadedFile(t, "b.png", "image/png", data))
	if diff := cmp.Diff(got, again, cmpopts.IgnoreFields(Upload{}, "CreatedAt")); diff != "" {
		t.Errorf("SaveUpload() of the same bytes returned diff (-want,+got):\n%s", diff)
	}
	if _, err := os.Stat(filepath.Join(UploadDir, got.ContentHash)); !os.IsNotExist(err) {
		t.Errorf("want: SaveUpload() of the same bytes writes no file; got: os.Stat() error %v", err)
	}
}

// The original saves a palette image almost black. The port keeps its colors (rulebook,
// deviation D4).
func TestSaveUploadKeepsThePalette(t *testing.T) {
	testdb.Open(t)
	setUploadDir(t)
	s := newTestSession(t)
	want := []color.RGBA{{200, 100, 50, 255}, {20, 40, 220, 255}}
	img := image.NewPaletted(image.Rect(0, 0, 2, 1), color.Palette{want[0], want[1]})
	img.Pix = []uint8{0, 1}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatalf("want: png.Encode() returns no error; got: %v", err)
	}

	got := saveUpload(t, s, uploadedFile(t, "a.png", "image/png", b.Bytes()))

	stored, _ := decodedImage(t, got.ContentHash)
	var colors []color.RGBA
	for x := range 2 {
		colors = append(colors, color.RGBAModel.Convert(stored.At(x, 0)).(color.RGBA))
	}
	if diff := cmp.Diff(want, colors); diff != "" {
		t.Errorf("SaveUpload() stored colors with diff (-want,+got):\n%s", diff)
	}
}

// The image is turned as its EXIF orientation (6) says, and saved without the EXIF data.
func TestSaveUploadRemovesTheEXIFData(t *testing.T) {
	testdb.Open(t)
	setUploadDir(t)
	data, err := os.ReadFile(filepath.Join("..", "pillow", "testdata", "exif6.jpg"))
	if err != nil {
		t.Fatalf("want: os.ReadFile() reads exif6.jpg; got: %v", err)
	}

	got := saveUpload(t, newTestSession(t), uploadedFile(t, "a.jpg", "image/jpeg", data))

	if got.Width == nil || got.Height == nil || *got.Width != 2 || *got.Height != 3 {
		t.Errorf("want: SaveUpload() of a 3x2 image with orientation 6 gives 2x3; got: %v, %v",
			got.Width, got.Height)
	}
	if bytes.Contains(storedFile(t, got.ContentHash), []byte("Exif")) {
		t.Errorf("want: SaveUpload() stores the image without EXIF data; got: EXIF data")
	}
}

func TestSaveUploadRefusesABadImage(t *testing.T) {
	testdb.Open(t)
	setUploadDir(t)
	f := uploadedFile(t, "a.png", "image/png", []byte("not a picture"))

	if got, err := SaveUpload(context.Background(), newTestSession(t), f); err == nil {
		t.Errorf("want: SaveUpload() of a bad image returns an error; got: %+v", got)
	}
}

func TestUploadToAttachment(t *testing.T) {
	setMediaConfig(t)
	blurhash, width, height := "L0M|T9", int64(900), int64(600)
	url := mediaBaseURL + "/attachments/abc/a.png"
	tests := []struct {
		name    string
		upload  *Upload
		altText string
		want    RawObject
	}{
		{
			"without a blurhash, the name is the file name",
			&Upload{ContentType: "image/png", ContentHash: "abc"},
			"",
			RawObject{"type": "Document", "mediaType": "image/png", "name": "a.png", "url": url},
		},
		{
			"with a blurhash and a text",
			&Upload{
				ContentType: "image/png", ContentHash: "abc",
				Blurhash: &blurhash, Width: &width, Height: &height,
			},
			"a cat",
			RawObject{
				"type": "Document", "mediaType": "image/png", "name": "a cat", "url": url,
				"blurhash": blurhash, "width": 900.0, "height": 600.0,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := UploadToAttachment(tt.upload, "a.png", tt.altText)
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("UploadToAttachment() returned diff (-want,+got):\n%s", diff)
			}
		})
	}
}
