package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

const taskCommentPageSize = 30

var (
	taskCommentRequestID       = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	errTaskCommentConflict     = errors.New("comment version changed")
	errTaskCommentUnavailable  = errors.New("comment is no longer visible")
	errCommentMentionsConflict = errors.New("comment mentions require a compatible client")
)

type taskComment struct {
	ID           int64                  `json:"id"`
	Version      int64                  `json:"version"`
	Author       string                 `json:"author"`
	AuthorPerson *PersonRef             `json:"authorPerson"`
	CreatedAt    time.Time              `json:"createdAt"`
	EditedAt     *time.Time             `json:"editedAt,omitempty"`
	State        string                 `json:"state"`
	Body         *string                `json:"body,omitempty"`
	CanEdit      bool                   `json:"canEdit"`
	CanHide      bool                   `json:"canHide"`
	Mentions     []taskMentionRecipient `json:"mentions,omitempty"`
	BodyMentions []commentMentionAnchor `json:"bodyMentions,omitempty"`
	BodyRich     json.RawMessage        `json:"bodyRich,omitempty"`
	Attachments  []taskAttachment       `json:"attachments,omitempty"`
}

type taskCommentPage struct {
	Comments []taskComment `json:"comments"`
	Previous *int64        `json:"previous"`
	CanWrite bool          `json:"canWrite"`
}

type taskCommentInput struct {
	Body         string
	Version      int64
	RequestID    string
	MentionIDs   []int64
	BodyMentions []commentMentionAnchor
	BodyRich     json.RawMessage
}

type taskCommentAccess struct {
	write    bool
	moderate bool
	archived bool
}

const taskCommentSelect = `SELECT c.id, c.version, a.email, phara_space_person_json(t.space_id,c.author_id), c.created_at, c.edited_at,
	COALESCE(c.removed_kind,'visible'), CASE WHEN c.removed_kind IS NULL THEN c.body END,
	$4::boolean AND c.author_id=$3 AND c.removed_kind IS NULL,
	$5::boolean AND c.author_id<>$3 AND c.removed_kind IS NULL,
	CASE WHEN c.removed_kind IS NULL THEN (SELECT jsonb_agg(COALESCE(phara_space_person_json(t.space_id,m.account_id) || jsonb_build_object('email',p.email),jsonb_build_object('id',p.id)) ORDER BY p.id)
        FROM phara_task_comment_mentions m JOIN phara_accounts p ON p.id=m.account_id WHERE m.comment_id=c.id) END,
    CASE WHEN c.removed_kind IS NULL THEN c.body_mentions ELSE '[]'::jsonb END,
	CASE WHEN c.removed_kind IS NULL THEN c.body_rich END,
	CASE WHEN c.removed_kind IS NULL THEN (SELECT jsonb_agg(` + taskAttachmentJSON + ` ORDER BY f.id)
		FROM phara_task_attachments f JOIN phara_task_attachment_files b ON b.id=f.file_id WHERE f.comment_id=c.id AND f.task_id=c.task_id) END
	FROM phara_task_comments c JOIN phara_accounts a ON a.id=c.author_id JOIN phara_tasks t ON t.id=c.task_id WHERE c.task_id=$1`

