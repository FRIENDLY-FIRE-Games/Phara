package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

type taskBoardSettings struct {
	Fields  []string `json:"fields"`
	Version int64    `json:"version"`
}

type taskBoardData struct {
	taskBoardSettings
	Assignees []taskAssignee  `json:"assignees"`
	Cards     []taskBoardCard `json:"cards"`
}

type taskBoardCard struct {
	ID                  int64                    `json:"id"`
	Version             int64                    `json:"version"`
	TimelineStart       *string                  `json:"timelineStart"`
	Description         string                   `json:"description"`
	Parent              *relatedTask             `json:"parent"`
	Children            int64                    `json:"children"`
	Documents           int64                    `json:"documents"`
	Dependencies        int64                    `json:"dependencies"`
	Attachments         int64                    `json:"attachments"`
	Comments            int64                    `json:"comments"`
	Author              string                   `json:"author"`
	AuthorPerson        *PersonRef               `json:"authorPerson"`
	CreatedAt           *time.Time               `json:"createdAt"`
	UpdatedAt           *time.Time               `json:"updatedAt"`
	NotificationsMuted  bool                     `json:"notificationsMuted"`
	DateValues          []taskFieldValue         `json:"dateValues"`
	TextValues          []taskFieldValue         `json:"textValues"`
	NumberValues        []taskFieldValue         `json:"numberValues"`
	CheckboxValues      []taskFieldValue         `json:"checkboxValues"`
	ListValues          []taskChoiceValue        `json:"listValues"`
	EmployeeValues      []taskChoiceValue        `json:"employeeValues"`
	DescriptionMentions []taskDescriptionAnchor  `json:"descriptionMentions,omitempty"`
	DescriptionBody     json.RawMessage          `json:"descriptionBody,omitempty"`
	DescriptionPeople   map[int64]PersonRef      `json:"descriptionPeople,omitempty" db:"-"`
	DescriptionTasks    map[int64]richTaskTarget `json:"descriptionTasks,omitempty" db:"-"`
}

var boardBuiltinFields = []string{"number", "kind", "status", "parent", "assignee", "dueDate", "timelineStart", "description", "author", "createdAt", "updatedAt", "watching", "notificationsMuted", "completed", "archived", "version", "children", "documents", "dependencies", "attachments", "comments"}
var errBoardSettingsConflict = errors.New("board card settings changed")

func boardFieldOptions(fields []taskField) map[string]bool {
	allowed := make(map[string]bool, len(fields)+len(boardBuiltinFields))
	for _, key := range boardBuiltinFields {
		allowed[key] = true
	}
	for _, field := range fields {
		if !field.Hidden && !field.Archived {
			allowed[fmt.Sprintf("field:%d", field.ID)] = true
		}
	}
	return allowed
}

func defaultBoardFields(fields []taskField) []string {
	result := []string{"parent", "dueDate", "number", "kind", "assignee"}
	for _, field := range fields {
		if field.Hidden || field.Archived {
			continue
		}
		name := strings.ToLower(strings.TrimSpace(field.Name))
		if name == "priority" || name == "приоритет" {
			result = append(result, fmt.Sprintf("field:%d", field.ID))
		}
	}
	return result
}

func validBoardFields(input []string, allowed map[string]bool) bool {
	if input == nil || len(input) > 128 {
		return false
	}
	seen := map[string]bool{}
	for _, field := range input {
		if !allowed[field] || seen[field] {
			return false
		}
		seen[field] = true
	}
	return true
}

func loadBoardSettings(ctx context.Context, tx pgx.Tx, spaceID int64, fields []taskField) (taskBoardSettings, error) {
	var result taskBoardSettings
	err := tx.QueryRow(ctx, `SELECT fields,version FROM phara_task_board_fields WHERE space_id=$1`, spaceID).Scan(&result.Fields, &result.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return taskBoardSettings{Fields: defaultBoardFields(fields)}, nil
	}
	if err != nil {
		return result, err
	}
	// A field may have been archived/hidden since the layout was saved.
	allowed := boardFieldOptions(fields)
	visible := []string{}
	for _, key := range result.Fields {
		if allowed[key] {
			visible = append(visible, key)
		}
	}
	result.Fields = visible
	return result, nil
}

func (s *Service) taskBoardSettings(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	spaceID, err := positiveID(r.PathValue("space"))
	if err != nil {
		taskError(w, err)
		return
	}
	write := r.Method == http.MethodPut
	var input, result taskBoardSettings
	if write && !readRequest(w, r, &input) {
		return
	}
	ctx := r.Context()
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		query := `SELECT owner_id FROM phara_spaces WHERE id=$1`
		if write {
			query += " FOR UPDATE"
		}
		var owner int64
		if err := tx.QueryRow(ctx, query, spaceID).Scan(&owner); err != nil {
			return err
		}
		manage := canManageTasks(account, owner)
		if write && !manage {
			if _, err := libraryRole(ctx, tx, account.ID, spaceID); err != nil {
				return err
			}
			return errLibraryReadOnly
		}
		if !manage {
			if _, err := libraryRole(ctx, tx, account.ID, spaceID); err != nil {
				return err
			}
		}
		fields, err := listTaskFields(ctx, tx, spaceID, false)
		if err != nil {
			return err
		}
		result, err = loadBoardSettings(ctx, tx, spaceID, fields)
		if err != nil || !write {
			return err
		}
		if input.Version != result.Version {
			return errBoardSettingsConflict
		}
		if !validBoardFields(input.Fields, boardFieldOptions(fields)) {
			return taskInputError("task-board-fields")
		}
		result = input
		result.Version++
		_, err = tx.Exec(ctx, `INSERT INTO phara_task_board_fields(space_id,fields,version) VALUES($1,$2,$3)
            ON CONFLICT(space_id) DO UPDATE SET fields=excluded.fields,version=excluded.version`, spaceID, result.Fields, result.Version)
		return err
	})
	if errors.Is(err, errBoardSettingsConflict) {
		respond(w, http.StatusConflict, map[string]string{"error": "task-board-fields-conflict"})
	} else if err != nil {
		taskError(w, err)
	} else {
		respond(w, http.StatusOK, result)
	}
}

