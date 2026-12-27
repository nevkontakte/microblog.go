// Translated from app/uploads.py.

package app

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"log/slog"
	"maps"
	"mime/multipart"
	"os"
	"path/filepath"
	"strings"

	"github.com/buckket/go-blurhash"
	"github.com/kolesa-team/go-webp/v2/encoder"
	"github.com/kolesa-team/go-webp/v2/webp"
	"golang.org/x/crypto/blake2b"
	"golang.org/x/image/bmp"
	"golang.org/x/image/tiff"

	"github.com/nevkontakte/microblog.go/internal/config"
	"github.com/nevkontakte/microblog.go/internal/database"
	"github.com/nevkontakte/microblog.go/internal/pillow"
)

// UploadDir is the directory of the uploaded files. InitUploads sets it.
//
// TODO(port): global state from the original (UPLOAD_DIR), for a change after parity.
var UploadDir string

// InitUploads calculates the values that app/uploads.py calculates at import time. Call
// it after config.Init.
func InitUploads() {
	UploadDir = filepath.Join(config.RootDir, "data", "uploads")
}

// SaveUpload saves the file f in UploadDir under its BLAKE2b-256 hash, and inserts its
// Upload row. It commits the session. When a row with the same hash exists, it returns
// that row and writes nothing.
//
// An image that is not a GIF, by the Content-Type of f, is encoded again without its
// metadata, and gets a blurhash, a size and a WebP thumbnail in "<hash>_resized". A
// failure to make the thumbnail is only logged. An image that Go cannot decode gives an
// error.
func SaveUpload(ctx context.Context, dbSession *database.Session, f *multipart.FileHeader) (*Upload, error) {
	file, err := f.Open()
	if err != nil {
		return nil, fmt.Errorf("open the upload %q: %w", f.Filename, err)
	}
	defer file.Close()

	// Compute the hash
	hasher, err := blake2b.New256(nil)
	if err != nil {
		return nil, fmt.Errorf("make a BLAKE2b hash: %w", err)
	}
	if _, err := io.Copy(hasher, file); err != nil {
		return nil, fmt.Errorf("hash the upload %q: %w", f.Filename, err)
	}

	contentHash := hex.EncodeToString(hasher.Sum(nil))
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return nil, fmt.Errorf("seek in the upload %q: %w", f.Filename, err)
	}

	const selectUpload = "SELECT upload.id, upload.created_at, upload.content_type, upload.content_hash, " +
		"upload.has_thumbnail, upload.blurhash, upload.width, upload.height " +
		"FROM upload WHERE upload.content_hash = ?"
	existingUpload := &Upload{}
	err = dbSession.QueryRow(ctx, []any{
		&existingUpload.ID, database.Time(&existingUpload.CreatedAt), &existingUpload.ContentType,
		&existingUpload.ContentHash, &existingUpload.HasThumbnail, &existingUpload.Blurhash,
		&existingUpload.Width, &existingUpload.Height,
	}, selectUpload, contentHash)
	switch {
	case err == nil:
		slog.InfoContext(ctx, fmt.Sprintf("Upload with content_hash=%q already exists", contentHash))
		return existingUpload, nil
	case !errors.Is(err, sql.ErrNoRows):
		return nil, fmt.Errorf("select the upload %s: %w", contentHash, err)
	}

	slog.InfoContext(ctx, fmt.Sprintf("Creating new Upload with content_hash=%q", contentHash))
	destFilename := filepath.Join(UploadDir, contentHash)

	hasThumbnail := false
	var imageBlurhash *string
	var width, height *int64

	contentType := f.Header.Get("Content-Type")
	if strings.HasPrefix(contentType, "image") && contentType != "image/gif" {
		data, err := io.ReadAll(file)
		if err != nil {
			return nil, fmt.Errorf("read the image %q: %w", f.Filename, err)
		}
		originalImage, format, err := pillow.Open(data)
		if err != nil {
			return nil, fmt.Errorf("decode the image %q: %w", f.Filename, err)
		}

		// Fix image orientation (as we will remove the info from the EXIF
		// metadata). Re-creating the image drop the EXIF metadata.
		//
		// The original loses the palette of a palette image here, and saves the image
		// almost black. The port keeps the palette (rulebook, deviation D4).
		orientation := pillow.EXIFOrientation(format, data)
		if format == "tiff" {
			// BUG(port): Pillow turns a TIFF image when it loads it, and exif_transpose
			// turns it again. So 6 and 8 turn it by 180 degrees, and the other values do
			// not change it.
			switch orientation {
			case 6, 8:
				orientation = 3
			default:
				orientation = 1
			}
		}
		destinationImage := pillow.Transpose(originalImage, orientation)
		// The new image of the original also drops the transparent color (tRNS) of a
		// gray or RGB PNG. Byte 25 of a PNG is its color type: 0 is gray, 2 is RGB.
		if nrgba, ok := destinationImage.(*image.NRGBA); ok && format == "png" && (data[25] == 0 || data[25] == 2) {
			for i := 3; i < len(nrgba.Pix); i += 4 {
				nrgba.Pix[i] = 0xff
			}
		}

		// The encoders know the type of a gray image, not the type that Thumbnail needs.
		encodedImage := destinationImage
		if bilevel, ok := destinationImage.(*pillow.Bilevel); ok {
			encodedImage = bilevel.Gray
		}
		// 80 is the default quality of Pillow. The default preset has its default method, 4.
		webpOptions, err := encoder.NewLossyEncoderOptions(encoder.PresetDefault, 80)
		if err != nil {
			return nil, fmt.Errorf("make the options of the WebP encoder: %w", err)
		}
		var encoded bytes.Buffer
		switch format {
		case "jpeg":
			// TODO(port): image/jpeg writes a CMYK image as YCbCr. Pillow keeps CMYK.
			err = jpeg.Encode(&encoded, encodedImage, &jpeg.Options{Quality: 75})
		case "png":
			err = png.Encode(&encoded, encodedImage)
		case "gif":
			err = gif.Encode(&encoded, encodedImage, nil)
		case "webp":
			err = webp.Encode(&encoded, encodedImage, webpOptions)
		case "bmp":
			err = bmp.Encode(&encoded, encodedImage)
		case "tiff":
			err = tiff.Encode(&encoded, encodedImage, nil)
		default:
			// TODO(port): Pillow reads and writes more formats (for example ICO). After
			// parity, check which formats the uploads of a live instance have. Then accept
			// them, convert other formats to a chosen set, or store the file as it is.
			err = fmt.Errorf("no encoder for the format %q", format)
		}
		if err != nil {
			return nil, fmt.Errorf("encode the image %q: %w", f.Filename, err)
		}
		// TODO(port): after parity, write each file of SaveUpload with a stricter mode,
		// such as 0o644. The original makes its files with 0o666 less the umask, as the
		// port does.
		if err := os.WriteFile(destFilename, encoded.Bytes(), 0o666); err != nil {
			return nil, fmt.Errorf("write the image %s: %w", destFilename, err)
		}

		savedImage, _, err := pillow.Open(encoded.Bytes())
		if err != nil {
			return nil, fmt.Errorf("decode the saved image %s: %w", destFilename, err)
		}
		rgbImage := pillow.ToNRGBA(savedImage)
		for i := 3; i < len(rgbImage.Pix); i += 4 {
			rgbImage.Pix[i] = 0xff // Drop the alpha channel, do not composite.
		}
		hash, err := blurhash.Encode(4, 3, rgbImage)
		if err != nil {
			return nil, fmt.Errorf("compute the blurhash of %s: %w", destFilename, err)
		}
		imageBlurhash = &hash

		size := destinationImage.Bounds().Size()
		w, h := int64(size.X), int64(size.Y)
		width, height = &w, &h
		var thumbnail bytes.Buffer
		err = webp.Encode(&thumbnail, pillow.Thumbnail(destinationImage, 740), webpOptions)
		if err == nil {
			err = os.WriteFile(filepath.Join(UploadDir, contentHash+"_resized"), thumbnail.Bytes(), 0o666)
		}
		if err != nil {
			slog.ErrorContext(ctx, "Failed to created thumbnail for "+f.Filename+"/"+contentHash, "err", err)
		} else {
			hasThumbnail = true
			slog.InfoContext(ctx, "Thumbnail generated")
		}
	} else {
		dest, err := os.Create(destFilename)
		if err != nil {
			return nil, fmt.Errorf("create %s: %w", destFilename, err)
		}
		defer dest.Close()
		if _, err := io.Copy(dest, file); err != nil {
			return nil, fmt.Errorf("copy the upload to %s: %w", destFilename, err)
		}
		// The data must be in the file before the commit of the row.
		if err := dest.Close(); err != nil {
			return nil, fmt.Errorf("close %s: %w", destFilename, err)
		}
	}

	newUpload := &Upload{
		ContentType:  contentType,
		ContentHash:  contentHash,
		HasThumbnail: hasThumbnail,
		Blurhash:     imageBlurhash,
		Width:        width,
		Height:       height,
	}
	if err := dbSession.Insert(ctx, newUpload); err != nil {
		return nil, fmt.Errorf("insert the upload %s: %w", contentHash, err)
	}
	if err := dbSession.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit the upload %s: %w", contentHash, err)
	}

	return newUpload, nil
}

// UploadToAttachment gives the ActivityPub attachment of upload, with filename in its
// URL. altText is the name of the attachment. When it is "", filename is the name. The
// blurhash, the width and the height are set only when upload has a blurhash.
func UploadToAttachment(upload *Upload, filename string, altText string) RawObject {
	extraAttachmentFields := RawObject{}
	if upload.Blurhash != nil && *upload.Blurhash != "" {
		extraAttachmentFields["blurhash"] = *upload.Blurhash
		extraAttachmentFields["height"] = nil
		if upload.Height != nil {
			extraAttachmentFields["height"] = float64(*upload.Height)
		}
		extraAttachmentFields["width"] = nil
		if upload.Width != nil {
			extraAttachmentFields["width"] = float64(*upload.Width)
		}
	}
	name := altText
	if name == "" {
		name = filename
	}
	attachment := RawObject{
		"type":      "Document",
		"mediaType": upload.ContentType,
		"name":      name,
		"url":       config.BaseURL + "/attachments/" + upload.ContentHash + "/" + filename,
	}
	maps.Copy(attachment, extraAttachmentFields)
	return attachment
}

// PORT STATUS: confidence=medium todos=4
