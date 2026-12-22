package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"mime"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func verifyTaskAttachments(t *testing.T, ctx context.Context, db *pgxpool.Pool,
	request func(int, string, string, string) *httptest.ResponseRecorder,
	upload func(int, string, string, []byte, bool) *httptest.ResponseRecorder, limit int64) {
	var spaceID int64
	if err := db.QueryRow(ctx, `INSERT INTO phara_spaces (name,owner_id) VALUES ('Attachments',1) RETURNING id`).Scan(&spaceID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO phara_space_domains (space_id,domain) VALUES ($1,'example.test')`, spaceID); err != nil {
		t.Fatal(err)
	}
	var teamID int64
	if err := db.QueryRow(ctx, `INSERT INTO phara_teams (name) VALUES ('Attachment owners') RETURNING id`).Scan(&teamID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO phara_team_members (team_id,account_id) VALUES ($1,1)`, teamID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO phara_space_teams (space_id,team_id,role) VALUES ($1,1,'editor'),($1,2,'reader'),($1,$2,'reader')`, spaceID, teamID); err != nil {
		t.Fatal(err)
	}
	space := fmt.Sprintf("/api/spaces/%d", spaceID)
	tasks := space + "/tasks"
	type attachment struct {
		ID      int64
		Name    string
		Size    int64
		Preview bool
	}
	type card struct {
		ID, Version, AttachmentMaxBytes int64
		Attachments                     []attachment
		History                         []struct {
			Author           string
			CreatedAt        string
			AttachmentChange *struct {
				Name    string
				Removed bool
			}
		}
	}
	type comment struct {
		ID          int64
		Attachments []attachment
	}

	parse := func(response *httptest.ResponseRecorder, status int, dest any) {
		t.Helper()
		if response.Code != status {
			t.Fatalf("got HTTP %d, want %d: %s", response.Code, status, response.Body)
		}
		if dest != nil {
			if err := json.Unmarshal(response.Body.Bytes(), dest); err != nil {
				t.Fatal(err)
			}
		}
	}
	parse(request(0, http.MethodPut, tasks+"/settings", `{"code":"FILES"}`), http.StatusOK, nil)
	var task card
	parse(request(1, http.MethodPost, tasks, `{"title":"Test attachments"}`), http.StatusCreated, &task)
	taskPath := fmt.Sprintf("%s/%d", tasks, task.ID)
	files := taskPath + "/attachments"
	comments := taskPath + "/comments"
	path := func(file attachment) string { return fmt.Sprintf("%s/%d", files, file.ID) }

	var original bytes.Buffer
	raster := image.NewRGBA(image.Rect(0, 0, 2, 1))
	raster.Set(1, 0, color.RGBA{R: 190, A: 255})
	if err := png.Encode(&original, raster); err != nil {
		t.Fatal(err)
	}
	var picture attachment
	parse(upload(2, files, "image.png", original.Bytes(), false), http.StatusForbidden, nil)
	parse(upload(1, files, "../image.png", original.Bytes(), false), http.StatusBadRequest, nil)
	parse(upload(1, files, "large.bin", make([]byte, limit+1), false), http.StatusRequestEntityTooLarge, nil)
	parse(upload(1, files, "streamed.bin", make([]byte, limit+1), true), http.StatusRequestEntityTooLarge, nil)
	parse(upload(1, files, "картинка.png", original.Bytes(), false), http.StatusCreated, &picture)
	if !picture.Preview || picture.Name != "картинка.png" {
		t.Fatalf("unexpected image metadata: %+v", picture)
	}

	html := []byte("<html><script>1</script></html>")
	var data attachment
	parse(upload(1, files, "example.html", html, false), http.StatusCreated, &data)
	var empty attachment
	parse(upload(1, files, "empty.dat", nil, false), http.StatusCreated, &empty)
	rec := request(2, http.MethodGet, path(empty), "")
	parse(rec, http.StatusOK, nil)
	if rec.Body.Len() != 0 {
		t.Fatal("empty file acquired a body")
	}
	rec = request(2, http.MethodGet, path(data), "")
	parse(rec, http.StatusOK, nil)
	disposition, parameters, err := mime.ParseMediaType(rec.Header().Get("Content-Disposition"))
	if err != nil || disposition != "attachment" || parameters["filename"] != data.Name ||
		rec.Header().Get("Content-Type") != "application/octet-stream" || !bytes.Equal(rec.Body.Bytes(), html) {
		t.Fatalf("invalid download response: %v", rec.Header())
	}
	rec = request(2, http.MethodGet, path(picture)+"?preview=1", "")
	parse(rec, http.StatusOK, nil)
	if img, err := png.Decode(rec.Body); err != nil || img.Bounds().Dx() != 2 || rec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("invalid raster preview: %v", err)
	}
	parse(request(2, http.MethodGet, path(data)+"?preview=1", ""), http.StatusNotFound, nil)

	var note comment
	parse(request(1, http.MethodPost, comments, `{"requestId":"attachment-comment","body":"A comment"}`), http.StatusOK, &note)
	commentPath := fmt.Sprintf("%s/%d", comments, note.ID)
	var commented attachment
	parse(upload(0, commentPath+"/attachments", "by-owner.png", original.Bytes(), false), http.StatusForbidden, nil)
	parse(upload(1, commentPath+"/attachments", "comment.png", original.Bytes(), false), http.StatusCreated, &commented)
	var page struct{ Comments []comment }
	parse(request(2, http.MethodGet, comments, ""), http.StatusOK, &page)
	if len(page.Comments) != 1 || len(page.Comments[0].Attachments) != 1 || page.Comments[0].Attachments[0].ID != commented.ID {
		t.Fatalf("comment attachment was omitted: %+v", page)
	}
	parse(request(2, http.MethodGet, path(commented), ""), http.StatusOK, nil)
	parse(request(0, http.MethodPost, commentPath+"/hide", `{"version":1}`), http.StatusOK, nil)
	parse(request(2, http.MethodGet, path(commented), ""), http.StatusNotFound, nil)
	parse(request(2, http.MethodGet, path(commented)+"?preview=1", ""), http.StatusNotFound, nil)
	page.Comments = nil
	parse(request(2, http.MethodGet, comments, ""), http.StatusOK, &page)
	if len(page.Comments) != 1 || len(page.Comments[0].Attachments) != 0 {
		t.Fatalf("hidden comment exposed attachment: %+v", page)
	}

	parse(request(2, http.MethodGet, taskPath, ""), http.StatusOK, &task)
	if task.Version != 4 || task.AttachmentMaxBytes != limit || len(task.Attachments) != 3 {
		t.Fatalf("bad detail metadata: %+v", task)
	}
	parse(request(1, http.MethodPut, taskPath, `{"version":4,"archived":true}`), http.StatusOK, nil)
	parse(upload(1, files, "archived.bin", html, false), http.StatusConflict, nil)
	parse(request(2, http.MethodGet, path(data), ""), http.StatusOK, nil)
	parse(request(1, http.MethodPut, taskPath, `{"version":5,"archived":false}`), http.StatusOK, nil)
	parse(request(2, http.MethodDelete, path(picture), ""), http.StatusForbidden, nil)
	parse(request(1, http.MethodDelete, path(picture), ""), http.StatusOK, nil)
	parse(request(2, http.MethodGet, path(picture)+"?preview=1", ""), http.StatusNotFound, nil)
	parse(request(2, http.MethodGet, path(picture), ""), http.StatusNotFound, nil)
	parse(request(2, http.MethodGet, taskPath, ""), http.StatusOK, &task)
	entry := task.History[0]
	if task.Version != 7 || entry.AttachmentChange == nil || !entry.AttachmentChange.Removed ||
		entry.AttachmentChange.Name != picture.Name || entry.Author != "editor@example.test" || entry.CreatedAt == "" {
		t.Fatalf("bad removal history: %+v", task.History)
	}
	var backedUp int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM phara_task_attachment_files b
		JOIN phara_attachment_inventory i ON i.id=b.id WHERE b.name IN ('example.html','empty.dat')`).Scan(&backedUp); err != nil || backedUp != 2 {
		t.Fatalf("backup inventory missed attached files: %d (%v)", backedUp, err)
	}

	if _, err := db.Exec(ctx, "DELETE FROM phara_space_teams WHERE space_id=$1 AND team_id=2", spaceID); err != nil {
		t.Fatal(err)
	}
	parse(request(2, http.MethodGet, path(data), ""), http.StatusNotFound, nil)
	parse(request(3, http.MethodGet, path(data), ""), http.StatusNotFound, nil)
	foreign := strings.Replace(path(data), space, "/api/spaces/2", 1)
	parse(request(1, http.MethodGet, foreign, ""), http.StatusNotFound, nil)

}
