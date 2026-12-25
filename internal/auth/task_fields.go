package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const taskDateLayout = time.DateOnly

var (
	errTaskFieldSettings         = errors.New("invalid task field settings")
	errTaskFieldSettingsConflict = errors.New("task field settings changed")
	taskNumberPattern            = regexp.MustCompile(`^[+-]?[0-9]{1,20}(\.[0-9]{1,10})?$`)
)

type taskField struct {
	Type     string             `json:"type"`
	ID       int64              `json:"id"`
	Kind     string             `json:"kind"`
	Name     string             `json:"name"`
	Position int                `json:"position"`
	Required bool               `json:"required"`
	Hidden   bool               `json:"hidden"`
	Archived bool               `json:"archived"`
	Deadline bool               `json:"deadline"`
	Version  int64              `json:"version"`
	Multiple bool               `json:"multiple"`
	Options  []taskChoiceOption `json:"options,omitempty"`
	Watch    bool               `json:"watch"`
}

type taskFieldValue struct {
	Type     string  `json:"-"`
	ID       int64   `json:"id"`
	Name     string  `json:"name"`
	Required bool    `json:"required"`
	Position int     `json:"position"`
	Value    *string `json:"value"`
}

type taskFieldInput struct {
	ID    int64   `json:"id"`
	Value *string `json:"value"`
}

type taskFieldChange struct {
	ID     int64   `json:"id"`
	Name   string  `json:"name"`
	From   *string `json:"from"`
	To     *string `json:"to"`
	Reason string  `json:"reason,omitempty"`
}

type taskFieldValidationError struct {
	code string
	id   int64
	name string
}

func (e *taskFieldValidationError) Error() string { return fmt.Sprintf("%s: field %d", e.code, e.id) }

func validTaskKind(kind string) bool {
	return kind == taskKindEpic || kind == taskKindTask || kind == taskKindSubtask
}

func listTaskFields(ctx context.Context, tx pgx.Tx, spaceID int64, manage bool) ([]taskField, error) {
	rows, err := tx.Query(ctx, `SELECT value_type,f.id,kind,f.name,position,required,hidden,archived,deadline,version,multiple,`+taskListOptionsSQL+`,watch
		FROM phara_task_fields f WHERE space_id=$1 AND ($2 OR NOT (hidden OR archived))
		ORDER BY kind,position,id`, spaceID, manage)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[taskField])
}

