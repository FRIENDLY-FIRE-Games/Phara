package auth

import (
	"context"
	"encoding/base64"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

type contentNotification struct {
	Source       string     `json:"source"`
	ID           int64      `json:"id"`
	SpaceID      int64      `json:"spaceId"`
	TaskID       *int64     `json:"taskId,omitempty"`
	DocumentID   *int64     `json:"documentId,omitempty"`
	Number       string     `json:"number,omitempty"`
	Title        string     `json:"title"`
	Kind         string     `json:"kind"`
	CreatedAt    time.Time  `json:"createdAt"`
	ReadAt       *time.Time `json:"readAt"`
	CommentID    *int64     `json:"commentId,omitempty"`
	DeadlineDate *string    `json:"deadlineDate,omitempty"`
}

const contentInboxSQL = `SELECT 'task'::text AS source,id,space_id,task_id,NULL::bigint AS document_id,number,title,kind,created_at,read_at,comment_id,to_char(deadline_date,'YYYY-MM-DD') AS deadline_date
 FROM phara_visible_task_notifications WHERE account_id=$1 AND NOT $2
 UNION ALL
 SELECT 'document',id,space_id,NULL::bigint,document_id,''::text,title,'document-mention',created_at,read_at,NULL::bigint,NULL::text
 FROM phara_visible_document_person_notifications WHERE account_id=$1`

func (s *Service) registerContentNotifications(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/content-notifications", s.listContentNotifications)
	mux.HandleFunc("PUT /api/content-notifications/{source}/{notification}/read", s.sameOrigin(s.markContentNotificationRead))
	mux.HandleFunc("PUT /api/content-notifications/read-all", s.sameOrigin(s.markAllContentNotificationsRead))
}

func contentNotificationCursor(note contentNotification) string {
	return base64.RawURLEncoding.EncodeToString([]byte(note.CreatedAt.UTC().Format(time.RFC3339Nano) + "|" + note.Source + "|" + strconv.FormatInt(note.ID, 10)))
}
func parseContentCursor(raw string) (*time.Time, string, int64, bool) {
	if raw == "" {
		return nil, "", 0, true
	}
	if len(raw) > 128 {
		return nil, "", 0, false
	}
	data, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return nil, "", 0, false
	}
	parts := strings.Split(string(data), "|")
	if len(parts) != 3 {
		return nil, "", 0, false
	}
	created, err := time.Parse(time.RFC3339Nano, parts[0])
	id, idErr := positiveID(parts[2])
	return &created, parts[1], id, err == nil && idErr == nil && (parts[1] == "task" || parts[1] == "document")
}

func (s *Service) listContentNotifications(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	created, source, id, ok := parseContentCursor(q.Get("before"))
	if !ok {
		invalidLibraryInput(w, "notification-cursor")
		return
	}
	result := struct {
		Unread        int64                 `json:"unread"`
		Notifications []contentNotification `json:"notifications,omitempty"`
		Next          *string               `json:"next"`
	}{}
	ctx := r.Context()
	err := pgx.BeginTxFunc(ctx, s.db, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM (`+contentInboxSQL+`) inbox WHERE read_at IS NULL`, account.ID, s.tasksDisabled).Scan(&result.Unread); err != nil {
			return err
		}
		if q.Get("summary") == "1" {
			return nil
		}
		rows, err := tx.Query(ctx, `SELECT * FROM (`+contentInboxSQL+`) inbox WHERE ($3::timestamptz IS NULL OR (created_at,source,id)<($3,$4,$5)) AND (NOT $6 OR read_at IS NULL) ORDER BY created_at DESC,source DESC,id DESC LIMIT $7`, account.ID, s.tasksDisabled, created, source, id, q.Get("unread") == "1", taskNotificationPageSize+1)
		if err != nil {
			return err
		}
		result.Notifications, err = pgx.CollectRows(rows, pgx.RowToStructByPos[contentNotification])
		if err != nil {
			return err
		}
		if len(result.Notifications) > taskNotificationPageSize {
			result.Notifications = result.Notifications[:taskNotificationPageSize]
			cursor := contentNotificationCursor(result.Notifications[len(result.Notifications)-1])
			result.Next = &cursor
		}
		return nil
	})
	if err != nil {
		internalError(w, err)
		return
	}
	respondAuthorizedPersonalPage(w, r, account.ID, result)
}

func (s *Service) markContentNotificationRead(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	id, err := positiveID(r.PathValue("notification"))
	if err != nil {
		invalidLibraryInput(w, "notification-id")
		return
	}
	source := r.PathValue("source")
	table, view := "", ""
	switch source {
	case "task":
		if !s.tasksDisabled {
			table, view = "phara_task_notifications", "phara_visible_task_notifications"
		}
	case "document":
		table, view = "phara_document_person_notifications", "phara_visible_document_person_notifications"
	}
	if table == "" {
		respond(w, http.StatusNotFound, map[string]string{"error": "notification-missing"})
		return
	}
	result, err := s.db.Exec(r.Context(), `UPDATE `+table+` n SET read_at=COALESCE(n.read_at,$3) WHERE n.id=$1 AND n.account_id=$2 AND EXISTS(SELECT 1 FROM `+view+` v WHERE v.id=n.id AND v.account_id=n.account_id)`, id, account.ID, s.now())
	if err != nil {
		internalError(w, err)
		return
	}
	if result.RowsAffected() == 0 {
		respond(w, http.StatusNotFound, map[string]string{"error": "notification-missing"})
		return
	}
	respond(w, http.StatusOK, map[string]bool{"read": true})
}

func markInboxRead(ctx context.Context, tx pgx.Tx, account int64, now time.Time, table, view string) (int64, error) {
	result, err := tx.Exec(ctx, `UPDATE `+table+` n SET read_at=$2 WHERE n.account_id=$1 AND n.read_at IS NULL AND EXISTS (SELECT 1 FROM `+view+` v WHERE v.id=n.id AND v.account_id=n.account_id)`, account, now)
	return result.RowsAffected(), err
}
func (s *Service) markAllContentNotificationsRead(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	var total int64
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		count, err := markInboxRead(ctx, tx, account.ID, s.now(), "phara_document_person_notifications", "phara_visible_document_person_notifications")
		if err != nil {
			return err
		}
		total += count
		if !s.tasksDisabled {
			count, err = markInboxRead(ctx, tx, account.ID, s.now(), "phara_task_notifications", "phara_visible_task_notifications")
			total += count
		}
		return err
	})
	if err != nil {
		internalError(w, err)
		return
	}
	respond(w, http.StatusOK, map[string]int64{"read": total})
}
