package messenger

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"phara/internal/platform"
)

func attachmentForm(t *testing.T, input string, files []attachmentUpload) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	form := multipart.NewWriter(&buf)
	if err := form.WriteField("message", input); err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		name := "files"
		if f.Presentation != "" {
			name = f.Presentation + "s"
		}
		part, err := form.CreateFormFile(name, f.Filename)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = part.Write(f.Data); err != nil {
			t.Fatal(err)
		}
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes(), form.FormDataContentType()
}
func attachmentDoc(id string) string {
	return fmt.Sprintf(`{"clientMessageId":%q,"schemaVersion":1,"body":{"type":"doc","content":[{"type":"paragraph"}]}}`, id)
}
func TestAttachmentFilenameAndMIME(t *testing.T) {
	for _, name := range []string{"report.pdf", "отчёт 2026.txt", "clip.mp4", "图像.png"} {
		if !validAttachmentFilename(name) {
			t.Fatal("valid name rejected")
		}
	}
	for _, name := range []string{"../x", "a/b", "a\\b", "C:x", "", ".", "..", "a.", " a", "a ", "CON.txt", "com1", "a\r\nb", "a\u202eb", strings.Repeat("a", 193)} {
		if validAttachmentFilename(name) {
			t.Fatal("unsafe name accepted")
		}
	}
	if attachmentContentType([]byte("<html>script</html>")) != "application/octet-stream" || attachmentContentType([]byte("<svg xmlns='http://www.w3.org/2000/svg'/>")) != "application/octet-stream" || attachmentContentType([]byte("hello")) != "text/plain" {
		t.Fatal("unsafe MIME or text detection")
	}
}
func TestAttachmentMultipartBounded(t *testing.T) {
	id := platform.RandomID()
	raw, contentType := attachmentForm(t, attachmentDoc(id), []attachmentUpload{{Filename: "ok.txt", Data: []byte("hello")}})
	r := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(raw))
	r.Header.Set("Content-Type", contentType)
	boundary := strings.Split(contentType, "boundary=")[1]
	input, files, err := parseMessageMultipart(httptest.NewRecorder(), r, boundary)
	if err != nil || input.ClientMessageID != id || len(files) != 1 || files[0].ContentType != "text/plain" || !bytes.Equal(files[0].Data, []byte("hello")) {
		t.Fatal("multipart parse", err)
	}
	for _, test := range []struct {
		name  string
		files []attachmentUpload
		want  error
	}{{"traversal", []attachmentUpload{{Filename: "../evil.txt", Data: []byte("x")}}, ErrAttachmentInput}, {"empty", []attachmentUpload{{Filename: "empty.txt"}}, ErrAttachmentInput}, {"too big", []attachmentUpload{{Filename: "big", Data: make([]byte, maxAttachmentFileBytes+1)}}, ErrAttachmentLimit}, {"too many", []attachmentUpload{{Filename: "1", Data: []byte("x")}, {Filename: "2", Data: []byte("x")}, {Filename: "3", Data: []byte("x")}, {Filename: "4", Data: []byte("x")}, {Filename: "5", Data: []byte("x")}}, ErrAttachmentLimit}} {
		t.Run(test.name, func(t *testing.T) {
			raw, ct := attachmentForm(t, attachmentDoc(id), test.files)
			r := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(raw))
			_, _, err := parseMessageMultipart(httptest.NewRecorder(), r, strings.Split(ct, "boundary=")[1])
			if !errors.Is(err, test.want) {
				t.Fatalf("want %v got %v", test.want, err)
			}
		})
	}
	// Verify that a huge declared size is rejected before the first read.
	r = httptest.NewRequest(http.MethodPost, "/", neverReadBody{t})
	r.ContentLength = maxAttachmentRequestBytes + 1
	if _, _, err = parseMessageMultipart(httptest.NewRecorder(), r, "safe-boundary"); !errors.Is(err, ErrAttachmentLimit) {
		t.Fatal(err)
	}
}

type neverReadBody struct{ t *testing.T }

