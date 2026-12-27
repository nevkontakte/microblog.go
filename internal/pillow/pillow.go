// Package pillow ports the behavior of the Python library Pillow that the original shows
// on the wire or in the stored files: the decoding of an upload, its EXIF orientation,
// the conversion to RGB and the size of a thumbnail (rulebook §1).
package pillow

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"io"
	"math"
	"regexp"

	// Register the formats that Pillow decodes for an upload, for image.Decode.
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"

	"github.com/bep/imagemeta"
	"github.com/kolesa-team/go-webp/v2/webp"
	_ "golang.org/x/image/bmp"
	"golang.org/x/image/draw"
	"golang.org/x/image/riff"
	_ "golang.org/x/image/tiff"
)

// maxPixels is the largest number of pixels of an image that Open decodes: two times
// Image.MAX_IMAGE_PIXELS.
const maxPixels = 2 * (1024 * 1024 * 1024 / 4 / 3)

// Bilevel is an image of the Pillow mode "1": each pixel is black (0) or white (255).
// Open gives it for a 1-bit gray PNG or TIFF, and Transpose keeps it, so that Thumbnail
// resizes it as Pillow does. An encoder that looks at the type of an image needs the
// field Gray.
type Bilevel struct {
	*image.Gray
}

// Open decodes data, an image file, and gives the image and the name of its format, as
// image.Decode does (Image.open). Of an animation, it gives the first frame. The image is
// a *Bilevel for a 1-bit gray PNG or TIFF, which loses the transparent color of the PNG.
// A WebP image is an *image.NRGBA.
//
// It returns an error when the format is unknown, the data is not valid, or the image
// has more than 178956970 pixels (Pillow's DecompressionBombError). It does not decode
// the pixels of such a large image.
func Open(data []byte) (image.Image, string, error) {
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, "", fmt.Errorf("image.DecodeConfig: %w", err)
	}
	if pixels := int64(config.Width) * int64(config.Height); pixels > maxPixels {
		return nil, "", fmt.Errorf("the image has %d pixels, the limit is %d", pixels, maxPixels)
	}
	if format == "webp" {
		img, err := openWebP(data)
		if err != nil {
			return nil, "", fmt.Errorf("openWebP: %w", err)
		}
		return img, format, nil
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, "", fmt.Errorf("image.Decode: %w", err)
	}

	// Pillow opens a gray image with 1 bit for each pixel in the mode "1", and the mode
	// changes the result: Thumbnail resizes such an image with the nearest pixel, not
	// with a bicubic filter, and the mode has no transparent color. Go has no image type
	// for 1 bit: image/png and x/image/tiff decode a 1-bit gray image to an *image.Gray
	// with the values 0 and 255, as they decode an 8-bit one, and DecodeConfig gives
	// color.GrayModel for both. So the bit depth comes from the file.
	var bilevel bool
	switch format {
	case "png":
		// Bytes 24 and 25 of a PNG are its bit depth and its color type (0 is gray).
		bilevel = data[24] == 1 && data[25] == 0
	case "tiff":
		// The default of BitsPerSample is 1. A TIFF with a palette decodes as an
		// *image.Paletted, which is not gray.
		bits, ok := ifd0Tag(format, data, "BitsPerSample", nil)
		_, gray := img.(*image.Gray)
		bilevel = gray && (!ok || bits == 1)
	case "bmp":
		// TODO(port): Pillow opens a BMP with a gray palette without its palette: a 1-bit
		// BMP with black and white in the mode "1", and a 4-bit or 8-bit BMP in the mode
		// "L". image/bmp decodes both as an *image.Paletted, so a caller handles them as
		// palette images. The colors are the same. Only the thumbnail of a 4-bit or 8-bit
		// gray BMP differs: it uses the nearest pixel, not a bicubic filter.
	}
	if !bilevel {
		return img, format, nil
	}
	gray, ok := img.(*image.Gray)
	if !ok { // A PNG with a transparent color decodes with alpha.
		gray = image.NewGray(img.Bounds())
		for y := gray.Rect.Min.Y; y < gray.Rect.Max.Y; y++ {
			for x := gray.Rect.Min.X; x < gray.Rect.Max.X; x++ {
				c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
				gray.SetGray(x, y, color.Gray{c.R})
			}
		}
	}
	return &Bilevel{gray}, format, nil
}

