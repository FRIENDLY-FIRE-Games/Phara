package messenger

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/jpeg"
	"image/png"
	"strings"
)

const imagePresentation = "image"
const maxImageDimension = 2048
const maxImagePixels = 4_000_000

var imageTransformSlot = make(chan struct{}, 1)

// Restrict PNG to bounded, single-frame 8-bit, non-interlaced data and exact
// IEND. The std decoder checks CRCs and the encoder discards all ancillary
// metadata. Reject animation and trailing/polyglot payloads.
func boundedPNG(data []byte) bool {
	if len(data) < 33 || !bytes.Equal(data[:8], []byte{137, 80, 78, 71, 13, 10, 26, 10}) {
		return false
	}
	for off, count := 8, 0; off <= len(data)-12 && count < 1024; count++ {
		size := uint64(binary.BigEndian.Uint32(data[off : off+4]))
		if size > uint64(len(data)-off-12) {
			return false
		}
		end := off + 12 + int(size)
		kind := string(data[off+4 : off+8])
		if count == 0 && (kind != "IHDR" || size != 13 || data[off+16] != 8 || data[off+20] != 0) {
			return false
		}
		switch kind {
		case "acTL", "fcTL", "fdAT":
			return false
		case "IEND":
			return size == 0 && end == len(data)
		}
		off = end
	}
	return false
}

// Accepted JPEGs are 8-bit baseline with one scan (the form generated
// by browser canvas). Inspect marker lengths before decoding, reject extra
// frames/scans/progressive coefficient storage and require actual EOI at EOF,
// not just an EOI-looking suffix following a trailing payload.
func boundedJPEG(data []byte) bool {
	if len(data) < 4 || data[0] != 0xff || data[1] != 0xd8 {
		return false
	}
	frame := false
	for off, count := 2, 0; off < len(data)-3 && count < 256; count++ {
		if data[off] != 0xff {
			return false
		}
		for off < len(data) && data[off] == 0xff {
			off++
		}
		if off >= len(data)-2 {
			return false
		}
		marker := data[off]
		off++
		length := int(binary.BigEndian.Uint16(data[off : off+2]))
		if length < 2 || length > len(data)-off {
			return false
		}
		switch marker {
		case 0xc0:
			if frame || length < 8 || data[off+2] != 8 || (data[off+7] != 1 && data[off+7] != 3) || length != 8+3*int(data[off+7]) {
				return false
			}
			frame = true
		case 0xda:
			if !frame {
				return false
			}
			off += length
			for off < len(data)-1 {
				if data[off] != 0xff {
					off++
					continue
				}
				off++
				for off < len(data) && data[off] == 0xff {
					off++
				}
				if off >= len(data) {
					return false
				}
				next := data[off]
				off++
				if next == 0xd9 {
					return off == len(data)
				}
				if next != 0 && (next < 0xd0 || next > 0xd7) {
					return false
				}
			}
			return false
		// Only baseline tables/restart interval and bounded metadata/comments.
		case 0xc4, 0xdb, 0xdd, 0xe0, 0xe1, 0xe2, 0xe3, 0xe4, 0xe5, 0xe6, 0xe7, 0xe8, 0xe9, 0xea, 0xeb, 0xec, 0xed, 0xee, 0xef, 0xfe:
		default:
			return false
		}
		off += length
	}
	return false
}

type limitedImageBuffer struct{ bytes.Buffer }

func (b *limitedImageBuffer) Write(p []byte) (int, error) {
	if len(p) > maxAttachmentFileBytes-b.Len() {
		return 0, ErrAttachmentLimit
	}
	return b.Buffer.Write(p)
}

func canonicalImage(f attachmentUpload) (attachmentUpload, error) {
	var config image.Config
	var decoded image.Image
	var err error
	extension := ".png"
	switch f.ContentType {
	case "image/png":
		if !boundedPNG(f.Data) {
			return attachmentUpload{}, ErrAttachmentInput
		}
		config, err = png.DecodeConfig(bytes.NewReader(f.Data))
	case "image/jpeg":
		extension = ".jpg"
		if !boundedJPEG(f.Data) {
			return attachmentUpload{}, ErrAttachmentInput
		}
		config, err = jpeg.DecodeConfig(bytes.NewReader(f.Data))
	default:
		return attachmentUpload{}, ErrAttachmentInput
	}
	if err != nil || config.Width <= 0 || config.Height <= 0 {
		return attachmentUpload{}, ErrAttachmentInput
	}
	if config.Width > maxImageDimension || config.Height > maxImageDimension || config.Width*config.Height > maxImagePixels {
		return attachmentUpload{}, ErrAttachmentLimit
	}
	if f.ContentType == "image/png" {
		decoded, err = png.Decode(bytes.NewReader(f.Data))
	} else {
		decoded, err = jpeg.Decode(bytes.NewReader(f.Data))
	}
	if err != nil || decoded.Bounds().Dx() != config.Width || decoded.Bounds().Dy() != config.Height {
		return attachmentUpload{}, ErrAttachmentInput
	}
	// Encoder writes only pixels + canonical format headers, never source
	// metadata. The bounded writer prevents even high entropy PNG growth.
	var output limitedImageBuffer
	if f.ContentType == "image/png" {
		err = (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&output, decoded)
	} else {
		err = jpeg.Encode(&output, decoded, &jpeg.Options{Quality: 82})
	}
	if err != nil {
		return attachmentUpload{}, ErrAttachmentLimit
	}
	name := f.Filename
	if dot := strings.LastIndex(name, "."); dot > 0 {
		name = name[:dot]
	}
	name += extension
	if !validAttachmentFilename(name) {
		return attachmentUpload{}, ErrAttachmentInput
	}
	f.Filename = name
	f.Data = output.Bytes()
	if attachmentContentType(f.Data) != f.ContentType {
		return attachmentUpload{}, ErrAttachmentInput
	}
	return f, nil
}

func canonicalizeAttachmentImages(ctx context.Context, files []attachmentUpload) ([]attachmentUpload, int, error) {
	total := 0
	files = append([]attachmentUpload(nil), files...)
	for _, f := range files {
		if f.Presentation == imagePresentation {
			select {
			case imageTransformSlot <- struct{}{}:
				defer func() { <-imageTransformSlot }()
			case <-ctx.Done():
				return nil, 0, ctx.Err()
			}
			break
		}
	}
	// Each input is processed sequentially; max two concurrent HTTP uploads
	// already reserve slots before parsing, and only one transforms pixels.
	// No external processes or files.
	for i, f := range files {
		if err := ctx.Err(); err != nil {
			return nil, 0, err
		}
		if f.Presentation == imagePresentation {
			var err error
			f, err = canonicalImage(f)
			if err != nil {
				return nil, 0, err
			}
			files[i] = f
		}
		if len(f.Data) > maxAttachmentMessageBytes-total {
			return nil, 0, ErrAttachmentLimit
		}
		total += len(f.Data)
	}
	return files, total, nil
}