func (b neverReadBody) Read([]byte) (int, error) {
	b.t.Fatal("unauthorized or oversize body read")
	return 0, io.EOF
}
func TestAttachmentUnauthenticatedBeforePayload(t *testing.T) {
	handler := Server{PublicOrigin: "http://127.0.0.1:8080"}.Handler()
	r := httptest.NewRequest(http.MethodPost, "/api/messenger/v1/channels/"+platform.RandomID()+"/messages", neverReadBody{t})
	r.Header.Set("Origin", "http://127.0.0.1:8080")
	r.Header.Set("Content-Type", "multipart/form-data; boundary=fixture")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	if w.Code != http.StatusUnauthorized {
		t.Fatal(w.Code)
	}
}
func TestAttachmentRequestHashAndQuotas(t *testing.T) {
	base := sha256.Sum256([]byte("canonical message"))
	a := attachmentUpload{"a.txt", "text/plain", []byte("abc"), ""}
	b := attachmentUpload{"b.txt", "text/plain", []byte("abc"), ""}
	c := attachmentUpload{"a.txt", "text/plain", []byte("xyz"), ""}
	h := attachmentRequestHash(base, []attachmentUpload{a})
	if h == base || h != attachmentRequestHash(base, []attachmentUpload{a}) || h == attachmentRequestHash(base, []attachmentUpload{b}) || h == attachmentRequestHash(base, []attachmentUpload{c}) || attachmentRequestHash(base, []attachmentUpload{a, b}) == attachmentRequestHash(base, []attachmentUpload{b, a}) {
		t.Fatal("incorrect attachment hash")
	}
	if attachmentRequestHash(base, nil) != base {
		t.Fatal("legacy idempotency changed")
	}
	if !attachmentQuotaFits(0, 0, 0, 0, 0, 0, 0, 1, 1) {
		t.Fatal("valid quota rejected")
	}
	for _, x := range [][]int64{{512, 0, 0, 0, 0, 0, 0}, {0, maxAttachmentTotalBytes, 0, 0, 0, 0, 0}, {0, 0, 128, 0, 0, 0, 0}, {0, 0, 0, maxAttachmentAccountBytes, 0, 0, 0}, {0, 0, 0, 0, 256, 0, 0}, {0, 0, 0, 0, 0, maxAttachmentChannelBytes, 0}, {0, 0, 0, 0, 0, 0, maxAttachmentDatabaseBytes - 3}, {-1, 0, 0, 0, 0, 0, 0}} {
		if attachmentQuotaFits(x[0], x[1], x[2], x[3], x[4], x[5], x[6], 1, 1) {
			t.Fatal("quota bypass")
		}
	}
	floor := uint64(attachmentDiskReserve + attachmentUploadSlots*maxAttachmentMessageBytes*4)
	if attachmentSpaceEnough(floor-1) || !attachmentSpaceEnough(floor) {
		t.Fatal("reserve ignored")
	}
	hub := NewMessageHub()
	now := time.Now()
	for i := 0; i < 3; i++ {
		if !hub.AllowAttachment(1, now) {
			t.Fatal("early reject")
		}
	}
	if hub.AllowAttachment(1, now) {
		t.Fatal("upload flood")
	}
	for i := 0; i < attachmentUploadSlots; i++ {
		if !hub.ReserveAttachmentUpload() {
			t.Fatal("slot unavailable")
		}
	}
	if hub.ReserveAttachmentUpload() {
		t.Fatal("unbounded upload slot")
	}
	hub.ReleaseAttachmentUpload()
	if !hub.ReserveAttachmentUpload() {
		t.Fatal("slot not released")
	}
}

func TestAttachmentAdmissionVersionHeader(t *testing.T) {
	for _, bad := range [][]string{nil, {"0"}, {"-1"}, {"01"}, {"+1"}, {"1 "}, {"9007199254740992"}, {"1", "1"}, {"garbage"}} {
		r := httptest.NewRequest(http.MethodPost, "/", nil)
		for _, v := range bad {
			r.Header.Add(attachmentVersionHeader, v)
		}
		if _, ok := attachmentVersion(r); ok {
			t.Fatal("invalid version admitted", bad)
		}
	}
	r := httptest.NewRequest(http.MethodPost, "/", nil)
	r.Header.Set(attachmentVersionHeader, "9007199254740991")
	if n, ok := attachmentVersion(r); !ok || n != 9007199254740991 {
		t.Fatal("valid version rejected")
	}
	a := messageAccess{MembershipID: 12, ChannelVersion: 4, Visibility: "private", JoinedAt: time.Now()}
	if !sameAttachmentAdmission(a, a) {
		t.Fatal("exact admission denied")
	}
	for _, b := range []messageAccess{{MembershipID: 13, ChannelVersion: 4, Visibility: "private", JoinedAt: a.JoinedAt}, {MembershipID: 12, ChannelVersion: 5, Visibility: "private", JoinedAt: a.JoinedAt}, {MembershipID: 12, ChannelVersion: 4, Visibility: "public", JoinedAt: a.JoinedAt}, {MembershipID: 12, ChannelVersion: 4, Visibility: "private", JoinedAt: a.JoinedAt.Add(time.Second)}} {
		if sameAttachmentAdmission(a, b) {
			t.Fatal("changed admission accepted")
		}
	}
}