// openWebP decodes the first frame of a WebP file with the colors that Pillow gives: the
// RGB of libwebp, not premultiplied by alpha.
func openWebP(data []byte) (*image.NRGBA, error) {
	// An extended file starts with a VP8X chunk. Byte 20 has its flags.
	extended := len(data) >= 30 && string(data[12:16]) == "VP8X"
	var flags byte
	if extended {
		flags = data[20]
	}

	var img *image.NRGBA
	var err error
	if flags&0x02 != 0 { // An animation.
		img, err = decodeFirstFrame(data)
		if err != nil {
			return nil, fmt.Errorf("decodeFirstFrame: %w", err)
		}
	} else {
		img, err = webp.DecodeInto(bytes.NewReader(data), nil, nil)
		if err != nil {
			return nil, fmt.Errorf("webp.DecodeInto: %w", err)
		}
	}

	// Pillow drops the alpha of an extended file that does not declare it (flag 0x10),
	// also outside of the first frame.
	if extended && flags&0x10 == 0 {
		for i := 3; i < len(img.Pix); i += 4 {
			img.Pix[i] = 0xff
		}
	}
	return img, nil
}

// decodeFirstFrame decodes the first frame of an animated WebP file, and puts it on an
// empty canvas with the size of the animation. data starts with a VP8X chunk.
// webp.DecodeInto does not decode an animation.
func decodeFirstFrame(data []byte) (*image.NRGBA, error) {
	_, chunks, err := riff.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("riff.NewReader: %w", err)
	}
	var frame []byte
	for {
		id, _, chunk, err := chunks.Next()
		if err != nil {
			return nil, fmt.Errorf("find the ANMF chunk: %w", err)
		}
		if id == (riff.FourCC{'A', 'N', 'M', 'F'}) {
			if frame, err = io.ReadAll(chunk); err != nil {
				return nil, fmt.Errorf("read the ANMF chunk: %w", err)
			}
			break
		}
	}
	// The ANMF chunk starts with the position of the frame in units of 2 pixels and its
	// size minus 1, in 24-bit numbers, then a duration and flags. The chunks of a still
	// image follow: "VP8L", or "VP8 " with an optional "ALPH".
	if len(frame) < 16 {
		return nil, errors.New("the ANMF chunk is too short")
	}

	// A still file with an ALPH chunk needs a VP8X chunk, with the alpha flag and the
	// size of the frame.
	still := append([]byte("WEBPVP8X\x0a\x00\x00\x00\x10\x00\x00\x00"), frame[6:12]...)
	still = append(still, frame[16:]...)
	still = append(binary.LittleEndian.AppendUint32([]byte("RIFF"), uint32(len(still))), still...)
	img, err := webp.DecodeInto(bytes.NewReader(still), nil, nil)
	if err != nil {
		return nil, fmt.Errorf("webp.DecodeInto: %w", err)
	}

	u24 := func(b []byte) int { return int(b[0]) | int(b[1])<<8 | int(b[2])<<16 }
	canvas := image.NewNRGBA(image.Rect(0, 0, u24(data[24:])+1, u24(data[27:])+1))
	origin := image.Pt(2*u24(frame[0:]), 2*u24(frame[3:]))
	if !img.Rect.Add(origin).In(canvas.Rect) {
		return nil, errors.New("the first frame is outside of the canvas")
	}
	// Copy the bytes: image/draw can change the color of a transparent pixel.
	for y := range img.Rect.Dy() {
		copy(canvas.Pix[canvas.PixOffset(origin.X, origin.Y+y):], img.Pix[y*img.Stride:][:4*img.Rect.Dx()])
	}
	return canvas, nil
}

