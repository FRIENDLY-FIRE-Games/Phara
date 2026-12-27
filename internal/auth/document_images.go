package auth

import (
	"context"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"

	"github.com/jackc/pgx/v5"
)

const maxDocumentImageBytes = 10 << 20

func (s *Service) RegisterDocumentImages(mux *http.ServeMux, directory string) {
	decodeSlots := make(chan struct{}, 2)
	mux.HandleFunc("POST /api/spaces/{space}/documents/{document}/images",
		s.sameOrigin(s.libraryRoute(s.uploadDocumentImage(directory, decodeSlots, make(chan struct{}, maxConcurrentDocumentUploads)))))
	mux.HandleFunc("GET /api/spaces/{space}/documents/{document}/images/{image}",
		s.libraryRoute(s.readDocumentImage(directory)))
}

func (s *Service) uploadDocumentImage(directory string, decodeSlots, uploadSlots chan struct{}) libraryHandler {
	return func(w http.ResponseWriter, r *http.Request, accountID, spaceID int64) {
		docID, err := positiveID(r.PathValue("document"))
		if err != nil {
			libraryError(w, err)
			return
		}
		ctx := r.Context()
		err = s.withLibraryRole(ctx, accountID, spaceID, false, func(tx pgx.Tx, role string) error {
			if role != "editor" {
				return errLibraryReadOnly
			}
			var id int64
			return tx.QueryRow(ctx, `SELECT d.id FROM phara_documents d WHERE d.id=$1 AND d.space_id=$2
				AND (d.version>0 OR EXISTS (SELECT 1 FROM phara_document_drafts draft
					WHERE draft.document_id=d.id AND draft.author_id=$3))`, docID, spaceID, accountID).Scan(&id)
		})
		if err != nil {
			libraryError(w, err)
			return
		}
		if r.ContentLength > maxDocumentImageBytes {
			respond(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "document-image-size"})
			return
		}
		select {
		case uploadSlots <- struct{}{}:
			defer func() { <-uploadSlots }()
		default:
			w.Header().Set("Retry-After", "5")
			respond(w, http.StatusTooManyRequests, map[string]string{"error": "document-image-upload-busy"})
			return
		}
		if !s.allowDiskUpload(w, directory, 0) {
			return
		}
		id, _ := newToken()
		path := filepath.Join(directory, id)
		file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			if !respondUploadDiskFull(w, err) {
				internalError(w, err)
			}
			return
		}
		metadataWritten := false
		defer func() {
			_ = file.Close()
			if !metadataWritten {
				_ = os.Remove(path)
			}
		}()
		size, err := io.Copy(file, io.LimitReader(r.Body, maxDocumentImageBytes+1))
		if err != nil {
			if !respondUploadDiskFull(w, err) {
				internalError(w, err)
			}
			return
		}
		if size > maxDocumentImageBytes {
			respond(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "document-image-size"})
			return
		}
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			internalError(w, err)
			return
		}
		info, format, err := image.DecodeConfig(file)
		if err != nil || (format != "png" && format != "jpeg") || info.Width < 1 || info.Height < 1 ||
			info.Width > 8192 || info.Height > 8192 || info.Width*info.Height > 24_000_000 {
			invalidLibraryInput(w, "document-image-type")
			return
		}
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			internalError(w, err)
			return
		}
		// Limit simultaneous full decodes because pixel memory can exceed the upload size.
		select {
		case decodeSlots <- struct{}{}:
		case <-ctx.Done():
			return
		}
		_, _, err = image.Decode(file)
		<-decodeSlots
		if err != nil {
			invalidLibraryInput(w, "document-image-type")
			return
		}
		if err := syncDocumentImage(file, directory); err != nil {
			if !respondUploadDiskFull(w, err) {
				internalError(w, err)
			}
			return
		}
		err = s.withLibraryRole(ctx, accountID, spaceID, true, func(tx pgx.Tx, _ string) error {
			if _, _, _, _, err := lockDocument(ctx, tx, spaceID, docID, accountID); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `INSERT INTO phara_document_images (id,document_id,uploader_id,content_type,size)
				VALUES ($1,$2,$3,$4,$5)`, id, docID, accountID, "image/"+format, size)
			if err != nil {
				return err
			}
			err = auditDocument(ctx, tx, s.now(), accountID, spaceID, docID, "document.image.upload", "web")
			// Keep the file if the database may already have committed the upload.
			metadataWritten = err == nil
			return err
		})
		if err != nil {
			libraryError(w, err)
			return
		}
		respond(w, http.StatusCreated, map[string]string{"src": documentImageURL(spaceID, docID, id)})
	}
}

