package pillow_test

import (
	"image"
	"image/color"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/nevkontakte/microblog.go/internal/pillow"
)

// The files of testdata and the expected values come from Pillow 9.5.0
// (testdata/README.md).

// testFile returns the content of a file of testdata.
func testFile(t testing.TB, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("want: os.ReadFile() reads testdata/%s; got: %v", name, err)
	}
	return data
}

func TestOpen(t *testing.T) {
	// The channels differ, so that a swap of the channels shows.
	orange := color.NRGBA{200, 120, 40, 255}
	white := color.NRGBA{255, 255, 255, 255}
	type result struct {
		Format  string
		Size    image.Point
		Bilevel bool
		Pixel   color.NRGBA // The first pixel.
	}
	size := image.Pt(3, 2)
	tests := []struct {
		file string
		want result
	}{
		{"color.png", result{"png", size, false, orange}},
		// JPEG is lossy. Pillow decodes the same color.
		{"color.jpg", result{"jpeg", size, false, color.NRGBA{201, 120, 41, 255}}},
		{"color.gif", result{"gif", size, false, orange}},
		{"color.bmp", result{"bmp", size, false, orange}},
		{"color.tif", result{"tiff", size, false, orange}},
		{"color.webp", result{"webp", size, false, orange}},
		// The color of a transparent pixel stays.
		{"transparent.webp", result{"webp", size, false, color.NRGBA{10, 20, 30, 0}}},
		{"bilevel.png", result{"png", size, true, white}},
		{"bilevel.tif", result{"tiff", size, true, white}},
		{"bilevel_trns.png", result{"png", size, true, white}},
	}
	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			img, format, err := pillow.Open(testFile(t, tt.file))
			if err != nil {
				t.Fatalf("want: Open(%s) returns no error; got: %v", tt.file, err)
			}
			_, bilevel := img.(*pillow.Bilevel)
			pixel := color.NRGBAModel.Convert(img.At(0, 0)).(color.NRGBA)
			if nrgba, ok := img.(*image.NRGBA); ok {
				// The conversion of image/color loses the color of a transparent pixel.
				pixel = nrgba.NRGBAAt(0, 0)
			}
			got := result{format, img.Bounds().Size(), bilevel, pixel}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("Open(%s) returned diff (-want,+got):\n%s", tt.file, diff)
			}
		})
	}
}

func TestOpenRefuses(t *testing.T) {
	tests := []struct {
		name    string
		data    []byte
		wantErr string
	}{
		{"unknown format", []byte("not a picture"), "unknown format"},
		// One pixel more than the limit of Pillow (DecompressionBombError).
		{"too many pixels", testFile(t, "too_large.png"), "the limit is 178956970"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, err := pillow.Open(tt.data)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("want: Open() returns an error with %q; got: %v", tt.wantErr, err)
			}
		})
	}
}

func TestEXIFOrientation(t *testing.T) {
	tests := []struct {
		file, format string
		want         int
	}{
		{"exif6.jpg", "jpeg", 6},
		{"exif3.png", "png", 3},   // The eXIf chunk.
		{"xmp8.png", "png", 8},    // The XMP text.
		{"exif7.webp", "webp", 7}, // The EXIF chunk.
		{"color.jpg", "jpeg", 1},  // None.
		{"color.png", "png", 1},   // None.
	}
	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			if got := pillow.EXIFOrientation(tt.format, testFile(t, tt.file)); got != tt.want {
				t.Errorf("want: EXIFOrientation(%q, %s) returns %d; got: %d", tt.format, tt.file, tt.want, got)
			}
		})
	}
}

