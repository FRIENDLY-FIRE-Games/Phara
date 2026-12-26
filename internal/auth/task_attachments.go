package auth

import (
	"bytes"
	"context"
	"errors"
	"image"
	_ "image/gif"
	"image/png"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

type taskAttachment struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Size    int64  `json:"size"`
	Preview bool   `json:"preview"`
}

type taskAttachmentChange struct {
	Name    string `json:"name"`
	Removed bool   `json:"removed"`
}

const taskAttachmentJSON = `jsonb_build_object('id',f.id,'name',b.name,'size',b.size,'preview',b.preview)`

func listTaskAttachments(ctx context.Context, tx pgx.Tx, taskID int64) ([]taskAttachment, error) {
	rows, err := tx.Query(ctx, `SELECT f.id,b.name,b.size,b.preview FROM phara_task_attachments f
		JOIN phara_task_attachment_files b ON b.id=f.file_id WHERE f.task_id=$1 AND f.comment_id IS NULL ORDER BY f.id`, taskID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[taskAttachment])
}

func (s *Service) RegisterTaskAttachments(mux *http.ServeMux, directory string, limit int64) {
	if s.tasksDisabled {
		return
	}
	s.taskAttachmentLimit = limit
	const route = "/api/spaces/{space}/tasks/{task}"
	upload := s.sameOrigin(s.libraryRoute(s.uploadTaskAttachment(directory, limit, make(chan struct{}, maxConcurrentAttachmentUploads))))
	mux.HandleFunc("POST "+route+"/attachments", upload)
	mux.HandleFunc("POST "+route+"/comments/{comment}/attachments", upload)
	mux.HandleFunc("GET "+route+"/attachments/{attachment}", s.libraryRoute(s.readTaskAttachment(directory, make(chan struct{}, 2))))
	mux.HandleFunc("DELETE "+route+"/attachments/{attachment}", s.sameOrigin(s.libraryRoute(s.removeTaskAttachment)))
}

func validTaskAttachmentName(name string) bool {
	return name != "" && name != "." && name != ".." && utf8.ValidString(name) && utf8.RuneCountInString(name) <= 255 &&
		strings.IndexFunc(name, func(r rune) bool { return unicode.IsControl(r) || r == '/' || r == '\\' }) == -1
}