func (s *Service) taskComments(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	spaceID, spaceErr := positiveID(r.PathValue("space"))
	taskID, taskErr := positiveID(r.PathValue("task"))
	if spaceErr != nil || taskErr != nil {
		taskError(w, pgx.ErrNoRows)
		return
	}
	var commentID int64
	if path := r.PathValue("comment"); path != "" {
		id, err := positiveID(path)
		if err != nil {
			taskError(w, err)
			return
		}
		commentID = id
	}
	write := r.Method != http.MethodGet && r.Method != http.MethodHead
	hide := r.Method == http.MethodPost && commentID != 0
	var input taskCommentInput
	var before, at *int64
	options := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	if write {
		if !readJSON(w, r, &input, 64<<10) {
			return
		}
		options = pgx.TxOptions{}
		input.Body = strings.TrimSpace(input.Body)
		creating := commentID == 0
		validBody := input.Body != "" && utf8.RuneCountInString(input.Body) <= 4000 && !strings.ContainsRune(input.Body, 0)
		if (creating && !taskCommentRequestID.MatchString(input.RequestID)) ||
			(!creating && input.Version < 1) || ((creating || r.Method == http.MethodPut) && !validBody) {
			invalidLibraryInput(w, "task-comment")
			return
		}
	} else {
		query := r.URL.Query()
		var err error
		before, err = optionalTaskCommentID(query.Get("before"))
		if err == nil {
			at, err = optionalTaskCommentID(query.Get("at"))
		}
		if err != nil || (before != nil && at != nil) {
			invalidLibraryInput(w, "task-comment-cursor")
			return
		}
	}

	ctx := r.Context()
	alertBroker := s.workspaceAlertReviewBroker
	ctx, alertSources := collectWorkspaceAlertSourcesReview(ctx, write && alertBroker != nil)
	var page taskCommentPage
	var comment taskComment
	err := pgx.BeginTxFunc(ctx, s.db, options, func(tx pgx.Tx) error {
		access, err := loadTaskCommentAccess(ctx, tx, account, spaceID, taskID, write)
		if err != nil {
			return err
		}
		if !write {
			page, err = listTaskComments(ctx, tx, taskID, before, at, account.ID, access)
			return err
		}
		if access.archived {
			return errTaskArchived
		}
		if (hide && !access.moderate) || (!hide && !access.write) {
			return errLibraryReadOnly
		}
		if commentID == 0 {
			commentID, err = insertTaskComment(ctx, tx, spaceID, taskID, account.ID, input, s.now())
		} else {
			err = updateTaskComment(ctx, tx, spaceID, taskID, commentID, account.ID, input, r.Method, hide, s.now())
		}
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, taskCommentSelect+` AND c.id=$2`, taskID, commentID, account.ID, access.write, access.moderate)
		if err != nil {
			return err
		}
		comment, err = pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[taskComment])
		return err
	})
	publishWorkspaceAlertSourcesToBrokerReview(err, alertSources, alertBroker)
	switch {
	case errors.Is(err, errCommentMentionsConflict):
		respond(w, http.StatusConflict, map[string]string{"error": "comment-mentions-conflict"})
	case errors.Is(err, errTaskCommentConflict):
		respond(w, http.StatusConflict, map[string]string{"error": "task-comment-conflict"})
	case errors.Is(err, errTaskCommentUnavailable):
		respond(w, http.StatusConflict, map[string]string{"error": "task-comment-unavailable"})
	case errors.Is(err, errTaskMentionRecipient):
		invalidLibraryInput(w, "task-mention-recipient")
	case err != nil:
		taskError(w, err)
	case !write:
		respond(w, http.StatusOK, page)
	default:
		respond(w, http.StatusOK, comment)
	}
}

func optionalTaskCommentID(value string) (*int64, error) {
	if value == "" {
		return nil, nil
	}
	id, err := positiveID(value)
	return &id, err
}

func loadTaskCommentAccess(ctx context.Context, tx pgx.Tx, account browserSession, spaceID, taskID int64, write bool) (taskCommentAccess, error) {
	var access taskCommentAccess
	var ownerID int64
	var err error
	if write {
		ownerID, err = lockLibraryPolicy(ctx, tx, spaceID)
	} else {
		err = tx.QueryRow(ctx, `SELECT owner_id FROM phara_spaces WHERE id=$1`, spaceID).Scan(&ownerID)
	}
	if err != nil {
		return access, err
	}
	role, err := libraryRole(ctx, tx, account.ID, spaceID)
	if err != nil {
		return access, err
	}
	query := `SELECT archived FROM phara_tasks WHERE id=$1 AND space_id=$2`
	if write {
		// Keep the card active through the comment change.
		query += " FOR SHARE"
	}
	if err := tx.QueryRow(ctx, query, taskID, spaceID).Scan(&access.archived); err != nil {
		return access, err
	}
	access.write = !access.archived && role == "editor"
	access.moderate = !access.archived && account.ID == ownerID && account.MFA
	return access, nil
}

