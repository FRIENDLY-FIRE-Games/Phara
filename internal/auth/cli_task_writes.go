package auth

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
)

func requireCLITaskEditor(ctx context.Context, tx pgx.Tx, accountID, spaceID int64) error {
	if _, err := lockLibraryPolicy(ctx, tx, spaceID); err != nil {
		return err
	}
	role, err := libraryRole(ctx, tx, accountID, spaceID)
	if err != nil {
		return err
	}
	if role != "editor" {
		return errLibraryReadOnly
	}
	return nil
}

func (s *Service) cliTaskCreate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	alertBroker := s.workspaceAlertReviewBroker
	ctx, alertSources := collectWorkspaceAlertSourcesReview(ctx, alertBroker != nil)
	status := http.StatusCreated
	var result cliTaskMutationResult
	err := s.withCLI(r, func(tx pgx.Tx, accountID int64) error {
		spaceID, err := positiveID(r.PathValue("space"))
		if err != nil {
			return err
		}
		if err := requireCLITaskEditor(ctx, tx, accountID, spaceID); err != nil {
			return err
		}
		var input taskCreateInput
		if !readJSON(w, r, &input, taskMutationJSONLimit) {
			return errCLIResponse
		}
		result.SpaceID = spaceID
		keys := r.Header.Values("Idempotency-Key")
		if len(keys) > 1 || (len(keys) == 1 && !idempotencyKeyPattern.MatchString(keys[0])) {
			return taskInputError("task-request-key")
		}
		key := ""
		if len(keys) == 1 {
			key = keys[0]
			body, err := json.Marshal(input)
			if err != nil {
				return err
			}
			fingerprint := sha256.Sum256(body)
			if _, err := tx.Exec(ctx, `INSERT INTO phara_cli_task_create_requests (account_id,space_id,request_key,request_hash)
				VALUES ($1,$2,$3,$4) ON CONFLICT DO NOTHING`, accountID, spaceID, key, fingerprint[:]); err != nil {
				return err
			}
			var previous []byte
			var id *int64
			if err := tx.QueryRow(ctx, `SELECT request_hash,task_id FROM phara_cli_task_create_requests
				WHERE account_id=$1 AND space_id=$2 AND request_key=$3`, accountID, spaceID, key).Scan(&previous, &id); err != nil {
				return err
			}
			if !bytes.Equal(previous, fingerprint[:]) {
				return errTaskRequestKeyConflict
			}
			if id != nil {
				status = http.StatusOK
				result.taskCard, err = loadTaskCard(ctx, tx, spaceID, *id, accountID)
				return err
			}
		}
		result.taskCard, err = s.createTaskRecord(ctx, tx, accountID, spaceID, input)
		if err != nil {
			return err
		}
		if key != "" {
			if _, err := tx.Exec(ctx, `UPDATE phara_cli_task_create_requests SET task_id=$4
				WHERE account_id=$1 AND space_id=$2 AND request_key=$3`, accountID, spaceID, key, result.ID); err != nil {
				return err
			}
		}
		return recordAudit(ctx, tx, s.now(), auditEvent{
			actor: accountID, space: spaceID, object: result.ID, kind: "task", action: "task.create", origin: "cli",
		})
	})
	publishWorkspaceAlertSourcesToBrokerReview(err, alertSources, alertBroker)
	respondCLITaskMutation(w, status, result, err)
}

var errTaskRequestKeyConflict = errors.New("task request key is already associated with a different payload")

type cliTaskMutationResult struct {
	taskCard
	SpaceID        int64         `json:"spaceId"`
	ActiveBlockers []relatedTask `json:"activeBlockers,omitempty"`
}

