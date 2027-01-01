package auth

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

var errTaskCopyAttachment = errors.New("source attachment is no longer available")

type taskCopyReference struct {
	taskReference
	SpaceID int64 `json:"spaceId"`
}

type taskCopyChange struct {
	Direction string             `json:"direction"`
	Task      *taskCopyReference `json:"task,omitempty"`
}

const taskCopyHistoryColumn = `CASE WHEN outgoing.id IS NOT NULL OR incoming.id IS NOT NULL THEN jsonb_build_object(
	'direction', CASE WHEN outgoing.id IS NOT NULL THEN 'outgoing' ELSE 'incoming' END,
	'task', CASE WHEN visible.account_id IS NOT NULL THEN jsonb_build_object(
		'id', other.id, 'spaceId', other.space_id, 'number', other_space.code || '-' || other.number, 'title', other.title
	) END
) END`

const taskCopyHistoryJoins = `
	LEFT JOIN phara_task_copies outgoing ON outgoing.source_task_id=v.task_id AND outgoing.source_version=v.version
	LEFT JOIN phara_task_copies incoming ON incoming.target_task_id=v.task_id AND v.version=1
	LEFT JOIN phara_tasks other ON other.id=COALESCE(outgoing.target_task_id,incoming.source_task_id)
	LEFT JOIN phara_task_spaces other_space ON other_space.space_id=other.space_id
	LEFT JOIN phara_space_member_access visible ON visible.space_id=other.space_id AND visible.account_id=$3`

type taskCopyInput struct {
	taskCreateInput
	TargetSpaceID int64
	SourceVersion int64
	AssigneeID    int64
	AttachmentIDs []int64
	RequestKey    string
}

func (s *Service) registerTaskCopies(mux *http.ServeMux) {
	const copyRoute = "/api/spaces/{space}/tasks/{task}/copy"
	mux.HandleFunc("GET "+copyRoute, s.libraryRoute(s.prepareTaskCopy))
	mux.HandleFunc("POST "+copyRoute, s.sameOrigin(s.libraryRoute(s.copyTask)))
}

func (s *Service) prepareTaskCopy(w http.ResponseWriter, r *http.Request, accountID, spaceID int64) {
	taskID, err := positiveID(r.PathValue("task"))
	if err != nil {
		taskError(w, err)
		return
	}
	targetID, err := optionalTaskCommentID(r.URL.Query().Get("target"))
	if err != nil || (targetID != nil && *targetID == spaceID) {
		taskError(w, pgx.ErrNoRows)
		return
	}
	type space struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
		Code string `json:"code"`
	}
	ctx := r.Context()
	result := struct {
		Spaces    []space        `json:"spaces"`
		Fields    []taskField    `json:"fields"`
		Assignees []taskAssignee `json:"assignees"`
		Status    string         `json:"status"`
	}{}
	err = pgx.BeginTxFunc(ctx, s.db, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		role, err := libraryRole(ctx, tx, accountID, spaceID)
		if err != nil {
			return err
		}
		if role != "editor" {
			return errLibraryReadOnly
		}
		var kind string
		if err := tx.QueryRow(ctx, `SELECT kind FROM phara_tasks WHERE id=$1 AND space_id=$2`, taskID, spaceID).Scan(&kind); err != nil {
			return err
		}
		if targetID == nil {
			rows, err := tx.Query(ctx, `SELECT sp.id,sp.name,t.code FROM phara_space_member_access a
				JOIN phara_spaces sp ON sp.id=a.space_id JOIN phara_task_spaces t ON t.space_id=sp.id
				WHERE a.account_id=$1 AND a.role='editor' AND sp.id<>$2
				ORDER BY lower(sp.name),sp.id`, accountID, spaceID)
			if err != nil {
				return err
			}
			result.Spaces, err = pgx.CollectRows(rows, pgx.RowToStructByPos[space])
			return err
		}
		role, err = libraryRole(ctx, tx, accountID, *targetID)
		if err != nil {
			return err
		}
		if role != "editor" {
			return errLibraryReadOnly
		}
		if err := tx.QueryRow(ctx, `SELECT name FROM phara_task_statuses WHERE space_id=$1 AND is_start`, *targetID).Scan(&result.Status); err != nil {
			return err
		}
		fields, err := listTaskFields(ctx, tx, *targetID, false)
		if err != nil {
			return err
		}
		for _, field := range fields {
			if field.Kind == kind {
				result.Fields = append(result.Fields, field)
			}
		}
		result.Assignees, err = listTaskAssignees(ctx, tx, *targetID)
		return err
	})
	if err != nil {
		taskError(w, err)
		return
	}
	respond(w, http.StatusOK, result)
}