// EXIFOrientation gives the EXIF orientation of an image file, as Pillow's getexif reads
// it: the Orientation tag of the EXIF data, or else, for a PNG, the XMP property
// tiff:Orientation. format is the name that image.Decode gives. The values 2 to 8 turn
// the image. It returns 1 when the file has no orientation; a file can also contain a
// value that is not 1 to 8, which does not turn the image. EXIF data that is not valid
// has no orientation.
func EXIFOrientation(format string, data []byte) int {
	var xmp []byte
	var handleXMP func(io.Reader) error
	if format == "png" { // Pillow 9.5 reads XMP only in a PNG.
		// TODO(port): imagemeta does not read two sources of the orientation that Pillow
		// reads in a PNG: the text "Raw profile type exif", and XMP in a tEXt or zTXt
		// chunk. Such a file keeps orientation 1. imagemeta also reads XMP after the
		// pixels when there is an eXIf chunk without the tag; Pillow does not.
		handleXMP = func(r io.Reader) (err error) {
			xmp, err = io.ReadAll(r)
			return err
		}
	}
	if orientation, ok := ifd0Tag(format, data, "Orientation", handleXMP); ok {
		return orientation
	}
	if match := xmpOrientation.FindSubmatch(xmp); match != nil {
		return int(match[1][0] - '0')
	}
	return 1
}

// xmpOrientation is the pattern with which Pillow finds the orientation in XMP.
var xmpOrientation = regexp.MustCompile(`tiff:Orientation(?:="|>)([0-9])`)

// ifd0Tag gives the first value of a tag in the first directory (IFD0) of the EXIF data
// of data, an image file. format is the name that image.Decode gives. name is the name
// of the tag in imagemeta, such as "Orientation". ok is false when the file does not
// have the tag, or the format or the metadata is not one that imagemeta reads. The value
// is 0 when its type is not an unsigned integer. handleXMP, when not nil, reads each XMP
// packet of the file.
func ifd0Tag(format string, data []byte, name string, handleXMP func(io.Reader) error) (value int, ok bool) {
	opts := imagemeta.Options{
		R:         bytes.NewReader(data),
		Sources:   imagemeta.EXIF,
		HandleXMP: handleXMP,
		ShouldHandleTag: func(tag imagemeta.TagInfo) bool {
			return tag.Namespace == "IFD0" && tag.Tag == name
		},
		HandleTag: func(tag imagemeta.TagInfo) error {
			switch v := tag.Value.(type) {
			case uint8:
				value = int(v)
			case uint16:
				value = int(v)
			case uint32:
				value = int(v)
			}
			ok = true
			return imagemeta.ErrStopWalking
		},
	}
	if handleXMP != nil {
		opts.Sources |= imagemeta.XMP
	}
	switch format {
	case "jpeg":
		opts.ImageFormat = imagemeta.JPEG
	case "png":
		opts.ImageFormat = imagemeta.PNG
	case "tiff":
		opts.ImageFormat = imagemeta.TIFF
	case "webp":
		// TODO(port): Pillow also reads an EXIF chunk that starts with "Exif\x00\x00",
		// which some tools write. imagemeta finds no tags in it.
		opts.ImageFormat = imagemeta.WebP
	default:
		return 0, false
	}
	if _, err := imagemeta.Decode(opts); err != nil {
		return 0, false // Metadata that is not valid has no tags.
	}
	return value, ok
}