func (s *Service) cliTaskUpdate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	alertBroker := s.workspaceAlertReviewBroker
	ctx, alertSources := collectWorkspaceAlertSourcesReview(ctx, alertBroker != nil)
	var result cliTaskMutationResult
	err := s.withCLI(r, func(tx pgx.Tx, accountID int64) error {
		id, err := positiveID(r.PathValue("task"))
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, "SELECT space_id FROM phara_tasks WHERE id=$1", id).Scan(&result.SpaceID); err != nil {
			return err
		}
		spaceID := result.SpaceID
		role, err := libraryRole(ctx, tx, accountID, spaceID)
		if err != nil {
			return err
		}
		if role != "editor" {
			return errLibraryReadOnly
		}
		var input taskUpdateInput
		var relationID int64
		var dependency *taskDependencyEdit
		action := "task.update"
		switch {
		case strings.HasSuffix(r.Pattern, "/links"):
			var link struct {
				Version  int64
				Kind     string
				TargetID int64
				Linked   *bool
			}
			if !readJSON(w, r, &link, taskMutationJSONLimit) {
				return errCLIResponse
			}
			if link.Version < 1 || link.TargetID < 1 || link.Linked == nil {
				return taskInputError("task-link")
			}
			action = "task.link"
			if !*link.Linked {
				action = "task.unlink"
			}
			relationID, input.Version = link.TargetID, link.Version
			switch link.Kind {
			case "document":
				input.DocumentLink = &taskDocumentEdit{DocumentID: link.TargetID, Linked: link.Linked}
			case "parent":
				parentID := link.TargetID
				if !*link.Linked {
					input.expectedParentID, parentID = link.TargetID, 0
				}
				input.ParentID = &parentID
			case taskBlocks, taskBlockedBy:
				dependency = &taskDependencyEdit{Version: link.Version, TaskID: link.TargetID, Direction: link.Kind, Linked: link.Linked}
			default:
				return taskInputError("task-link")
			}
		case strings.HasSuffix(r.Pattern, "/transitions"):
			var transition struct{ Version, StatusID int64 }
			if !readJSON(w, r, &transition, taskMutationJSONLimit) {
				return errCLIResponse
			}
			if transition.Version < 1 || transition.StatusID < 1 {
				return taskInputError("task-status")
			}
			action, input.Version, input.StatusID = "task.transition", transition.Version, &transition.StatusID
		default:
			if !readJSON(w, r, &input, taskMutationJSONLimit) {
				return errCLIResponse
			}
		}
		if dependency != nil {
			result.taskCard, err = s.updateTaskDependency(ctx, tx, accountID, spaceID, id, *dependency)
		} else {
			if err := requireCLITaskEditor(ctx, tx, accountID, spaceID); err != nil {
				return err
			}
			result.taskCard, err = s.updateTaskRecord(ctx, tx, accountID, spaceID, id, input)
		}
		if err != nil {
			return err
		}
		if action == "task.transition" {
			if err := tx.QueryRow(ctx, `SELECT COALESCE(jsonb_agg(`+relatedTaskJSON+` ORDER BY r.number),'[]'::jsonb)`+relatedTaskTables+`
				JOIN phara_task_spaces p ON p.space_id=r.space_id
				JOIN phara_task_dependencies d ON d.space_id=r.space_id AND d.blocker_id=r.id
				WHERE d.space_id=$1 AND d.blocked_id=$2 AND NOT r.archived AND NOT rs.is_completed`, spaceID, id).Scan(&result.ActiveBlockers); err != nil {
				return err
			}
		}
		if result.Version == input.Version {
			return nil
		}
		return recordAudit(ctx, tx, s.now(), auditEvent{
			actor: accountID, space: spaceID, object: id, related: relationID, kind: "task", action: action, origin: "cli",
		})
	})
	publishWorkspaceAlertSourcesToBrokerReview(err, alertSources, alertBroker)
	respondCLITaskMutation(w, http.StatusOK, result, err)
}

func respondCLITaskMutation(w http.ResponseWriter, status int, result cliTaskMutationResult, err error) {
	switch {
	case errors.Is(err, errCLIResponse):
		return
	case errors.Is(err, errCLIAuth):
		cliError(w, err)
	case errors.Is(err, errTaskRequestKeyConflict):
		respond(w, http.StatusConflict, map[string]string{"error": "task-request-key-conflict"})
	case err != nil:
		taskError(w, err)
	default:
		respond(w, status, result)
	}
}
