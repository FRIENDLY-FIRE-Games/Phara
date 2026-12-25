package auth

import (
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

const taskNotificationPageSize = 30

type taskNotification struct {
	ID                 int64      `json:"id"`
	SpaceID            int64      `json:"spaceId"`
	TaskID             int64      `json:"taskId"`
	Number             string     `json:"number"`
	Title              string     `json:"title"`
	Kind               string     `json:"kind"`
	CreatedAt          time.Time  `json:"createdAt"`
	ReadAt             *time.Time `json:"readAt"`
	CommentID          *int64     `json:"commentId,omitempty"`
	DeadlineDate       *string    `json:"deadlineDate,omitempty"`
	DescriptionVersion *int64     `json:"descriptionVersion,omitempty"`
}

func (s *Service) listTaskNotifications(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	query := r.URL.Query()
	var before *int64
	if value := query.Get("before"); value != "" {
		id, err := positiveID(value)
		if err != nil {
			invalidLibraryInput(w, "task-notification-cursor")
			return
		}
		before = &id
	}
	result := struct {
		Unread        int64              `json:"unread"`
		Notifications []taskNotification `json:"notifications,omitempty"`
		Next          *int64             `json:"next"`
	}{}
	ctx := r.Context()
	err := pgx.BeginTxFunc(ctx, s.db, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM phara_visible_task_notifications
			WHERE account_id=$1 AND read_at IS NULL`, account.ID).Scan(&result.Unread); err != nil {
			return err
		}
		if query.Get("summary") == "1" {
			return nil
		}
		rows, err := tx.Query(ctx, `SELECT id, space_id, task_id, number, title, kind, created_at, read_at, comment_id, to_char(deadline_date,'YYYY-MM-DD'),description_version
			FROM phara_visible_task_notifications WHERE account_id=$1 AND ($2::bigint IS NULL OR id<$2)
			AND (NOT $3::boolean OR read_at IS NULL)
			ORDER BY id DESC LIMIT $4`, account.ID, before, query.Get("unread") == "1", taskNotificationPageSize+1)
		if err != nil {
			return err
		}
		result.Notifications, err = pgx.CollectRows(rows, pgx.RowToStructByPos[taskNotification])
		if len(result.Notifications) > taskNotificationPageSize {
			result.Notifications = result.Notifications[:taskNotificationPageSize]
			result.Next = &result.Notifications[taskNotificationPageSize-1].ID
		}
		return err
	})
	if err != nil {
		internalError(w, err)
		return
	}
	respond(w, http.StatusOK, result)
}

func (s *Service) markTaskNotificationRead(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	id, err := positiveID(r.PathValue("notification"))
	if err != nil {
		invalidLibraryInput(w, "task-notification-id")
		return
	}
	result, err := s.db.Exec(r.Context(), `UPDATE phara_task_notifications n SET read_at=COALESCE(n.read_at,$3)
		WHERE n.id=$1 AND n.account_id=$2 AND EXISTS (
			SELECT 1 FROM phara_visible_task_notifications v WHERE v.id=n.id AND v.account_id=n.account_id
		)`, id, account.ID, s.now())
	if err != nil {
		internalError(w, err)
		return
	}
	if result.RowsAffected() == 0 {
		respond(w, http.StatusNotFound, map[string]string{"error": "task-notification-missing"})
		return
	}
	respond(w, http.StatusOK, map[string]bool{"read": true})
}

// Bulk marking uses the same visibility predicate as a single notification; it
// also covers unread rows beyond the current page and never touches other users.
func (s *Service) markAllTaskNotificationsRead(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	result, err := s.db.Exec(r.Context(), `UPDATE phara_task_notifications n SET read_at=$2
		WHERE n.account_id=$1 AND n.read_at IS NULL AND EXISTS (
			SELECT 1 FROM phara_visible_task_notifications v WHERE v.id=n.id AND v.account_id=n.account_id
		)`, account.ID, s.now())
	if err != nil {
		internalError(w, err)
		return
	}
	respond(w, http.StatusOK, map[string]int64{"read": result.RowsAffected()})
}

func (s *Service) setTaskNotificationPreference(w http.ResponseWriter, r *http.Request, accountID, spaceID int64) {
	taskID, err := positiveID(r.PathValue("task"))
	if err != nil {
		taskError(w, err)
		return
	}
	var input struct{ Muted *bool }
	if !readRequest(w, r, &input) {
		return
	}
	if input.Muted == nil {
		invalidLibraryInput(w, "task-notification-preference")
		return
	}
	ctx := r.Context()
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := lockLibraryPolicy(ctx, tx, spaceID); err != nil {
			return err
		}
		if _, err := libraryRole(ctx, tx, accountID, spaceID); err != nil {
			return err
		}
		// Serialize the preference change with new comments and status changes.
		var id int64
		if err := tx.QueryRow(ctx, `SELECT id FROM phara_tasks WHERE id=$1 AND space_id=$2 FOR UPDATE`, taskID, spaceID).Scan(&id); err != nil {
			return err
		}
		if *input.Muted {
			_, err := tx.Exec(ctx, `INSERT INTO phara_task_notification_mutes (task_id, account_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, id, accountID)
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM phara_task_notification_mutes WHERE task_id=$1 AND account_id=$2`, id, accountID)
		return err
	})
	if err != nil {
		taskError(w, err)
		return
	}
	respond(w, http.StatusOK, map[string]bool{"muted": *input.Muted})
}