func (s *Service) copyTask(w http.ResponseWriter, r *http.Request, accountID, spaceID int64) {
	sourceID, err := positiveID(r.PathValue("task"))
	if err != nil {
		taskError(w, err)
		return
	}
	var input taskCopyInput
	if !readJSON(w, r, &input, taskMutationJSONLimit) {
		return
	}
	target := input.TargetSpaceID
	if target < 1 || target == spaceID || input.SourceVersion < 1 || input.AssigneeID < 0 ||
		input.Kind != "" || !idempotencyKeyPattern.MatchString(input.RequestKey) {
		taskError(w, taskInputError("task-copy"))
		return
	}
	body, err := json.Marshal(input)
	if err != nil {
		taskError(w, err)
		return
	}
	if input.DescriptionMentions != nil && len(input.DescriptionMentions) == 0 {
		body = append(body, []byte("|explicit-description-mentions-empty")...)
	}
	fingerprint := sha256.Sum256(body)
	ctx := r.Context()
	alertBroker := s.workspaceAlertReviewBroker
	ctx, alertSources := collectWorkspaceAlertSourcesReview(ctx, alertBroker != nil)
	var copy taskCard
	status := http.StatusCreated
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		for _, id := range []int64{min(target, spaceID), max(target, spaceID)} {
			if _, err := lockLibraryPolicy(ctx, tx, id); err != nil {
				return err
			}
		}
		sourceRole, err := libraryRole(ctx, tx, accountID, spaceID)
		if err != nil {
			return err
		}
		targetRole, err := libraryRole(ctx, tx, accountID, target)
		if err != nil {
			return err
		}
		// Serialize confirmations for the same source, including retries after a lost response.
		var version int64
		var kind, sourceDescription string
		if err := tx.QueryRow(ctx, `SELECT version,kind,description FROM phara_tasks WHERE id=$1 AND space_id=$2 FOR UPDATE`,
			sourceID, spaceID).Scan(&version, &kind, &sourceDescription); err != nil {
			return err
		}
		var previous []byte
		var existing *int64
		err = tx.QueryRow(ctx, `SELECT request_hash,target_task_id FROM phara_task_copies
			WHERE source_task_id=$1 AND actor_id=$2 AND request_key=$3`, sourceID, accountID, input.RequestKey).Scan(&previous, &existing)
		if err == nil {
			if !bytes.Equal(previous, fingerprint[:]) {
				return errTaskRequestKeyConflict
			}
			if existing == nil {
				return pgx.ErrNoRows
			}
			copy, err = loadTaskCard(ctx, tx, target, *existing, accountID)
			status = http.StatusOK
			return err
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if sourceRole != "editor" || targetRole != "editor" {
			return errLibraryReadOnly
		}
		if version != input.SourceVersion {
			return errTaskConflict
		}

		create := input.taskCreateInput
		prior, err := loadDescriptionAnchors(ctx, tx, sourceID)
		if err != nil {
			return err
		}
		if create.DescriptionMentions == nil && len(prior) > 0 {
			if strings.TrimSpace(create.Description) != sourceDescription {
				return errTaskDescriptionUpgrade
			}
			create.DescriptionMentions = prior
		}
		var sourceBody json.RawMessage
		if err := tx.QueryRow(ctx, `SELECT description_body FROM phara_tasks WHERE id=$1`, sourceID).Scan(&sourceBody); err != nil {
			return err
		}
		if create.DescriptionBody == nil && sourceBody != nil {
			if strings.TrimSpace(create.Description) != sourceDescription || !slices.Equal(create.DescriptionMentions, prior) {
				return errTaskDescriptionUpgrade
			}
			create.DescriptionBody = sourceBody
		}
		create.copyDescriptionSource = prior
		create.copyingDescription = true
		create.Kind = kind
		create.AssigneeID = input.AssigneeID
		copy, err = s.createTaskRecord(ctx, tx, accountID, target, create)
		if err != nil {
			return err
		}
		if len(input.AttachmentIDs) > 0 {
			copied, err := tx.Exec(ctx, `INSERT INTO phara_task_attachments (task_id,file_id)
				SELECT $1,file_id FROM phara_task_attachments WHERE task_id=$2 AND comment_id IS NULL AND id=ANY($3)
				ORDER BY id`, copy.ID, sourceID, input.AttachmentIDs)
			if err != nil {
				return err
			}
			if copied.RowsAffected() != int64(len(input.AttachmentIDs)) {
				return errTaskCopyAttachment
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE phara_tasks SET version=version+1 WHERE id=$1`, sourceID); err != nil {
			return err
		}
		source, err := loadTaskCard(ctx, tx, spaceID, sourceID, accountID)
		if err != nil {
			return err
		}
		if err := s.recordTaskVersion(ctx, tx, source, accountID, taskVersionChange{}); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO phara_task_copies (source_task_id,source_version,target_task_id,actor_id,request_key,request_hash)
			VALUES ($1,$2,$3,$4,$5,$6)`, sourceID, source.Version, copy.ID, accountID, input.RequestKey, fingerprint[:])
		return err
	})
	publishWorkspaceAlertSourcesToBrokerReview(err, alertSources, alertBroker)
	if err != nil {
		taskError(w, err)
		return
	}
	respond(w, status, struct {
		taskCard
		SpaceID int64 `json:"spaceId"`
	}{copy, target})
}
