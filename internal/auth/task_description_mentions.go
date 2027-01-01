package auth

import (
	"context"
	"errors"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"
)

var errTaskDescriptionUpgrade = errors.New("description contains structured mentions, send anchors with changed text")
var descriptionHandlePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,31}$`)

type taskDescriptionAnchor struct {
	Start          int    `json:"start"`
	End            int    `json:"end"`
	AccountID      int64  `json:"accountId"`
	HandleSnapshot string `json:"handleSnapshot"`
}

// Positions refer to Unicode code points in the trimmed stored description,
// not UTF-16 offsets or bytes. Ordinary @word text is never resolved implicitly.
func validateDescriptionAnchorShape(text string, anchors []taskDescriptionAnchor) error {
	if len(anchors) > 64 {
		return taskInputError("task-description-mentions")
	}
	chars := []rune(text)
	previous := 0
	for _, a := range anchors {
		if a.Start < previous || a.End <= a.Start || a.End > len(chars) || a.AccountID < 1 || a.AccountID > 9007199254740991 || !descriptionHandlePattern.MatchString(a.HandleSnapshot) || string(chars[a.Start:a.End]) != "@"+a.HandleSnapshot {
			return taskInputError("task-description-mentions")
		}
		if a.End < len(chars) && descriptionHandleChar(chars[a.End]) {
			return taskInputError("task-description-mentions")
		}
		if a.Start > 0 && (descriptionHandleChar(chars[a.Start-1]) || chars[a.Start-1] == '@') {
			return taskInputError("task-description-mentions")
		}
		previous = a.End
	}
	return nil
}
func descriptionHandleChar(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_'
}

type anchorIdentity struct {
	ID     int64
	Handle string
}

func validateDescriptionAnchors(ctx context.Context, tx pgx.Tx, spaceID int64, text string, next, prior []taskDescriptionAnchor, copying bool) ([]taskDescriptionAnchor, error) {
	if err := validateDescriptionAnchorShape(text, next); err != nil {
		return nil, err
	}
	if len(next) == 0 {
		return []taskDescriptionAnchor{}, nil
	}
	ids := make([]int64, 0, len(next))
	for _, a := range next {
		ids = append(ids, a.AccountID)
	}
	people, err := loadSpacePeople(ctx, tx, spaceID, ids)
	if err != nil {
		return nil, err
	}
	existing := map[anchorIdentity]int{}
	for _, a := range prior {
		existing[anchorIdentity{a.AccountID, a.HandleSnapshot}]++
	}
	result := make([]taskDescriptionAnchor, 0, len(next))
	for _, a := range next {
		key := anchorIdentity{a.AccountID, a.HandleSnapshot}
		person, available := people[a.AccountID]
		if existing[key] > 0 {
			existing[key]--
			// A previous binding survives a rename/ACL change only on its original
			// task. Copies keep an unavailable target's plain text, never its link.
			if !copying || available {
				result = append(result, a)
			}
		} else {
			if !available || person.Handle != a.HandleSnapshot {
				return nil, taskInputError("task-description-mention-recipient")
			}
			result = append(result, a)
		}
	}
	return result, nil
}
func loadDescriptionAnchors(ctx context.Context, tx pgx.Tx, taskID int64) ([]taskDescriptionAnchor, error) {
	rows, err := tx.Query(ctx, `SELECT start_pos,end_pos,account_id,handle_snapshot FROM phara_task_description_mentions WHERE task_id=$1 AND active ORDER BY start_pos`, taskID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[taskDescriptionAnchor])
}
func (s *Service) recordDescriptionAnchors(ctx context.Context, tx pgx.Tx, card taskCard, actor int64, change *taskDescriptionChange) error {
	if change == nil || (len(change.FromMentions) == 0 && len(change.ToMentions) == 0) {
		return nil
	}
	if _, err := tx.Exec(ctx, `UPDATE phara_task_description_mentions SET active=false WHERE task_id=$1 AND active`, card.ID); err != nil {
		return err
	}
	old := map[int64]bool{}
	for _, a := range change.FromMentions {
		old[a.AccountID] = true
	}
	for _, a := range change.ToMentions {
		if _, err := tx.Exec(ctx, `INSERT INTO phara_task_description_mentions(task_id,version,start_pos,end_pos,account_id,handle_snapshot) VALUES($1,$2,$3,$4,$5,$6)`, card.ID, card.Version, a.Start, a.End, a.AccountID, a.HandleSnapshot); err != nil {
			return err
		}
		if old[a.AccountID] || a.AccountID == actor {
			continue
		}
		old[a.AccountID] = true
		if err := insertDescriptionMentionNotification(ctx, tx, card, a.AccountID, s.now()); err != nil {
			return err
		}
	}
	return nil
}
func insertDescriptionMentionNotification(ctx context.Context, tx pgx.Tx, card taskCard, account int64, now time.Time) error {
	// A recipient may have been removed from the space; current ACL is checked
	// again before delivery, and the visibility view also checks it on every read.
	return captureWorkspaceAlertInsertReview(ctx,tx,"task",workspaceAlertDescriptionKindReview,`INSERT INTO phara_task_notifications(account_id,task_id,kind,description_version,created_at)
 SELECT $1,$2,'description-mention',$3,$4 WHERE EXISTS(SELECT 1 FROM phara_tasks t JOIN phara_space_member_access a ON a.space_id=t.space_id AND a.account_id=$1 WHERE t.id=$2)
 ON CONFLICT (task_id,account_id) WHERE kind='description-mention' DO NOTHING`, account, card.ID, card.Version, now)
}
func descriptionPeople(ctx context.Context, tx pgx.Tx, spaceID int64, groups ...[]taskDescriptionAnchor) (map[int64]PersonRef, error) {
	ids := []int64{}
	seen := map[int64]bool{}
	for _, group := range groups {
		for _, a := range group {
			if !seen[a.AccountID] {
				seen[a.AccountID] = true
				ids = append(ids, a.AccountID)
			}
		}
	}
	if len(ids) == 0 {
		return map[int64]PersonRef{}, nil
	}
	return loadSpacePeople(ctx, tx, spaceID, ids)
}