func (s *Service) saveTaskField(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	spaceID, err := positiveID(r.PathValue("space"))
	if err != nil {
		taskError(w, err)
		return
	}
	var id int64
	if r.Method == http.MethodPut {
		id, err = positiveID(r.PathValue("field"))
		if err != nil {
			taskError(w, err)
			return
		}
	}
	var field taskField
	if !readJSON(w, r, &field, taskMutationJSONLimit) {
		return
	}
	legacyDate := strings.Contains(r.Pattern, "/task-date-fields")
	settingsCode := "task-field-settings"
	if legacyDate {
		settingsCode = "task-date-settings"
	}
	if legacyDate && field.Type == "" {
		field.Type = "date"
	}
	field.Name = strings.TrimSpace(field.Name)
	if !validGroupName(field.Name) || !validTaskKind(field.Kind) || field.Position < 1 || field.Position > 10000 ||
		!validTaskFieldType(field.Type) || (legacyDate && field.Type != "date") ||
		(field.Type != "list" && len(field.Options) != 0) || (field.Multiple && field.Type != "list" && field.Type != "employee") ||
		(field.Watch && field.Type != "employee") || !validTaskListOptions(field.Options) ||
		(field.Required && field.Hidden) || (field.Deadline && (field.Hidden || field.Type != "date")) || (id != 0 && field.Version < 1) {
		invalidLibraryInput(w, settingsCode)
		return
	}
	ctx := r.Context()
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := taskSettingsAccess(ctx, tx, account, spaceID, true); err != nil {
			return err
		}
		if id != 0 {
			var kind, fieldType string
			var version int64
			if err := tx.QueryRow(ctx, `SELECT kind,value_type,version FROM phara_task_fields WHERE id=$1 AND space_id=$2`, id, spaceID).Scan(&kind, &fieldType, &version); err != nil {
				return err
			}
			if version != field.Version {
				return errTaskFieldSettingsConflict
			}
			if kind != field.Kind || fieldType != field.Type {
				return errTaskFieldSettings
			}
		}
		if field.Deadline {
			if _, err := tx.Exec(ctx, `UPDATE phara_task_fields SET deadline=false,version=version+1
				WHERE space_id=$1 AND kind=$2 AND deadline AND id<>$3`, spaceID, field.Kind, id); err != nil {
				return err
			}
		}
		if id == 0 {
			err = tx.QueryRow(ctx, `INSERT INTO phara_task_fields (space_id,kind,name,position,required,hidden,archived,deadline,value_type,multiple,watch)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) RETURNING id,version`, spaceID, field.Kind, field.Name, field.Position,
				field.Required, field.Hidden, field.Archived, field.Deadline, field.Type, field.Multiple, field.Watch).Scan(&field.ID, &field.Version)
		} else {
			field.ID = id
			err = tx.QueryRow(ctx, `UPDATE phara_task_fields SET name=$2,position=$3,required=$4,hidden=$5,archived=$6,deadline=$7,multiple=$8,watch=$9,version=version+1
				WHERE id=$1 RETURNING version`, id, field.Name, field.Position, field.Required, field.Hidden, field.Archived, field.Deadline, field.Multiple, field.Watch).Scan(&field.Version)
		}
		if err != nil || field.Type != "list" {
			return err
		}
		return saveTaskListOptions(ctx, tx, &field)
	})
	switch {
	case errors.Is(err, errTaskFieldSettings):
		invalidLibraryInput(w, settingsCode)
		return
	case errors.Is(err, errTaskFieldSettingsConflict):
		respond(w, http.StatusConflict, map[string]string{"error": settingsCode + "-conflict"})
		return
	case err != nil:
		taskError(w, err)
		return
	}
	status := http.StatusOK
	if id == 0 {
		status = http.StatusCreated
	}
	respond(w, status, field)
}

const taskFieldValueSQL = `CASE f.value_type WHEN 'date' THEN to_char(d.value,'YYYY-MM-DD')
	WHEN 'number' THEN trim_scale(n.value)::text WHEN 'checkbox' THEN c.value::text ELSE v.value END`

const taskFieldValuesFrom = `FROM phara_task_fields f
	LEFT JOIN phara_task_date_values d ON d.field_id=f.id AND f.value_type='date' AND d.task_id=`

const taskTextValuesJoin = ` LEFT JOIN phara_task_text_values v ON v.field_id=f.id AND f.value_type='text' AND v.task_id=`
const taskNumberValuesJoin = ` LEFT JOIN phara_task_number_values n ON n.field_id=f.id AND f.value_type='number' AND n.task_id=`
const taskCheckboxValuesJoin = ` LEFT JOIN phara_task_checkbox_values c ON c.field_id=f.id AND f.value_type='checkbox' AND c.task_id=`

func taskFieldValuesColumn(fieldType string) string {
	return taskFieldValuesColumnWhere(fieldType, "")
}

func taskFieldValuesColumnWhere(fieldType, extraWhere string) string {
	return `, COALESCE((SELECT jsonb_agg(jsonb_build_object('id',f.id,'name',f.name,'required',f.required,'position',f.position,'value',` + taskFieldValueSQL + `)
		ORDER BY f.position,f.id) ` + taskFieldValuesFrom + `t.id` + taskTextValuesJoin + `t.id` + taskNumberValuesJoin + `t.id` + taskCheckboxValuesJoin + `t.id
		WHERE f.space_id=t.space_id AND f.kind=t.kind AND NOT (f.hidden OR f.archived)` + extraWhere + ` AND f.value_type='` + fieldType + `'),'[]'::jsonb)`
}