func syncDocumentImage(file *os.File, directory string) error {
	if err := file.Sync(); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if runtime.GOOS == "windows" {
		return nil
	}
	dir, err := os.Open(directory)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

func documentImageURL(spaceID, docID int64, id string) string {
	return fmt.Sprintf("/api/spaces/%d/documents/%d/images/%s", spaceID, docID, id)
}

func (s *Service) readDocumentImage(directory string) libraryHandler {
	return func(w http.ResponseWriter, r *http.Request, accountID, spaceID int64) {
		docID, err := positiveID(r.PathValue("document"))
		id := r.PathValue("image")
		if err != nil || !imageIDPattern.MatchString(id) {
			libraryError(w, pgx.ErrNoRows)
			return
		}
		var version int64
		if raw := r.URL.Query().Get("version"); raw != "" {
			version, err = positiveID(raw)
			if err != nil {
				libraryError(w, err)
				return
			}
		}
		ctx := r.Context()
		var contentType string
		var size int64
		err = s.withLibraryRole(ctx, accountID, spaceID, false, func(tx pgx.Tx, role string) error {
			return tx.QueryRow(ctx, `SELECT img.content_type,img.size
				FROM phara_document_images img JOIN phara_documents d ON d.id=img.document_id
				WHERE img.id=$1 AND d.id=$2 AND d.space_id=$3 AND (
					EXISTS (SELECT 1 FROM phara_document_version_images v
						WHERE v.document_id=d.id AND v.version=COALESCE(NULLIF($7::bigint,0),d.version)
						AND v.version<=d.version AND v.image_id=img.id)
					OR ($7=0 AND $4 AND (img.uploader_id=$5 OR EXISTS (
						SELECT 1 FROM phara_document_drafts draft WHERE draft.document_id=d.id AND draft.author_id=$5
						AND jsonb_path_exists(draft.body, '$.** ? (@.type == "image" && @.attrs.src == $src)',
							jsonb_build_object('src',$6::text))
					)))
				)`, id, docID, spaceID, role == "editor", accountID, documentImageURL(spaceID, docID, id), version).
				Scan(&contentType, &size)
		})
		if err != nil {
			libraryError(w, err)
			return
		}
		file, err := os.Open(filepath.Join(directory, id))
		if err != nil {
			internalError(w, err)
			return
		}
		defer file.Close()
		info, err := file.Stat()
		if err != nil || !info.Mode().IsRegular() || info.Size() != size {
			internalError(w, fmt.Errorf("image file does not match stored size"))
			return
		}
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
		http.ServeContent(w, r, id, info.ModTime(), file)
	}
}

func validateDocumentImages(ctx context.Context, tx pgx.Tx, accountID, spaceID, docID int64, images []imagePointer) error {
	if len(images) == 0 {
		return nil
	}
	unique := make(map[string]bool, len(images))
	ids := make([]string, 0, len(images))
	for _, img := range images {
		if img.DocumentID != docID || img.SpaceID != spaceID {
			return errDocumentImage
		}
		if !unique[img.ID] {
			unique[img.ID] = true
			ids = append(ids, img.ID)
		}
	}
	var count int
	err := tx.QueryRow(ctx, `SELECT count(*) FROM phara_document_images img
		WHERE img.document_id=$1 AND img.id=ANY($2) AND (img.uploader_id=$3 OR EXISTS (
			SELECT 1 FROM phara_document_version_images v WHERE v.document_id=$1 AND v.image_id=img.id))`,
		docID, ids, accountID).Scan(&count)
	if err != nil {
		return err
	}
	if count != len(ids) {
		return errDocumentImage
	}
	return nil
}
