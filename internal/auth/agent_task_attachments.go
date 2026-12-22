package auth

import (
	"context"
	"errors"
	"slices"

	"github.com/jackc/pgx/v5"
)

type agentAttachmentSpace struct {
	ID, SpaceID int64
}

func agentAttachmentSpaces(ctx context.Context, tx pgx.Tx, ids []int64) ([]agentAttachmentSpace, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := tx.Query(ctx, `SELECT requested.id,COALESCE(t.space_id,0) FROM unnest($1::bigint[]) requested(id)
		LEFT JOIN phara_task_attachments a ON a.id=requested.id LEFT JOIN phara_tasks t ON t.id=a.task_id ORDER BY requested.id`, ids)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[agentAttachmentSpace])
}

// Recheck comment visibility and hold the attachment and comment through dispatch or copying.
func readAgentAttachment(ctx context.Context, tx pgx.Tx, id, space int64) (taskAttachment, int64, string, error) {
	item := taskAttachment{ID: id}
	var task int64
	var key string
	err := tx.QueryRow(ctx, `SELECT t.id,b.id,b.name,b.size,b.preview FROM phara_task_attachments a
		JOIN phara_tasks t ON t.id=a.task_id JOIN phara_task_attachment_files b ON b.id=a.file_id
		WHERE a.id=$1 AND t.space_id=$2 AND (a.comment_id IS NULL OR EXISTS (
			SELECT 1 FROM phara_task_comments c WHERE c.task_id=t.id AND c.id=a.comment_id AND c.removed_kind IS NULL FOR SHARE))
		FOR SHARE OF a`, id, space).Scan(&task, &key, &item.Name, &item.Size, &item.Preview)
	return item, task, key, err
}

func (q *agentQueue) offerAgentAttachment(ctx context.Context, tx pgx.Tx, claim agentClaim, actor int64,
	source agentAttachmentSpace, allowed bool) (taskAttachment, string, error) {
	role, err := libraryRole(ctx, tx, actor, source.SpaceID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && role != "editor") {
		return taskAttachment{}, "attachment-source-unavailable", nil
	}
	if err != nil {
		return taskAttachment{}, "", err
	}
	item, task, _, err := readAgentAttachment(ctx, tx, source.ID, source.SpaceID)
	if errors.Is(err, pgx.ErrNoRows) {
		return taskAttachment{}, "attachment-source-unavailable", nil
	}
	if err != nil {
		return taskAttachment{}, "", err
	}
	if !allowed {
		return taskAttachment{}, "attachment-source-transfer", nil
	}
	err = q.auditAgentTask(ctx, tx, agentClaim{job: claim.job, space: source.SpaceID, task: task}, actor, "task.agent.read")
	return item, "", err
}

func validAgentAttachmentEdit(edit agentTaskEdit, preparation agentPreparation) bool {
	ids := append(slices.Clone(edit.CopyAttachmentIDs), edit.RemoveAttachmentIDs...)
	if len(ids) > maxAgentPages {
		return false
	}
	slices.Sort(ids)
	if len(slices.Compact(ids)) != len(ids) {
		return false
	}
	for _, id := range edit.CopyAttachmentIDs {
		if preparation.copyAttachments[id] == 0 {
			return false
		}
	}
	for _, id := range edit.RemoveAttachmentIDs {
		if !slices.ContainsFunc(preparation.removeAttachments, func(item taskAttachment) bool { return item.ID == id }) {
			return false
		}
	}
	return true
}

func (q *agentQueue) applyAgentAttachments(ctx context.Context, tx pgx.Tx, claim agentClaim, preparation agentPreparation,
	edit agentTaskEdit, version int64) (int64, error) {
	ids := append(slices.Clone(edit.CopyAttachmentIDs), edit.RemoveAttachmentIDs...)
	// Copy and removal can touch the same source links across different jobs.
	if _, err := tx.Exec(ctx, "SELECT id FROM phara_task_attachments WHERE id=ANY($1) ORDER BY id FOR UPDATE", ids); err != nil {
		return version, err
	}
	for _, id := range edit.RemoveAttachmentIDs {
		name, err := detachTaskAttachment(ctx, tx, claim.task, id)
		if err != nil {
			return version, err
		}
		if err := q.recordTaskAttachmentChange(ctx, tx, preparation.actor, claim.space, claim.task, taskAttachmentChange{Name: name, Removed: true}); err != nil {
			return version, err
		}
		version++
	}
	for _, id := range edit.CopyAttachmentIDs {
		space := preparation.copyAttachments[id]
		role, err := libraryRole(ctx, tx, preparation.actor, space)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && role != "editor") {
			return version, errTaskCopyAttachment
		}
		if err != nil {
			return version, err
		}
		item, _, key, err := readAgentAttachment(ctx, tx, id, space)
		if err != nil {
			return version, err
		}
		inserted, err := tx.Exec(ctx, `INSERT INTO phara_task_attachments (task_id,file_id) SELECT $1,$2 WHERE NOT EXISTS (
			SELECT 1 FROM phara_task_attachments WHERE task_id=$1 AND file_id=$2 AND comment_id IS NULL)`, claim.task, key)
		if err != nil {
			return version, err
		}
		if inserted.RowsAffected() == 0 {
			continue
		}
		if err := q.recordTaskAttachmentChange(ctx, tx, preparation.actor, claim.space, claim.task, taskAttachmentChange{Name: item.Name}); err != nil {
			return version, err
		}
		version++
	}
	return version, nil
}