// Transpose copies the pixels of src into a new image of the same kind, turned as the
// EXIF orientation (1 to 8) says (exif_transpose, Image.new and putdata). A value that is
// not 2 to 8 does not turn the image. 16-bit color becomes 8-bit, as in Pillow. 16-bit
// gray keeps its depth. A *Bilevel stays a *Bilevel.
func Transpose(src image.Image, orientation int) image.Image {
	if bilevel, ok := src.(*Bilevel); ok {
		turned := Transpose(bilevel.Gray, orientation)
		return &Bilevel{turned.(*image.Gray)}
	}

	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	r := image.Rect(0, 0, sw, sh)
	if orientation >= 5 && orientation <= 8 {
		r = image.Rect(0, 0, sh, sw)
	}

	var dst draw.Image
	switch s := src.(type) {
	case *image.Gray:
		dst = image.NewGray(r)
	case *image.Gray16:
		dst = image.NewGray16(r)
	case *image.Paletted:
		dst = image.NewPaletted(r, s.Palette)
	case *image.CMYK:
		dst = image.NewCMYK(r)
	case *image.YCbCr:
		dst = image.NewRGBA(r)
	default:
		dst = image.NewNRGBA(r)
	}

	for y := range sh {
		for x := range sw {
			dx, dy := x, y
			switch orientation {
			case 2: // flip left to right
				dx = sw - 1 - x
			case 3: // rotate 180
				dx, dy = sw-1-x, sh-1-y
			case 4: // flip top to bottom
				dy = sh - 1 - y
			case 5: // transpose
				dx, dy = y, x
			case 6: // rotate 90 clockwise
				dx, dy = sh-1-y, x
			case 7: // transverse
				dx, dy = sh-1-y, sw-1-x
			case 8: // rotate 90 counterclockwise
				dx, dy = y, sw-1-x
			}
			c := src.At(b.Min.X+x, b.Min.Y+y)
			// Take the high bytes. The conversion of image/color changes the color of
			// a transparent pixel.
			if deep, ok := c.(color.NRGBA64); ok {
				c = color.NRGBA{uint8(deep.R >> 8), uint8(deep.G >> 8), uint8(deep.B >> 8), uint8(deep.A >> 8)}
			}
			dst.Set(dx, dy, c)
		}
	}
	return dst
}

// ToNRGBA converts src to 8-bit RGB with alpha, as Pillow's convert does. 16-bit gray is
// clipped to 255, not scaled.
func ToNRGBA(src image.Image) *image.NRGBA {
	b := src.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := range b.Dy() {
		for x := range b.Dx() {
			c := src.At(b.Min.X+x, b.Min.Y+y)
			if gray, ok := c.(color.Gray16); ok {
				c = color.Gray{uint8(min(gray.Y, 0xff))}
			}
			dst.Set(x, y, c)
		}
	}
	return dst
}

// Thumbnail gives src as 8-bit RGB with alpha, made small enough to fit in a square
// with the side size, in pixels (Pillow's thumbnail((size, size))). An image that fits
// keeps its size. A palette image and a *Bilevel are resized with the nearest pixel.
func Thumbnail(src image.Image, size int) *image.NRGBA {
	rgb := ToNRGBA(src)
	w, h := rgb.Rect.Dx(), rgb.Rect.Dy()
	if w <= size && h <= size {
		return rgb
	}

	// Pillow's round_aspect: of the floor and the ceiling of the scaled side, take the
	// one with the smaller error in the aspect ratio. The result is at least 1.
	aspect := float64(w) / float64(h)
	x, y := size, size
	if aspect <= 1 {
		n := float64(size) * aspect
		lo, hi := math.Floor(n), math.Ceil(n)
		if math.Abs(aspect-hi/float64(size)) < math.Abs(aspect-lo/float64(size)) {
			lo = hi
		}
		x = max(int(lo), 1)
	} else {
		n := float64(size) / aspect
		lo, hi := math.Floor(n), math.Ceil(n)
		// Pillow gives the error 0 to the side 0.
		if lo != 0 && math.Abs(aspect-float64(size)/hi) < math.Abs(aspect-float64(size)/lo) {
			lo = hi
		}
		y = max(int(lo), 1)
	}

	// Pillow resizes the modes "P" and "1" with the nearest pixel, others with a bicubic
	// filter.
	var scaler draw.Scaler = draw.CatmullRom
	switch src.(type) {
	case *image.Paletted, *Bilevel:
		scaler = draw.NearestNeighbor
	}
	dst := image.NewNRGBA(image.Rect(0, 0, x, y))
	scaler.Scale(dst, dst.Rect, rgb, rgb.Rect, draw.Src, nil)
	return dst
}

// PORT STATUS: confidence=medium todos=3