func listTaskComments(ctx context.Context, tx pgx.Tx, taskID int64, before, at *int64, accountID int64, access taskCommentAccess) (taskCommentPage, error) {
	page := taskCommentPage{CanWrite: access.write}
	rows, err := tx.Query(ctx, taskCommentSelect+` AND ($2::bigint IS NULL OR c.id<$2) AND ($6::bigint IS NULL OR c.id<=$6)
		ORDER BY c.id DESC LIMIT $7`, taskID, before, accountID, access.write, access.moderate, at, taskCommentPageSize+1)
	if err != nil {
		return page, err
	}
	page.Comments, err = pgx.CollectRows(rows, pgx.RowToStructByPos[taskComment])
	if err != nil {
		return page, err
	}
	if at != nil && (len(page.Comments) == 0 || page.Comments[0].ID != *at || page.Comments[0].State != "visible") {
		return page, pgx.ErrNoRows
	}
	if len(page.Comments) > taskCommentPageSize {
		page.Comments = page.Comments[:taskCommentPageSize]
		previous := page.Comments[len(page.Comments)-1].ID
		page.Previous = &previous
	}
	slices.Reverse(page.Comments)
	return page, nil
}

func insertTaskComment(ctx context.Context, tx pgx.Tx, spaceID, taskID, authorID int64, input taskCommentInput, now time.Time) (int64, error) {
	var id int64
	err := tx.QueryRow(ctx, `INSERT INTO phara_task_comments (task_id,author_id,request_id,body,created_at)
		VALUES ($1,$2,$3,$4,$5) ON CONFLICT (task_id,author_id,request_id) DO NOTHING RETURNING id`,
		taskID, authorID, input.RequestID, input.Body, now).Scan(&id)
	if err == nil {
		anchors, recipients, validateErr := commentMentions(ctx, tx, spaceID, id, input.Body, input.BodyMentions, nil, input.MentionIDs)
		if validateErr != nil {
			return id, validateErr
		}
		if input.BodyRich != nil {
			rich, err := normalizeCompactText(ctx, tx, authorID, input.BodyRich, nil, input.Body, descriptionAnchorsForComment(anchors), false)
			if err != nil {
				return id, err
			}
			if _, err = tx.Exec(ctx, `UPDATE phara_task_comments SET body_rich=$2 WHERE id=$1`, id, rich); err != nil {
				return id, err
			}
		}
		if len(anchors) > 0 {
			raw, _ := json.Marshal(anchors)
			if _, err = tx.Exec(ctx, `UPDATE phara_task_comments SET body_mentions=$2::jsonb WHERE id=$1`, id, string(raw)); err != nil {
				return id, err
			}
		}
		_, err = replaceTaskCommentMentions(ctx, tx, spaceID, taskID, id, recipients, now)
	} else if errors.Is(err, pgx.ErrNoRows) {
		err = tx.QueryRow(ctx, `SELECT id FROM phara_task_comments WHERE task_id=$1 AND author_id=$2 AND request_id=$3`,
			taskID, authorID, input.RequestID).Scan(&id)
	}
	return id, err
}

