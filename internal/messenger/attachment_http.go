package messenger

import (
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5/pgconn"
	"phara/internal/platform"
)

const maxAttachmentRequestBytes = maxAttachmentMessageBytes + MaxMessageJSON + 65536

const attachmentVersionHeader = "X-Phara-Channel-Version"

func attachmentVersion(r *http.Request) (int64, bool) {
	values := r.Header.Values(attachmentVersionHeader)
	if len(values) != 1 {
		return 0, false
	}
	n, e := strconv.ParseInt(values[0], 10, 64)
	return n, e == nil && n > 0 && n <= 9007199254740991 && strconv.FormatInt(n, 10) == values[0]
}

// Read one bounded multipart stream in memory. Never ParseMultipartForm:
// that may spool arbitrary bodies to plaintext temporary files. First field
// must be message JSON, and every remaining part must be a named file.
func parseMessageMultipart(w http.ResponseWriter, r *http.Request, boundary string) (MessageInput, []attachmentUpload, error) {
	var input MessageInput
	var files []attachmentUpload
	if boundary == "" || len(boundary) > 70 {
		return input, nil, ErrAttachmentInput
	}
	if r.ContentLength > maxAttachmentRequestBytes {
		return input, nil, ErrAttachmentLimit
	}
	reader := multipart.NewReader(http.MaxBytesReader(w, r.Body, maxAttachmentRequestBytes), boundary)
	total := 0
	first := true
	for {
		part, err := reader.NextRawPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return input, nil, multipartError(err)
		}
		if len(part.Header.Values("Content-Disposition")) != 1 || len(part.Header.Values("Content-Transfer-Encoding")) != 0 {
			return input, nil, ErrAttachmentInput
		}
		disposition, params, err := mime.ParseMediaType(part.Header.Get("Content-Disposition"))
		if err != nil || disposition != "form-data" {
			return input, nil, ErrAttachmentInput
		}
		name := params["name"]
		if first {
			if name != "message" || len(params) != 1 {
				return input, nil, ErrAttachmentInput
			}
			raw, err := io.ReadAll(io.LimitReader(part, MaxMessageJSON+2049))
			if err != nil {
				return input, nil, multipartError(err)
			}
			if len(raw) > MaxMessageJSON+2048 {
				return input, nil, ErrAttachmentLimit
			}
			if !platform.DecodeStrictJSON(raw, &input) {
				return input, nil, ErrMessageBody
			}
			first = false
			part.Close()
			continue
		}
		if (name != "files" && name != "images") || len(params) != 2 || !validAttachmentFilename(params["filename"]) {
			return input, nil, ErrAttachmentInput
		}
		if len(files) >= maxAttachmentFiles {
			return input, nil, ErrAttachmentLimit
		}
		limit := min(maxAttachmentFileBytes, maxAttachmentMessageBytes-total)
		raw, err := io.ReadAll(io.LimitReader(part, int64(limit)+1))
		if err != nil {
			return input, nil, multipartError(err)
		}
		if len(raw) == 0 {
			return input, nil, ErrAttachmentInput
		}
		if len(raw) > limit {
			return input, nil, ErrAttachmentLimit
		}
		total += len(raw)
		file := attachmentUpload{Filename: params["filename"], ContentType: attachmentContentType(raw), Data: raw}
		if name == "images" {
			file.Presentation = imagePresentation
		}
		files = append(files, file)
		part.Close()
	}
	if first || len(files) == 0 {
		return input, nil, ErrAttachmentInput
	}
	return input, files, nil
}
func multipartError(err error) error {
	var limit *http.MaxBytesError
	if errors.As(err, &limit) {
		return ErrAttachmentLimit
	}
	return ErrAttachmentInput
}
func attachmentError(w http.ResponseWriter, err error) {
	var dbErr *pgconn.PgError
	if errors.As(err, &dbErr) && dbErr.Code == "53100" {
		err = ErrAttachmentStorage
	}
	switch {
	case errors.Is(err, ErrAttachmentInput):
		response(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
	case errors.Is(err, ErrAttachmentAudienceChanged):
		response(w, http.StatusConflict, map[string]string{"error": err.Error()})
	case errors.Is(err, ErrAttachmentLimit):
		response(w, http.StatusRequestEntityTooLarge, map[string]string{"error": err.Error()})
	case errors.Is(err, ErrAttachmentStorage):
		response(w, http.StatusInsufficientStorage, map[string]string{"error": err.Error()})
	case errors.Is(err, ErrAttachmentDisabled):
		response(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
	default:
		messageError(w, err)
	}
}
func attachmentRate(w http.ResponseWriter) {
	w.Header().Set("Retry-After", "10")
	response(w, http.StatusTooManyRequests, map[string]string{"error": "attachment-rate"})
}
func (s Server) downloadAttachment(w http.ResponseWriter, r *http.Request) {
	cap, ok := s.channelRequest(w, r)
	if !ok {
		return
	}
	if r.URL.RawQuery != "" || r.Method != http.MethodGet {
		channelError(w, errChannelNotFound)
		return
	}
	if !s.Hub.AllowAttachmentDownload(cap.Subject, s.now()) || !s.Hub.ReserveAttachmentDownload() {
		attachmentRate(w)
		return
	}
	defer s.Hub.ReleaseAttachmentDownload()
	_, data, admitted, err := s.Store.loadAttachment(r.Context(), cap, r.PathValue("id"), r.PathValue("message"), r.PathValue("attachment"))
	if err != nil {
		attachmentError(w, err)
		return
	}
	// Do not allow this endpoint to act as an inline HTML/SVG/image/JS renderer.
	// MIME is never taken from caller-supplied headers; browser gets raw bytes
	// only after exact current account/channel/message scope authorization.
	// The authenticated message metadata carries the original validated name
	// for the client's explicit Save action. Keep the header generic so access
	// log response-header capture cannot expose customer filenames.
	allowed, checkErr := s.Identity.Check(r.Context(), r.Header.Get("X-Phara-Capability"))
	if checkErr != nil {
		unavailable(w)
		return
	}
	if !allowed || cap.ExpiresAt <= s.now().Unix() {
		denied(w)
		return
	}
	if err = s.Store.confirmAttachmentDelivery(r.Context(), cap, r.PathValue("id"), r.PathValue("message"), r.PathValue("attachment"), admitted); err != nil {
		attachmentError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="attachment"`)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}