func TestTranspose(t *testing.T) {
	// The source is a 3x2 image with the pixels 1 to 6, row by row.
	wide, tall := image.Pt(3, 2), image.Pt(2, 3)
	tests := []struct {
		orientation int
		size        image.Point
		want        []uint8
	}{
		{1, wide, []uint8{1, 2, 3, 4, 5, 6}},
		{2, wide, []uint8{3, 2, 1, 6, 5, 4}},
		{3, wide, []uint8{6, 5, 4, 3, 2, 1}},
		{4, wide, []uint8{4, 5, 6, 1, 2, 3}},
		{5, tall, []uint8{1, 4, 2, 5, 3, 6}},
		{6, tall, []uint8{4, 1, 5, 2, 6, 3}},
		{7, tall, []uint8{6, 3, 5, 2, 4, 1}},
		{8, tall, []uint8{3, 6, 2, 5, 1, 4}},
		{9, wide, []uint8{1, 2, 3, 4, 5, 6}},
	}
	for _, tt := range tests {
		t.Run(strconv.Itoa(tt.orientation), func(t *testing.T) {
			src := &image.Gray{Pix: []uint8{1, 2, 3, 4, 5, 6}, Stride: 3, Rect: image.Rect(0, 0, 3, 2)}

			got := pillow.Transpose(src, tt.orientation)

			want := &image.Gray{Pix: tt.want, Stride: tt.size.X, Rect: image.Rectangle{Max: tt.size}}
			if diff := cmp.Diff(image.Image(want), got); diff != "" {
				t.Errorf("Transpose(%d) returned diff (-want,+got):\n%s", tt.orientation, diff)
			}
		})
	}
}

func TestTransposeKeepsBilevel(t *testing.T) {
	src := &pillow.Bilevel{Gray: image.NewGray(image.Rect(0, 0, 3, 2))}

	got := pillow.Transpose(src, 6)

	want := &pillow.Bilevel{Gray: image.NewGray(image.Rect(0, 0, 2, 3))}
	if diff := cmp.Diff(image.Image(want), got); diff != "" {
		t.Errorf("Transpose(Bilevel, 6) returned diff (-want,+got):\n%s", diff)
	}
}

func TestThumbnailSize(t *testing.T) {
	tests := []struct {
		name       string
		w, h, side int
		want       image.Point
	}{
		{"fits", 100, 80, 100, image.Pt(100, 80)},
		{"wide, floor", 900, 600, 740, image.Pt(740, 493)},
		{"tall, floor", 600, 900, 740, image.Pt(493, 740)},
		{"wide, ceiling", 100, 37, 10, image.Pt(10, 4)},
		{"tall, ceiling", 37, 100, 10, image.Pt(4, 10)},
		{"height at least 1", 1000, 1, 10, image.Pt(10, 1)},
		{"width at least 1", 1, 1000, 10, image.Pt(1, 10)},
		{"square", 101, 101, 100, image.Pt(100, 100)},
		{"tie takes the floor", 133, 200, 100, image.Pt(66, 100)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := pillow.Thumbnail(image.NewGray(image.Rect(0, 0, tt.w, tt.h)), tt.side).Rect.Size()
			if got != tt.want {
				t.Errorf("want: Thumbnail(%dx%d, %d) has the size %v; got: %v",
					tt.w, tt.h, tt.side, tt.want, got)
			}
		})
	}
}

// A bilevel image is resized with the nearest pixel, so it stays black and white.
func TestThumbnailOfBilevel(t *testing.T) {
	img, _, err := pillow.Open(testFile(t, "stripes.png"))
	if err != nil {
		t.Fatalf("want: Open(stripes.png) returns no error; got: %v", err)
	}

	thumbnail := pillow.Thumbnail(img, 4)

	var got []uint8 // The red of each pixel: the image is gray.
	for i := 0; i < len(thumbnail.Pix); i += 4 {
		got = append(got, thumbnail.Pix[i])
	}
	want := []uint8{0, 0, 0, 0, 0, 255, 255, 0, 255, 0, 0, 255}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Thumbnail(stripes.png, 4) returned pixels with diff (-want,+got):\n%s", diff)
	}
}