func (s *Service) uploadTaskAttachment(directory string, limit int64, slots chan struct{}) libraryHandler {
	return func(w http.ResponseWriter, r *http.Request, accountID, spaceID int64) {
		taskID, err := positiveID(r.PathValue("task"))
		if err != nil {
			taskError(w, err)
			return
		}
		commentID, err := optionalTaskCommentID(r.PathValue("comment"))
		if err != nil {
			taskError(w, err)
			return
		}
		name, err := url.PathUnescape(r.Header.Get("X-Phara-Filename"))
		name = strings.TrimSpace(name)
		if err != nil || !validTaskAttachmentName(name) {
			taskError(w, taskInputError("task-attachment-name"))
			return
		}
		ctx := r.Context()
		err = s.withLibraryRole(ctx, accountID, spaceID, false, func(tx pgx.Tx, role string) error {
			if role != "editor" {
				return errLibraryReadOnly
			}
			return checkTaskAttachmentWrite(ctx, tx, accountID, spaceID, taskID, commentID, false)
		})
		if err != nil {
			taskError(w, err)
			return
		}
		if r.ContentLength > limit {
			taskAttachmentTooLarge(w, limit)
			return
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			w.Header().Set("Retry-After", "5")
			respond(w, http.StatusTooManyRequests, map[string]string{"error": "attachment-upload-busy"})
			return
		}
		if !s.allowDiskUpload(w, directory, limit) {
			return
		}
		fileID, _ := newToken()
		path := filepath.Join(directory, fileID)
		file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			if !respondUploadDiskFull(w, err) {
				taskError(w, err)
			}
			return
		}
		keepFile := false
		defer func() {
			_ = file.Close()
			if !keepFile {
				_ = os.Remove(path)
			}
		}()
		size, err := io.Copy(file, http.MaxBytesReader(w, r.Body, limit))
		var tooLarge *http.MaxBytesError
		switch {
		case errors.As(err, &tooLarge):
			taskAttachmentTooLarge(w, limit)
			return
		case err != nil:
			if !respondUploadDiskFull(w, err) {
				taskError(w, err)
			}
			return
		}
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			taskError(w, err)
			return
		}
		_, preview := taskAttachmentImageConfig(file)
		if err := syncDocumentImage(file, directory); err != nil {
			if !respondUploadDiskFull(w, err) {
				taskError(w, err)
			}
			return
		}
		item := taskAttachment{Name: name, Size: size, Preview: preview}
		err = s.withLibraryRole(ctx, accountID, spaceID, true, func(tx pgx.Tx, _ string) error {
			if err := checkTaskAttachmentWrite(ctx, tx, accountID, spaceID, taskID, commentID, true); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO phara_task_attachment_files (id,name,size,preview) VALUES ($1,$2,$3,$4)`,
				fileID, name, size, preview); err != nil {
				return err
			}
			if err := tx.QueryRow(ctx, `INSERT INTO phara_task_attachments (task_id,comment_id,file_id)
				VALUES ($1,$2,$3) RETURNING id`, taskID, commentID, fileID).Scan(&item.ID); err != nil {
				return err
			}
			if commentID == nil {
				if err := s.recordTaskAttachmentChange(ctx, tx, accountID, spaceID, taskID, taskAttachmentChange{Name: name}); err != nil {
					return err
				}
			}
			// A lost commit response must not delete an attachment the database references.
			keepFile = true
			return nil
		})
		if err != nil {
			taskError(w, err)
			return
		}
		respond(w, http.StatusCreated, item)
	}
}

func taskAttachmentTooLarge(w http.ResponseWriter, limit int64) {
	respond(w, http.StatusRequestEntityTooLarge, map[string]any{"error": "task-attachment-size", "limit": limit})
}

func checkTaskAttachmentWrite(ctx context.Context, tx pgx.Tx, accountID, spaceID, taskID int64, commentID *int64, lock bool) error {
	taskQuery := `SELECT archived FROM phara_tasks WHERE id=$1 AND space_id=$2`
	if lock {
		taskQuery += " FOR UPDATE"
	}
	var archived bool
	if err := tx.QueryRow(ctx, taskQuery, taskID, spaceID).Scan(&archived); err != nil {
		return err
	}
	if archived {
		return errTaskArchived
	}
	if commentID == nil {
		return nil
	}
	commentQuery := `SELECT author_id FROM phara_task_comments WHERE task_id=$1 AND id=$2 AND removed_kind IS NULL`
	if lock {
		commentQuery += " FOR UPDATE"
	}
	var author int64
	if err := tx.QueryRow(ctx, commentQuery, taskID, *commentID).Scan(&author); err != nil {
		return err
	}
	if author != accountID {
		return errLibraryReadOnly
	}
	return nil
}

func (s *Service) readTaskAttachment(directory string, slots chan struct{}) libraryHandler {
	return func(w http.ResponseWriter, r *http.Request, accountID, spaceID int64) {
		taskID, attachmentID, err := taskAttachmentIDs(r)
		if err != nil {
			taskError(w, err)
			return
		}
		ctx := r.Context()
		var item taskAttachment
		var fileID string
		err = s.withLibraryRole(ctx, accountID, spaceID, false, func(tx pgx.Tx, _ string) error {
			return tx.QueryRow(ctx, `SELECT b.id,b.name,b.size,b.preview FROM phara_task_attachments f
				JOIN phara_task_attachment_files b ON b.id=f.file_id
				JOIN phara_tasks t ON t.id=f.task_id
				LEFT JOIN phara_task_comments c ON c.task_id=t.id AND c.id=f.comment_id
				WHERE f.id=$1 AND t.id=$2 AND t.space_id=$3 AND (f.comment_id IS NULL OR (c.id IS NOT NULL AND c.removed_kind IS NULL))`,
				attachmentID, taskID, spaceID).Scan(&fileID, &item.Name, &item.Size, &item.Preview)
		})
		if err != nil {
			taskError(w, err)
			return
		}
		file, info, err := openTaskAttachment(directory, fileID, item.Size)
		if err != nil {
			taskError(w, err)
			return
		}
		defer file.Close()
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
		if r.URL.Query().Get("preview") == "1" {
			if !item.Preview {
				taskError(w, pgx.ErrNoRows)
				return
			}
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
			case <-ctx.Done():
				return
			}
			preview, err := renderTaskAttachmentPreview(file)
			if err != nil {
				taskError(w, pgx.ErrNoRows)
				return
			}
			w.Header().Set("Content-Type", "image/png")
			http.ServeContent(w, r, "preview.png", info.ModTime(), bytes.NewReader(preview))
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": item.Name}))
		http.ServeContent(w, r, item.Name, info.ModTime(), file)
	}
}

func openTaskAttachment(directory, id string, size int64) (*os.File, os.FileInfo, error) {
	if !imageIDPattern.MatchString(id) {
		return nil, nil, errors.New("invalid attachment key")
	}
	file, err := os.Open(filepath.Join(directory, id))
	if err != nil {
		return nil, nil, err
	}
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != size {
		_ = file.Close()
		return nil, nil, errors.New("attachment differs from stored metadata")
	}
	return file, info, nil
}

func taskAttachmentImageConfig(file io.Reader) (image.Config, bool) {
	info, format, err := image.DecodeConfig(file)
	return info, err == nil && (format == "png" || format == "jpeg" || format == "gif") &&
		info.Width > 0 && info.Height > 0 && info.Width <= 8192 && info.Height <= 8192 && info.Width*info.Height <= 24_000_000
}

func renderTaskAttachmentPreview(file *os.File) ([]byte, error) {
	config, ok := taskAttachmentImageConfig(file)
	if !ok {
		return nil, errors.New("unsupported attachment preview")
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	source, _, err := image.Decode(file)
	if err != nil {
		return nil, err
	}
	const maxSide = 1024
	width, height := config.Width, config.Height
	if side := max(width, height); side > maxSide {
		width = max(1, width*maxSide/side)
		height = max(1, height*maxSide/side)
	}
	frame := image.NewNRGBA(image.Rect(0, 0, width, height))
	bounds := source.Bounds()
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			frame.Set(x, y, source.At(bounds.Min.X+x*bounds.Dx()/width, bounds.Min.Y+y*bounds.Dy()/height))
		}
	}
	var output bytes.Buffer
	err = png.Encode(&output, frame)
	return output.Bytes(), err
}

func taskAttachmentIDs(r *http.Request) (int64, int64, error) {
	taskID, err := positiveID(r.PathValue("task"))
	if err != nil {
		return 0, 0, err
	}
	attachmentID, err := positiveID(r.PathValue("attachment"))
	return taskID, attachmentID, err
}

func (s *Service) removeTaskAttachment(w http.ResponseWriter, r *http.Request, accountID, spaceID int64) {
	taskID, attachmentID, err := taskAttachmentIDs(r)
	if err != nil {
		taskError(w, err)
		return
	}
	ctx := r.Context()
	err = s.withLibraryRole(ctx, accountID, spaceID, true, func(tx pgx.Tx, _ string) error {
		if err := checkTaskAttachmentWrite(ctx, tx, accountID, spaceID, taskID, nil, true); err != nil {
			return err
		}
		name, err := detachTaskAttachment(ctx, tx, taskID, attachmentID)
		if err != nil {
			return err
		}
		return s.recordTaskAttachmentChange(ctx, tx, accountID, spaceID, taskID, taskAttachmentChange{Name: name, Removed: true})
	})
	if err != nil {
		taskError(w, err)
		return
	}
	respond(w, http.StatusOK, struct{}{})
}

func detachTaskAttachment(ctx context.Context, tx pgx.Tx, taskID, attachmentID int64) (string, error) {
	var name string
	err := tx.QueryRow(ctx, `DELETE FROM phara_task_attachments f USING phara_task_attachment_files b
		WHERE f.id=$1 AND f.task_id=$2 AND f.comment_id IS NULL AND b.id=f.file_id RETURNING b.name`, attachmentID, taskID).Scan(&name)
	return name, err
}

func (s *Service) recordTaskAttachmentChange(ctx context.Context, tx pgx.Tx, accountID, spaceID, taskID int64, change taskAttachmentChange) error {
	if _, err := tx.Exec(ctx, `UPDATE phara_tasks SET version=version+1 WHERE id=$1 AND space_id=$2`, taskID, spaceID); err != nil {
		return err
	}
	card, err := loadTaskCard(ctx, tx, spaceID, taskID, accountID)
	if err != nil {
		return err
	}
	return s.recordTaskVersion(ctx, tx, card, accountID, taskVersionChange{attachment: &change})
}