func updateTaskComment(ctx context.Context, tx pgx.Tx, spaceID, taskID, id, actorID int64,
	input taskCommentInput, method string, hide bool, now time.Time) error {
	var authorID, version int64
	var previousBody string
	var priorRich json.RawMessage
	var previousAnchors []commentMentionAnchor
	var removed *string
	err := tx.QueryRow(ctx, `SELECT author_id, version, body, body_mentions, body_rich, removed_kind FROM phara_task_comments
		WHERE task_id=$1 AND id=$2 FOR UPDATE`, taskID, id).Scan(&authorID, &version, &previousBody, &previousAnchors, &priorRich, &removed)
	if err != nil {
		return err
	}
	ownsComment := authorID == actorID
	if (hide && ownsComment) || (!hide && !ownsComment) {
		return errLibraryReadOnly
	}
	if version != input.Version {
		return errTaskCommentConflict
	}
	if removed != nil {
		return errTaskCommentUnavailable
	}
	if method == http.MethodPut {
		if input.BodyMentions == nil && len(previousAnchors) > 0 && input.Body != previousBody {
			return errCommentMentionsConflict
		}
		anchors := input.BodyMentions
		if anchors == nil {
			anchors = previousAnchors
		}
		anchors, recipients, err := commentMentions(ctx, tx, spaceID, id, input.Body, anchors, previousAnchors, input.MentionIDs)
		if err != nil {
			return err
		}
		nextRich := priorRich
		if input.BodyRich != nil {
			nextRich, err = normalizeCompactText(ctx, tx, actorID, input.BodyRich, priorRich, input.Body, descriptionAnchorsForComment(anchors), false)
			if err != nil {
				return err
			}
		} else if priorRich != nil && (input.Body != previousBody || !slices.Equal(anchors, previousAnchors)) {
			return errCommentMentionsConflict
		}
		changed, err := replaceTaskCommentMentions(ctx, tx, spaceID, taskID, id, recipients, now)
		if err != nil {
			return err
		}
		if input.Body == previousBody && !changed && slices.Equal(anchors, previousAnchors) && equalCompactBody(priorRich, nextRich) {
			return nil
		}
		raw, _ := json.Marshal(anchors)
		_, err = tx.Exec(ctx, `UPDATE phara_task_comments SET body=$2, edited_at=$3, version=version+1,body_mentions=$4::jsonb,body_rich=$5 WHERE id=$1`, id, input.Body, now, string(raw), nextRich)
		return err
	}
	kind, action := "removed", "task.comment.remove"
	if hide {
		kind, action = "hidden", "task.comment.hide"
	}
	if _, err := tx.Exec(ctx, `UPDATE phara_task_comments SET removed_kind=$2, removed_at=$3, removed_by=$4, version=version+1 WHERE id=$1`,
		id, kind, now, actorID); err != nil {
		return err
	}
	return recordAudit(ctx, tx, now, auditEvent{
		actor: actorID, space: spaceID, action: action, origin: "web", kind: "task-comment", object: id, related: taskID,
	})
}

// Inline anchors use Unicode code point positions in the persisted trimmed body.
// Previously linked identities survive rename and tag reuse without resolving text.
type commentMentionAnchor struct {
	Start          int    `json:"start"`
	End            int    `json:"end"`
	AccountID      int64  `json:"accountId"`
	HandleSnapshot string `json:"handleSnapshot"`
}

func commentMentions(ctx context.Context, tx pgx.Tx, spaceID, commentID int64, body string, anchors, old []commentMentionAnchor, explicit []int64) ([]commentMentionAnchor, []int64, error) {
	if len(anchors) > 100 {
		return nil, nil, errTaskMentionRecipient
	}
	if anchors == nil {
		anchors = []commentMentionAnchor{}
	}
	ids := make([]int64, 0, len(anchors))
	for _, anchor := range anchors {
		ids = append(ids, anchor.AccountID)
	}
	profiles, err := loadSpacePeople(ctx, tx, spaceID, ids)
	if err != nil {
		return nil, nil, err
	}
	runes := []rune(body)
	priorEnd := 0
	for _, anchor := range anchors {
		if anchor.Start < priorEnd || anchor.Start < 0 || anchor.End <= anchor.Start || anchor.End > len(runes) || anchor.AccountID < 1 ||
			!profileHandlePattern.MatchString(anchor.HandleSnapshot) || string(runes[anchor.Start:anchor.End]) != "@"+anchor.HandleSnapshot {
			return nil, nil, errTaskMentionRecipient
		}
		priorEnd = anchor.End
		existing := slices.ContainsFunc(old, func(previous commentMentionAnchor) bool {
			return previous.AccountID == anchor.AccountID && previous.HandleSnapshot == anchor.HandleSnapshot
		})
		if !existing && profiles[anchor.AccountID].Handle != anchor.HandleSnapshot {
			return nil, nil, errTaskMentionRecipient
		}
	}
	if explicit == nil {
		if len(old) == 0 && len(anchors) == 0 {
			return anchors, nil, nil
		}
		rows, err := tx.Query(ctx, `SELECT account_id FROM phara_task_comment_mentions WHERE comment_id=$1`, commentID)
		if err != nil {
			return nil, nil, err
		}
		explicit, err = pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return nil, nil, err
		}
		explicit = slices.DeleteFunc(explicit, func(id int64) bool {
			return slices.ContainsFunc(old, func(previous commentMentionAnchor) bool { return previous.AccountID == id })
		})
	}
	recipients := append(append([]int64{}, explicit...), ids...)
	slices.Sort(recipients)
	recipients = slices.Compact(recipients)
	return anchors, recipients, nil
}