type taskFieldChanges struct {
	dates      []taskFieldChange
	text       []taskFieldChange
	numbers    []taskFieldChange
	checkboxes []taskFieldChange
	lists      []taskFieldChange
	employees  []taskFieldChange
}

func saveTaskFieldValues(ctx context.Context, tx pgx.Tx, spaceID, taskID int64, kind string, dates, text, numbers, checkboxes []taskFieldInput, lists, employees []taskChoiceInput, preview bool) (taskFieldChanges, error) {
	var changes taskFieldChanges
	rows, err := tx.Query(ctx, `SELECT f.value_type,f.id,f.name,f.required,f.position,`+taskFieldValueSQL+" "+taskFieldValuesFrom+`$2`+taskTextValuesJoin+`$2`+taskNumberValuesJoin+`$2`+taskCheckboxValuesJoin+`$2
		WHERE f.space_id=$1 AND f.kind=$3 AND f.value_type NOT IN ('list','employee') AND NOT (f.hidden OR f.archived) ORDER BY f.position,f.id`, spaceID, taskID, kind)
	if err != nil {
		return changes, err
	}
	fields, err := pgx.CollectRows(rows, pgx.RowToStructByPos[taskFieldValue])
	if err != nil {
		return changes, err
	}
	type update struct {
		fieldType string
		value     *string
	}
	updates := make(map[int64]update)
	for _, entries := range []struct {
		fieldType string
		input     []taskFieldInput
	}{{"date", dates}, {"text", text}, {"number", numbers}, {"checkbox", checkboxes}} {
		for _, entry := range entries.input {
			if _, duplicate := updates[entry.ID]; duplicate {
				return changes, &taskFieldValidationError{code: "task-" + entries.fieldType + "-field", id: entry.ID}
			}
			updates[entry.ID] = update{fieldType: entries.fieldType, value: entry.Value}
		}
	}
	for _, field := range fields {
		entry, changed := updates[field.ID]
		value := field.Value
		if changed {
			if entry.fieldType != field.Type {
				return changes, &taskFieldValidationError{code: "task-" + entry.fieldType + "-field", id: field.ID}
			}
			value = entry.value
			if field.Type == "text" && value != nil {
				trimmed := strings.TrimSpace(*value)
				value = nil
				if trimmed != "" {
					value = &trimmed
				}
			}
			if field.Type == "number" && value != nil {
				decimal, valid := normalizeTaskNumber(*value)
				if !valid {
					return changes, &taskFieldValidationError{code: "task-number-value", id: field.ID, name: field.Name}
				}
				value = &decimal
			}
			delete(updates, field.ID)
		}
		if field.Required && value == nil {
			return changes, &taskFieldValidationError{code: "task-" + field.Type + "-required", id: field.ID, name: field.Name}
		}
		if !changed || (value == nil && field.Value == nil) || (value != nil && field.Value != nil && *value == *field.Value) {
			continue
		}
		if value != nil {
			if field.Type == "date" {
				parsed, err := time.Parse(taskDateLayout, *value)
				if err != nil || parsed.Year() < 1 || parsed.Format(taskDateLayout) != *value {
					return changes, &taskFieldValidationError{code: "task-date-value", id: field.ID, name: field.Name}
				}
			} else if field.Type == "text" && !validTaskText(*value) {
				return changes, &taskFieldValidationError{code: "task-text-value", id: field.ID, name: field.Name}
			} else if field.Type == "checkbox" && *value != "true" && *value != "false" {
				return changes, &taskFieldValidationError{code: "task-checkbox-value", id: field.ID, name: field.Name}
			}
		}
		change := taskFieldChange{ID: field.ID, Name: field.Name, From: field.Value, To: value}
		switch field.Type {
		case "date":
			changes.dates = append(changes.dates, change)
			if !preview {
				err = saveTaskDateValue(ctx, tx, taskID, field, value)
			}
		case "number":
			changes.numbers = append(changes.numbers, change)
			if !preview {
				err = saveTaskNumberValue(ctx, tx, taskID, field.ID, value)
			}
		case "checkbox":
			changes.checkboxes = append(changes.checkboxes, change)
			if !preview {
				err = saveTaskCheckboxValue(ctx, tx, taskID, field.ID, value)
			}
		case "text":
			changes.text = append(changes.text, change)
			if !preview {
				err = saveTaskTextValue(ctx, tx, taskID, field, value)
			}
		}
		if err != nil {
			return changes, err
		}
	}
	for id, entry := range updates {
		return changes, &taskFieldValidationError{code: "task-" + entry.fieldType + "-field", id: id}
	}
	changes.lists, err = saveTaskChoices(ctx, tx, spaceID, taskID, kind, "list", lists, preview)
	if err == nil {
		changes.employees, err = saveTaskChoices(ctx, tx, spaceID, taskID, kind, "employee", employees, preview)
	}
	return changes, err
}