func loadBoardCards(ctx context.Context, tx pgx.Tx, spaceID, accountID int64, ids []int64, settings taskBoardSettings) ([]taskBoardCard, error) {
	result := []taskBoardCard{}
	if len(ids) == 0 {
		return result, nil
	}
	selected := []int64{}
	hasDescription := false
	for _, key := range settings.Fields {
		if key == "description" {
			hasDescription = true
		}
		if strings.HasPrefix(key, "field:") {
			if id, err := strconv.ParseInt(strings.TrimPrefix(key, "field:"), 10, 64); err == nil {
				selected = append(selected, id)
			}
		}
	}
	// Only selected field values are transmitted; no per-card HTTP calls or full histories.
	// Preserve the already authorized task page order regardless of SQL plan.
	// Unordered board metadata would change the exact JSON/ETag on a stable page.
	const selectedWhere = " AND f.id=ANY($3::bigint[])"
	query := `SELECT t.id,t.version,to_char(t.timeline_start,'YYYY-MM-DD'),CASE WHEN $4 THEN t.description ELSE '' END,
        (SELECT ` + relatedTaskJSON + relatedTaskTables + ` WHERE r.space_id=t.space_id AND r.id=t.parent_id),
        (SELECT count(*) FROM phara_tasks c WHERE c.space_id=t.space_id AND c.parent_id=t.id),
        (SELECT count(*) FROM phara_task_documents d WHERE d.task_id=t.id),
        (SELECT count(*) FROM phara_task_dependencies dep WHERE dep.space_id=t.space_id AND (dep.blocker_id=t.id OR dep.blocked_id=t.id)),
        (SELECT count(*) FROM phara_task_attachments att WHERE att.task_id=t.id AND att.comment_id IS NULL),
        (SELECT count(*) FROM phara_task_comments c WHERE c.task_id=t.id AND c.removed_kind IS NULL),
        author.email,phara_space_person_json(t.space_id,t.author_id),
        (SELECT v.created_at FROM phara_task_versions v WHERE v.task_id=t.id ORDER BY v.version LIMIT 1),
        (SELECT v.created_at FROM phara_task_versions v WHERE v.task_id=t.id ORDER BY v.version DESC LIMIT 1),
        EXISTS (SELECT 1 FROM phara_task_notification_mutes m WHERE m.task_id=t.id AND m.account_id=$5)` +
		taskFieldValuesColumnWhere("date", selectedWhere) + taskFieldValuesColumnWhere("text", selectedWhere) +
		taskFieldValuesColumnWhere("number", selectedWhere) + taskFieldValuesColumnWhere("checkbox", selectedWhere) +
		taskChoiceValuesColumnWhere("list", selectedWhere) + taskChoiceValuesColumnWhere("employee", selectedWhere) +
		`, CASE WHEN $4 THEN COALESCE((SELECT jsonb_agg(jsonb_build_object('start',dm.start_pos,'end',dm.end_pos,'accountId',dm.account_id,'handleSnapshot',dm.handle_snapshot) ORDER BY dm.start_pos) FROM phara_task_description_mentions dm WHERE dm.task_id=t.id AND dm.active),'[]'::jsonb) ELSE '[]'::jsonb END, CASE WHEN $4 THEN t.description_body END` +
		` FROM phara_tasks t JOIN phara_task_spaces p ON p.space_id=t.space_id JOIN phara_accounts author ON author.id=t.author_id
        WHERE t.space_id=$1 AND t.id=ANY($2::bigint[]) ORDER BY array_position($2::bigint[],t.id)`
	rows, err := tx.Query(ctx, query, spaceID, ids, selected, hasDescription, accountID)
	if err != nil {
		return result, err
	}
	result, err = pgx.CollectRows(rows, pgx.RowToStructByPos[taskBoardCard])
	if err != nil {
		return result, err
	}
	groups := make([][]taskDescriptionAnchor, 0, len(result))
	bodies := make([]json.RawMessage, 0, len(result))
	for _, card := range result {
		groups = append(groups, card.DescriptionMentions)
		bodies = append(bodies, card.DescriptionBody)
	}
	people, err := descriptionPeople(ctx, tx, spaceID, groups...)
	if err != nil {
		return result, err
	}
	targets, err := compactTaskTargets(ctx, tx, accountID, bodies...)
	if err != nil {
		return result, err
	}
	for i := range result {
		if len(result[i].DescriptionBody) > 0 {
			refs, err := referencesInDocument(result[i].DescriptionBody)
			if err != nil {
				return result, err
			}
			for _, ref := range refs.TaskMentions {
				if target, ok := targets[ref.TaskID]; ok {
					if result[i].DescriptionTasks == nil {
						result[i].DescriptionTasks = map[int64]richTaskTarget{}
					}
					result[i].DescriptionTasks[ref.TaskID] = target
				}
			}
		}
		if len(result[i].DescriptionMentions) == 0 {
			continue
		}
		result[i].DescriptionPeople = map[int64]PersonRef{}
		for _, a := range result[i].DescriptionMentions {
			if person, ok := people[a.AccountID]; ok {
				result[i].DescriptionPeople[a.AccountID] = person
			}
		}
	}
	return result, nil
}
