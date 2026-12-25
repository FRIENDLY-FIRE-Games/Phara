package auth

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/jackc/pgx/v5"
)

type agentCreationProblem struct {
	Code      string `json:"code"`
	FieldID   int64  `json:"fieldId,omitempty"`
	FieldName string `json:"fieldName,omitempty"`
}

type agentCreationResult struct {
	ID         string                `json:"id"`
	Title      string                `json:"title"`
	Kind       string                `json:"kind"`
	Parent     string                `json:"parent,omitempty"`
	Status     string                `json:"status"`
	Task       *taskReference        `json:"task,omitempty"`
	Candidate  *taskReference        `json:"candidate,omitempty"`
	Problem    *agentCreationProblem `json:"problem,omitempty"`
	SkipReason string                `json:"skipReason,omitempty"`
	CanResolve bool                  `json:"canResolve,omitempty"`
}

func readAgentCreationResults(ctx context.Context, tx pgx.Tx, job, space, actor int64, control bool) ([]agentCreationResult, error) {
	role, err := libraryRole(ctx, tx, actor, space)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT i.item_id,i.proposal->>'title',i.proposal->>'kind',i.proposal->>'parent',i.status,
		CASE WHEN t.id IS NOT NULL THEN jsonb_build_object('id',t.id,'number',s.code || '-' || t.number,'title',t.title) END,
		CASE WHEN c.id IS NOT NULL AND NOT c.archived AND NOT st.is_completed
			THEN jsonb_build_object('id',c.id,'number',s.code || '-' || c.number,'title',c.title) END,
		i.problem,COALESCE(i.proposal->>'skipReason',''),($3 AND i.status IN ('attention','similar','skip-proposed','parent-required'))
		FROM phara_agent_creation_items i
		JOIN phara_task_spaces s ON s.space_id=$2
		LEFT JOIN phara_tasks t ON t.id=i.task_id AND t.space_id=$2
		LEFT JOIN phara_tasks c ON c.id=i.candidate_id AND c.space_id=$2
		LEFT JOIN phara_task_statuses st ON st.id=c.status_id AND st.space_id=c.space_id
		WHERE i.job_id=$1 ORDER BY i.item_id`, job, space, control && role == "editor")
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[agentCreationResult])
}

func candidateForCreation(ctx context.Context, tx pgx.Tx, space int64, proposal agentCreationProposal, id int64) (int64, error) {
	var candidate int64
	err := tx.QueryRow(ctx, `SELECT t.id FROM phara_tasks t JOIN phara_task_statuses st ON st.space_id=t.space_id AND st.id=t.status_id
		WHERE t.space_id=$1 AND t.kind=$2 AND lower(t.title)=lower($3) AND NOT t.archived AND NOT st.is_completed
		AND ($4=0 OR t.id=$4) ORDER BY t.id LIMIT 1 FOR SHARE OF t`, space, proposal.Kind, proposal.Title, id).Scan(&candidate)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return candidate, err
}

func (q *agentQueue) advanceCreation(ctx context.Context, tx pgx.Tx, claim agentClaim, actor int64) error {
	items, err := readAgentCreationItems(ctx, tx, claim.job)
	if err != nil {
		return err
	}
	// Card kinds constrain the hierarchy to epic, task, and subtask.
	rank := map[string]int{taskKindEpic: 0, taskKindTask: 1, taskKindSubtask: 2}
	slices.SortStableFunc(items, func(a, b agentCreationItem) int { return rank[a.Proposal.Kind] - rank[b.Proposal.Kind] })
	resolved := make(map[string]int64, len(items))
	skipped := make(map[string]bool)
	waiting := false
	for _, item := range items {
		if item.TaskID != 0 {
			resolved[item.Proposal.ID] = item.TaskID
			continue
		}
		if item.Status == "skipped" {
			skipped[item.Proposal.ID] = true
			continue
		}
		parent := item.ParentTaskID
		if parent == 0 {
			parent = resolved[item.Proposal.Parent]
		}
		if item.Status == "waiting" && parent == 0 && skipped[item.Proposal.Parent] {
			if _, err := tx.Exec(ctx, "UPDATE phara_agent_creation_items SET status='parent-required' WHERE job_id=$1 AND item_id=$2",
				claim.job, item.Proposal.ID); err != nil {
				return err
			}
			waiting = true
			continue
		}
		if item.Status != "waiting" || (item.Proposal.Parent != "" && parent == 0) {
			waiting = true
			continue
		}
		taskID, err := q.saveCreationItem(ctx, tx, claim, actor, item, parent)
		if err != nil {
			return err
		}
		resolved[item.Proposal.ID] = taskID
		waiting = waiting || taskID == 0
	}
	if waiting {
		return q.finishPage(ctx, tx, claim, "waiting", "creation-attention", 0)
	}
	return q.finishPage(ctx, tx, claim, "saved", "", 0)
}

func (q *agentQueue) saveCreationItem(ctx context.Context, tx pgx.Tx, claim agentClaim, actor int64, item agentCreationItem, parent int64) (int64, error) {
	proposal := item.Proposal
	if !item.AllowDuplicate {
		candidate, err := candidateForCreation(ctx, tx, claim.space, proposal, 0)
		if err != nil {
			return 0, err
		}
		if candidate != 0 {
			_, err = tx.Exec(ctx, "UPDATE phara_agent_creation_items SET status='similar',candidate_id=$3,problem=NULL WHERE job_id=$1 AND item_id=$2",
				claim.job, proposal.ID, candidate)
			return 0, err
		}
	}
	dates, _ := agentTaskFieldInputs(proposal.DateValues)
	text, _ := agentTaskFieldInputs(proposal.TextValues)
	numbers, _ := agentTaskFieldInputs(proposal.NumberValues)
	checkboxes, _ := agentTaskFieldInputs(proposal.CheckboxValues)
	input := taskCreateInput{Title: proposal.Title, Description: proposal.Description, Kind: proposal.Kind, ParentID: parent,
		DateValues: dates, TextValues: text, NumberValues: numbers, CheckboxValues: checkboxes, ListValues: proposal.ListValues, EmployeeValues: proposal.EmployeeValues}
	if proposal.AssigneeID != nil {
		input.AssigneeID = *proposal.AssigneeID
	}
	change, err := tx.Begin(ctx)
	if err != nil {
		return 0, err
	}
	card, err := q.createTaskRecord(ctx, change, actor, claim.space, input)
	if err != nil {
		if rollbackErr := change.Rollback(ctx); rollbackErr != nil {
			return 0, rollbackErr
		}
		problem := agentCreationProblem{}
		var field *taskFieldValidationError
		var invalid taskInputError
		switch {
		case errors.As(err, &field):
			problem = agentCreationProblem{Code: field.code, FieldID: field.id, FieldName: field.name}
		case errors.As(err, &invalid):
			problem.Code = string(invalid)
		case errors.Is(err, errTaskAssignee):
			problem.Code = "task-assignee"
		case errors.Is(err, errTaskParent):
			problem.Code = "task-parent"
		case errors.Is(err, errTaskNotConfigured):
			problem.Code = "task-space-not-configured"
		default:
			return 0, err
		}
		_, err = tx.Exec(ctx, `UPDATE phara_agent_creation_items SET status='attention',problem=$3,candidate_id=NULL
			WHERE job_id=$1 AND item_id=$2`, claim.job, proposal.ID, problem)
		return 0, err
	}
	if err := change.Commit(ctx); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, "UPDATE phara_task_versions SET agent_job_id=$2 WHERE task_id=$1 AND version=1", card.ID, claim.job); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `UPDATE phara_agent_creation_items SET task_id=$3,status='created',problem=NULL,candidate_id=NULL
		WHERE job_id=$1 AND item_id=$2`, claim.job, proposal.ID, card.ID); err != nil {
		return 0, err
	}
	return card.ID, recordAudit(ctx, tx, q.now(), auditEvent{actor: actor, space: claim.space, object: card.ID, related: claim.job,
		kind: "task", action: "task.agent.create", origin: "agent"})
}

type agentCreationResolution struct {
	SkipDecision   string               `json:"skipDecision"`
	Attempt        int                  `json:"attempt"`
	ParentTaskID   int64                `json:"parentTaskId"`
	UseTaskID      int64                `json:"useTaskId"`
	CreateAnyway   bool                 `json:"createAnyway"`
	AssigneeID     *int64               `json:"assigneeId"`
	DateValues     []agentTaskFieldEdit `json:"dateValues"`
	TextValues     []agentTaskFieldEdit `json:"textValues"`
	NumberValues   []agentTaskFieldEdit `json:"numberValues"`
	CheckboxValues []agentTaskFieldEdit `json:"checkboxValues"`
	ListValues     []taskChoiceInput    `json:"listValues"`
	EmployeeValues []taskChoiceInput    `json:"employeeValues"`
}

func mergeAgentCreationValues(existing, changes []agentTaskFieldEdit) []agentTaskFieldEdit {
	for _, change := range changes {
		index := slices.IndexFunc(existing, func(field agentTaskFieldEdit) bool { return field.ID == change.ID })
		if index < 0 {
			existing = append(existing, change)
		} else {
			existing[index] = change
		}
	}
	return existing
}

func (q *agentQueue) resolveCreation(w http.ResponseWriter, r *http.Request) {
	job, err := positiveID(r.PathValue("job"))
	if err != nil {
		agentError(w, err)
		return
	}
	itemID := r.PathValue("item")
	var input agentCreationResolution
	ctx := r.Context()
	err = q.withActor(r, func(tx pgx.Tx, actor browserSession) error {
		if !readJSON(w, r, &input, 32<<10) {
			return errCLIResponse
		}
		changes := input.AssigneeID != nil || len(input.DateValues)+len(input.TextValues)+len(input.NumberValues)+len(input.CheckboxValues)+len(input.ListValues)+len(input.EmployeeValues) > 0
		skip := input.SkipDecision != ""
		reparent := input.ParentTaskID != 0
		if input.ParentTaskID < 0 || (skip && (input.Attempt < 1 || (input.SkipDecision != "confirm" && input.SkipDecision != "keep"))) ||
			((skip || reparent) && (input.UseTaskID != 0 || input.CreateAnyway || changes)) || (skip && reparent) {
			return errAgentInput
		}
		if !taskCommentRequestID.MatchString(itemID) || input.UseTaskID < 0 || (input.AssigneeID != nil && *input.AssigneeID < 0) ||
			(input.UseTaskID != 0 && (input.CreateAnyway || changes)) || (!input.CreateAnyway && !changes && input.UseTaskID == 0 && !skip && !reparent) {
			return errAgentInput
		}
		for _, fields := range [][]agentTaskFieldEdit{input.DateValues, input.TextValues, input.NumberValues, input.CheckboxValues} {
			if _, valid := agentTaskFieldInputs(fields); !valid {
				return errAgentInput
			}
		}
		claim := agentClaim{job: job}
		var status string
		var version int64
		var canceled bool
		var attempt int
		err := tx.QueryRow(ctx, `SELECT p.space_id,p.status,COALESCE(j.creation_source_version,0),j.canceled_at IS NOT NULL,p.attempt
			FROM phara_agent_jobs j JOIN phara_agent_pages p ON p.job_id=j.id AND p.target_key=0
			WHERE j.id=$1 AND j.actor_id=$2 AND (j.completed_at IS NULL OR j.completed_at>$3) FOR UPDATE OF j,p`,
			job, actor.ID, q.now().Add(-agentRetention)).Scan(&claim.space, &status, &version, &canceled, &attempt)
		if err != nil {
			return err
		}
		role, err := libraryRole(ctx, tx, actor.ID, claim.space)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && role != "editor") {
			return errAgentTarget
		}
		if err != nil {
			return err
		}
		var proposal agentCreationProposal
		var itemStatus string
		var candidate int64
		err = tx.QueryRow(ctx, `SELECT proposal,status,COALESCE(candidate_id,0) FROM phara_agent_creation_items
			WHERE job_id=$1 AND item_id=$2`, job, itemID).Scan(&proposal, &itemStatus, &candidate)
		if err != nil {
			return err
		}
		if itemStatus == "skipped" && input.SkipDecision == "confirm" {
			return nil
		}
		if itemStatus == "created" || itemStatus == "used" {
			if input.SkipDecision == "confirm" {
				return errAgentState
			}
			return nil
		}
		if canceled || status != "waiting" {
			return errAgentState
		}
		switch itemStatus {
		case "skip-proposed":
			if !skip || input.Attempt != attempt {
				return errAgentState
			}
		case "parent-required":
			if !reparent {
				return errAgentState
			}
		case "attention", "similar":
			if skip || reparent {
				return errAgentState
			}
		default:
			return errAgentState
		}
		scope, err := q.creationScope(ctx, tx, claim, actor.ID, false)
		if err != nil {
			var failure agentPageFailure
			if errors.As(err, &failure) {
				return q.finishPage(ctx, tx, claim, failure.status, failure.reason, 0)
			}
			return err
		}
		if scope.version != version {
			return q.finishPage(ctx, tx, claim, "conflict", "source-version", 0)
		}
		if input.SkipDecision == "confirm" {
			if _, err := tx.Exec(ctx, "UPDATE phara_agent_creation_items SET status='skipped' WHERE job_id=$1 AND item_id=$2", job, itemID); err != nil {
				return err
			}
			if err := recordAudit(ctx, tx, q.now(), auditEvent{actor: actor.ID, space: claim.space, object: job,
				kind: "job", action: "agent.creation.skip", origin: agentClientOrigin(r)}); err != nil {
				return err
			}
		} else if input.SkipDecision == "keep" {
			proposal.SkipReason = ""
			if _, err := tx.Exec(ctx, "UPDATE phara_agent_creation_items SET status='waiting',proposal=$3 WHERE job_id=$1 AND item_id=$2",
				job, itemID, proposal); err != nil {
				return err
			}
		} else if reparent {
			if _, err := requireTaskParent(ctx, tx, claim.space, proposal.Kind, input.ParentTaskID); err != nil {
				if errors.Is(err, errTaskParent) {
					return errAgentTarget
				}
				return err
			}
			if _, err := tx.Exec(ctx, "UPDATE phara_agent_creation_items SET status='waiting',parent_task_id=$3 WHERE job_id=$1 AND item_id=$2",
				job, itemID, input.ParentTaskID); err != nil {
				return err
			}
		} else if input.UseTaskID != 0 {
			if itemStatus != "similar" || input.UseTaskID != candidate {
				return errAgentState
			}
			id, err := candidateForCreation(ctx, tx, claim.space, proposal, input.UseTaskID)
			if err != nil {
				return err
			}
			if id == 0 {
				return errAgentState
			}
			if _, err := tx.Exec(ctx, `UPDATE phara_agent_creation_items SET status='used',task_id=$3,candidate_id=NULL,problem=NULL
				WHERE job_id=$1 AND item_id=$2`, job, itemID, id); err != nil {
				return err
			}
		} else {
			proposal.DateValues = mergeAgentCreationValues(proposal.DateValues, input.DateValues)
			proposal.TextValues = mergeAgentCreationValues(proposal.TextValues, input.TextValues)
			proposal.NumberValues = mergeAgentCreationValues(proposal.NumberValues, input.NumberValues)
			proposal.CheckboxValues = mergeAgentCreationValues(proposal.CheckboxValues, input.CheckboxValues)
			proposal.ListValues = mergeAgentChoices(proposal.ListValues, input.ListValues)
			proposal.EmployeeValues = mergeAgentChoices(proposal.EmployeeValues, input.EmployeeValues)
			if input.AssigneeID != nil {
				proposal.AssigneeID = input.AssigneeID
			}
			if _, err := tx.Exec(ctx, `UPDATE phara_agent_creation_items SET proposal=$3,status='waiting',
				allow_duplicate=allow_duplicate OR $4,candidate_id=NULL,problem=NULL WHERE job_id=$1 AND item_id=$2`,
				job, itemID, proposal, input.CreateAnyway); err != nil {
				return err
			}
		}
		// A resolved item can release other targets in a previously completed job.
		if _, err := tx.Exec(ctx, "UPDATE phara_agent_jobs SET completed_at=NULL WHERE id=$1", job); err != nil {
			return err
		}
		return q.advanceCreation(ctx, tx, claim, actor.ID)
	})
	if errors.Is(err, errCLIResponse) {
		return
	}
	if err != nil {
		agentError(w, err)
		return
	}
	respond(w, http.StatusOK, map[string]int64{"id": job})
}