func validTaskFieldType(fieldType string) bool {
	switch fieldType {
	case "date", "text", "number", "checkbox", "list", "employee":
		return true
	default:
		return false
	}
}

func normalizeTaskNumber(value string) (string, bool) {
	value = strings.TrimSpace(value)
	if !taskNumberPattern.MatchString(value) {
		return "", false
	}
	negative := strings.HasPrefix(value, "-")
	integer, fraction, _ := strings.Cut(strings.TrimLeft(value, "+-"), ".")
	integer = strings.TrimLeft(integer, "0")
	if integer == "" {
		integer = "0"
	}
	fraction = strings.TrimRight(fraction, "0")
	if fraction != "" {
		integer += "." + fraction
	}
	if negative && integer != "0" {
		integer = "-" + integer
	}
	return integer, true
}

func saveTaskNumberValue(ctx context.Context, tx pgx.Tx, taskID, fieldID int64, value *string) error {
	if value == nil {
		_, err := tx.Exec(ctx, `DELETE FROM phara_task_number_values WHERE task_id=$1 AND field_id=$2`, taskID, fieldID)
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO phara_task_number_values (task_id,field_id,value) VALUES ($1,$2,$3::text::numeric)
		ON CONFLICT (task_id,field_id) DO UPDATE SET value=EXCLUDED.value`, taskID, fieldID, *value)
	return err
}

func saveTaskCheckboxValue(ctx context.Context, tx pgx.Tx, taskID, fieldID int64, value *string) error {
	if value == nil {
		_, err := tx.Exec(ctx, `DELETE FROM phara_task_checkbox_values WHERE task_id=$1 AND field_id=$2`, taskID, fieldID)
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO phara_task_checkbox_values (task_id,field_id,value) VALUES ($1,$2,$3)
		ON CONFLICT (task_id,field_id) DO UPDATE SET value=EXCLUDED.value`, taskID, fieldID, *value == "true")
	return err
}

func saveTaskDateValue(ctx context.Context, tx pgx.Tx, taskID int64, field taskFieldValue, value *string) error {
	if value == nil {
		_, err := tx.Exec(ctx, `DELETE FROM phara_task_date_values WHERE task_id=$1 AND field_id=$2`, taskID, field.ID)
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO phara_task_date_values (task_id,field_id,value) VALUES ($1,$2,$3::text::date)
		ON CONFLICT (task_id,field_id) DO UPDATE SET value=EXCLUDED.value`, taskID, field.ID, *value)
	return err
}

func saveTaskTextValue(ctx context.Context, tx pgx.Tx, taskID int64, field taskFieldValue, value *string) error {
	if value == nil {
		_, err := tx.Exec(ctx, `DELETE FROM phara_task_text_values WHERE task_id=$1 AND field_id=$2`, taskID, field.ID)
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO phara_task_text_values (task_id,field_id,value) VALUES ($1,$2,$3)
		ON CONFLICT (task_id,field_id) DO UPDATE SET value=EXCLUDED.value`, taskID, field.ID, *value)
	return err
}
