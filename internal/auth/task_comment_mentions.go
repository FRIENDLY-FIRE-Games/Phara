package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

var errTaskMentionRecipient = errors.New("mentioned account cannot read this task")

type taskMentionRecipient struct {
	PersonRef
	Email string `json:"email,omitempty"`
}

const taskMentionRecipients = `FROM phara_space_member_access a JOIN phara_accounts p ON p.id=a.account_id
	WHERE a.space_id=$1 AND NOT EXISTS (SELECT 1 FROM phara_service_accounts sa WHERE sa.account_id=a.account_id)`

func (s *Service) listTaskMentionRecipients(w http.ResponseWriter, r *http.Request, accountID, spaceID int64) {
	id, err := positiveID(r.PathValue("task"))
	if err != nil {
		taskError(w, err)
		return
	}
	query := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(r.URL.Query().Get("q")), "@"))
	if len(query) > 320 || strings.ContainsRune(query, 0) {
		invalidLibraryInput(w, "task-mention-search")
		return
	}
	var recipients []taskMentionRecipient
	ctx := r.Context()
	err = s.withLibraryRole(ctx, accountID, spaceID, false, func(tx pgx.Tx, role string) error {
		var archived bool
		if err := tx.QueryRow(ctx, `SELECT archived FROM phara_tasks WHERE id=$1 AND space_id=$2`, id, spaceID).Scan(&archived); err != nil {
			return err
		}
		if role != "editor" {
			return errLibraryReadOnly
		}
		if archived {
			return errTaskArchived
		}
		if err := s.permitMentionSearch(accountID); err != nil {
			return err
		}
		// Preserve the established authorized email lookup for older clients.
		rows, err := tx.Query(ctx, `SELECT a.account_id,p.email,phara_space_person_json($1,a.account_id) `+taskMentionRecipients+`
            AND (strpos(p.email,$2)>0 OR EXISTS(SELECT 1 FROM phara_account_profiles profile WHERE profile.account_id=a.account_id
                AND (strpos(profile.handle,$2)>0 OR strpos(lower(profile.display_name),$2)>0)))
            ORDER BY CASE WHEN EXISTS(SELECT 1 FROM phara_account_profiles profile WHERE profile.account_id=a.account_id AND profile.handle=$2) THEN 0 ELSE 1 END,p.email LIMIT 20`, spaceID, query)
		if err != nil {
			return err
		}
		defer rows.Close()
		recipients = []taskMentionRecipient{}
		for rows.Next() {
			var id int64
			var email string
			var profile *PersonRef
			if err := rows.Scan(&id, &email, &profile); err != nil {
				return err
			}
			if profile == nil {
				continue
			}
			recipients = append(recipients, taskMentionRecipient{PersonRef: *profile, Email: email})
		}
		return rows.Err()
	})
	if err != nil {
		if errors.Is(err, errMentionRate) {
			respond(w, http.StatusTooManyRequests, map[string]string{"error": "mention-rate"})
			return
		}
		taskError(w, err)
		return
	}
	respond(w, http.StatusOK, recipients)
}

func replaceTaskCommentMentions(ctx context.Context, tx pgx.Tx, spaceID, taskID, commentID int64, recipients []int64, now time.Time) (bool, error) {
	if recipients == nil {
		return false, nil
	}
	var valid bool
	err := tx.QueryRow(ctx, `SELECT NOT EXISTS (
		SELECT 1 FROM unnest($2::bigint[]) AS selected(id)
		WHERE NOT EXISTS (SELECT 1 `+taskMentionRecipients+` AND a.account_id=selected.id)
		AND NOT EXISTS (SELECT 1 FROM phara_task_comment_mentions m WHERE m.comment_id=$3 AND m.account_id=selected.id)
	)`, spaceID, recipients, commentID).Scan(&valid)
	if err != nil {
		return false, err
	}
	if !valid {
		return false, errTaskMentionRecipient
	}
	removed, err := tx.Exec(ctx, `DELETE FROM phara_task_comment_mentions WHERE comment_id=$1 AND NOT (account_id=ANY($2))`, commentID, recipients)
	if err != nil {
		return false, err
	}
	// An address added to an older comment should appear with the newest unread notifications.
	const insert = `WITH added AS (
		INSERT INTO phara_task_comment_mentions (comment_id,account_id)
		SELECT $1,id FROM unnest($2::bigint[]) AS selected(id) ON CONFLICT DO NOTHING RETURNING account_id
	)
	INSERT INTO phara_task_notifications (account_id,task_id,kind,comment_id,created_at)
	SELECT account_id,$3,'mention',$1,$4 FROM added
	ON CONFLICT (comment_id,account_id) WHERE comment_id IS NOT NULL DO UPDATE
	SET id=DEFAULT, created_at=EXCLUDED.created_at, read_at=NULL`
	if sources, _ := ctx.Value(workspaceAlertSourceContextKey{}).(*workspaceAlertSourceCollector); sources != nil {
		rows, err := tx.Query(ctx, insert+" RETURNING id,account_id,created_at", commentID, recipients, taskID, now)
		if err != nil { return false, err }
		defer rows.Close()
		var count int64
		for rows.Next() {
			event := workspaceAlertSourceReview{Source: "task"}
			if err := rows.Scan(&event.NotificationID, &event.AccountID, &event.CreatedAt); err != nil { return false, err }
			sources.add(event)
			count++
		}
		return removed.RowsAffected() > 0 || count > 0, rows.Err()
	}
	added, err := tx.Exec(ctx, insert, commentID, recipients, taskID, now)
	return removed.RowsAffected() > 0 || added.RowsAffected() > 0, err
}
