package messenger

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"phara/internal/platform"
)

func imageFixture(t *testing.T, width, height int, mime string) []byte {
	t.Helper()
	picture := image.NewNRGBA(image.Rect(0, 0, width, height))
	for x := 0; x < width; x++ {
		for y := 0; y < height; y++ {
			picture.SetNRGBA(x, y, color.NRGBA{uint8(x), uint8(y), 150, 200})
		}
	}
	var b bytes.Buffer
	var err error
	if mime == "image/jpeg" {
		err = jpeg.Encode(&b, picture, nil)
	} else {
		err = png.Encode(&b, picture)
	}
	if err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}
func pngChunk(kind string, data []byte) []byte {
	var b bytes.Buffer
	binary.Write(&b, binary.BigEndian, uint32(len(data)))
	b.WriteString(kind)
	b.Write(data)
	binary.Write(&b, binary.BigEndian, crc32.ChecksumIEEE(append([]byte(kind), data...)))
	return b.Bytes()
}
func metadataPNG(t *testing.T) []byte {
	raw := imageFixture(t, 32, 32, "image/png")
	out := append([]byte(nil), raw[:len(raw)-12]...)
	out = append(out, pngChunk("tEXt", []byte("Comment\x00secret-synthetic-metadata"))...)
	return append(out, raw[len(raw)-12:]...)
}
func TestCanonicalImageSafety(t *testing.T) {
	raw := metadataPNG(t)
	// Modify only the small IHDR (valid CRC), exercising pre-decode pixel
	// budget without allocating a decompression bomb or oversized fixture.
	overPixels := append([]byte(nil), raw[:8]...)
	header := append([]byte(nil), raw[16:29]...)
	binary.BigEndian.PutUint32(header[:4], 2048)
	binary.BigEndian.PutUint32(header[4:8], 2048)
	overPixels = append(overPixels, pngChunk("IHDR", header)...)
	overPixels = append(overPixels, raw[33:]...)
	animated := append([]byte(nil), raw[:33]...)
	animated = append(animated, pngChunk("acTL", make([]byte, 8))...)
	animated = append(animated, raw[33:]...)
	for _, f := range []attachmentUpload{
		{Filename: "image.png", ContentType: "image/png", Data: raw, Presentation: imagePresentation},
		{Filename: "photo.jpeg", ContentType: "image/jpeg", Data: imageFixture(t, 32, 32, "image/jpeg"), Presentation: imagePresentation},
	} {
		output, err := canonicalImage(f)
		if err != nil || output.Presentation != imagePresentation || attachmentContentType(output.Data) != f.ContentType || bytes.Contains(output.Data, []byte("secret-synthetic-metadata")) {
			t.Fatal("canonical image", err)
		}
		cfg, _, err := image.DecodeConfig(bytes.NewReader(output.Data))
		if err != nil || cfg.Width != 32 || cfg.Height != 32 {
			t.Fatal("canonical dimensions", err)
		}
	}
	for _, tc := range []struct {
		name, mime string
		data       []byte
		want       error
	}{
		{"svg", "application/octet-stream", []byte("<svg/>"), ErrAttachmentInput},
		{"gif", "image/gif", []byte("GIF89a"), ErrAttachmentInput},
		{"webp", "image/webp", []byte("RIFF1234WEBP"), ErrAttachmentInput},
		{"truncated", "image/png", raw[:len(raw)-2], ErrAttachmentInput},
		{"polyglot", "image/png", append(append([]byte(nil), raw...), []byte("<html>")...), ErrAttachmentInput},
		{"jpeg-trailing", "image/jpeg", append(imageFixture(t, 20, 20, "image/jpeg"), []byte("<html>")...), ErrAttachmentInput},
		{"jpeg-fake-ending", "image/jpeg", append(append(imageFixture(t, 20, 20, "image/jpeg"), []byte("<svg/>")...), 0xff, 0xd9), ErrAttachmentInput},
		{"oversize", "image/png", imageFixture(t, 2049, 1, "image/png"), ErrAttachmentLimit},
		{"pixel-limit", "image/png", overPixels, ErrAttachmentLimit},
		{"animation", "image/png", animated, ErrAttachmentInput},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := canonicalImage(attachmentUpload{Filename: "f.png", ContentType: tc.mime, Data: tc.data, Presentation: imagePresentation})
			if !errors.Is(err, tc.want) {
				t.Fatalf("expected %v got %v", tc.want, err)
			}
		})
	}
	// An explicitly raw image is byte exact and never marked displayable.
	files := []attachmentUpload{{Filename: "raw.png", ContentType: "image/png", Data: raw}}
	out, _, err := canonicalizeAttachmentImages(t.Context(), files)
	if err != nil || !bytes.Equal(out[0].Data, raw) || out[0].Presentation != "" {
		t.Fatal("raw original changed")
	}
}
func TestImagePresentationMultipartAndRawFingerprint(t *testing.T) {
	raw := metadataPNG(t)
	plain := attachmentUpload{Filename: "p.png", ContentType: "image/png", Data: raw}
	imageFile := plain
	imageFile.Presentation = imagePresentation
	base := sha256.Sum256([]byte("message"))
	// Reproduce M008 exact raw fingerprint structure, not merely consistency
	// inside the new version. Existing retry IDs remain valid after migration.
	type OldFingerprint struct {
		Filename, ContentType string
		Size                  int
		Hash                  [32]byte
	}
	old, _ := json.Marshal(struct {
		Message [32]byte
		Files   []OldFingerprint
	}{base, []OldFingerprint{{plain.Filename, plain.ContentType, len(raw), sha256.Sum256(raw)}}})
	if attachmentRequestHash(base, []attachmentUpload{plain}) != sha256.Sum256(old) || attachmentRequestHash(base, []attachmentUpload{plain}) == attachmentRequestHash(base, []attachmentUpload{imageFile}) {
		t.Fatal("raw retry compatibility/presentation conflict")
	}
	wire, ct := attachmentForm(t, attachmentDoc(platform.RandomID()), []attachmentUpload{plain, imageFile})
	req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(wire))
	_, parsed, err := parseMessageMultipart(httptest.NewRecorder(), req, strings.Split(ct, "boundary=")[1])
	if err != nil || len(parsed) != 2 || parsed[0].Presentation != "" || parsed[1].Presentation != imagePresentation {
		t.Fatal("mixed order", err)
	}
	imageFile.Presentation = "svg"
	wire, ct = attachmentForm(t, attachmentDoc(platform.RandomID()), []attachmentUpload{imageFile})
	req = httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(wire))
	if _, _, err = parseMessageMultipart(httptest.NewRecorder(), req, strings.Split(ct, "boundary=")[1]); !errors.Is(err, ErrAttachmentInput) {
		t.Fatal("unknown presentation accepted", err)
	}
}

// A bounded maximum-pixel real raster exercises the actual decoder and
// encoder; low-entropy pixels keep fixture bytes and runtime small.
func TestCanonicalImageAtPixelBudget(t *testing.T) {
	raw := imageFixture(t, 2000, 2000, "image/png")
	output, err := canonicalImage(attachmentUpload{Filename: "budget.png", ContentType: "image/png", Data: raw, Presentation: imagePresentation})
	if err != nil || len(output.Data) > maxAttachmentFileBytes {
		t.Fatal("maximum raster", err)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(output.Data))
	if err != nil || cfg.Width*cfg.Height != maxImagePixels {
		t.Fatal("maximum raster dimensions", err)
	}
}
