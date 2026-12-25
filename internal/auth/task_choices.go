package auth

import (
	"context"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

type taskChoiceOption struct {
	ID       int64      `json:"id"`
	Name     string     `json:"name"`
	Excluded bool       `json:"excluded,omitempty"`
	Person   *PersonRef `json:"person,omitempty"`
}

type taskChoiceInput struct {
	ID    int64   `json:"id"`
	Value []int64 `json:"value"`
	mode  string
}

type taskChoiceValue struct {
	ID       int64              `json:"id"`
	Name     string             `json:"name"`
	Required bool               `json:"required"`
	Position int                `json:"position"`
	Multiple bool               `json:"multiple"`
	Options  []taskChoiceOption `json:"options"`
	Value    []int64            `json:"value"`
}

func mergeAgentChoices(existing, changes []taskChoiceInput) []taskChoiceInput {
	for _, change := range changes {
		index := slices.IndexFunc(existing, func(field taskChoiceInput) bool { return field.ID == change.ID })
		if index < 0 {
			existing = append(existing, change)
		} else {
			existing[index] = change
		}
	}
	return existing
}

const taskListOptionsSQL = `COALESCE((SELECT jsonb_agg(jsonb_build_object('id',o.id,'name',o.name,'excluded',o.excluded) ORDER BY o.id)
	FROM phara_task_list_options o WHERE o.field_id=f.id),'[]'::jsonb)`

func validTaskListOptions(options []taskChoiceOption) bool {
	if len(options) > 200 {
		return false
	}
	seen := make(map[int64]bool, len(options))
	for i := range options {
		option := &options[i]
		option.Name = strings.TrimSpace(option.Name)
		if !validGroupName(option.Name) || option.ID < 0 || (option.ID == 0 && option.Excluded) || seen[option.ID] {
			return false
		}
		if option.ID != 0 {
			seen[option.ID] = true
		}
	}
	return true
}

func saveTaskListOptions(ctx context.Context, tx pgx.Tx, field *taskField) error {
	// An omitted options property preserves the existing catalog.
	if field.Options != nil {
		ids := make([]int64, 0, len(field.Options))
		for i := range field.Options {
			option := &field.Options[i]
			if option.ID == 0 {
				if err := tx.QueryRow(ctx, `INSERT INTO phara_task_list_options (field_id,name) VALUES ($1,$2) RETURNING id`, field.ID, option.Name).Scan(&option.ID); err != nil {
					return err
				}
			} else {
				result, err := tx.Exec(ctx, `UPDATE phara_task_list_options SET name=$3,excluded=$4 WHERE field_id=$1 AND id=$2`, field.ID, option.ID, option.Name, option.Excluded)
				if err != nil {
					return err
				}
				if result.RowsAffected() != 1 {
					return errTaskFieldSettings
				}
			}
			ids = append(ids, option.ID)
		}
		if _, err := tx.Exec(ctx, `UPDATE phara_task_list_options SET excluded=true WHERE field_id=$1 AND NOT excluded AND NOT (id=ANY($2))`, field.ID, ids); err != nil {
			return err
		}
	}
	return tx.QueryRow(ctx, `SELECT `+taskListOptionsSQL+` FROM phara_task_fields f WHERE f.id=$1`, field.ID).Scan(&field.Options)
}

func taskChoiceSQL(fieldType, taskID string) (options, values string) {
	if fieldType == "employee" {
		return `COALESCE((SELECT jsonb_agg(jsonb_build_object('id',a.id,'name',a.email,'person',phara_space_person_json(f.space_id,a.id)) ORDER BY a.email)
			FROM phara_accounts a WHERE EXISTS (SELECT 1 FROM phara_task_employee_values ev WHERE ev.field_id=f.id AND ev.task_id=` + taskID + ` AND ev.account_id=a.id)),'[]'::jsonb)`,
			`ARRAY(SELECT v.account_id FROM phara_task_employee_values v WHERE v.field_id=f.id AND v.task_id=` + taskID + ` ORDER BY v.account_id)`
	}
	return taskListOptionsSQL, `ARRAY(SELECT v.option_id FROM phara_task_list_values v WHERE v.field_id=f.id AND v.task_id=` + taskID + ` ORDER BY v.option_id)`
}

func taskChoiceValuesColumn(fieldType string) string {
	return taskChoiceValuesColumnWhere(fieldType, "")
}

func taskChoiceValuesColumnWhere(fieldType, extraWhere string) string {
	options, values := taskChoiceSQL(fieldType, "t.id")
	return `, COALESCE((SELECT jsonb_agg(jsonb_build_object('id',f.id,'name',f.name,'required',f.required,'position',f.position,
		'multiple',f.multiple,'options',` + options + `,'value',` + values + `) ORDER BY f.position,f.id)
		FROM phara_task_fields f WHERE f.space_id=t.space_id AND f.kind=t.kind AND NOT (f.hidden OR f.archived)` + extraWhere + ` AND f.value_type='` + fieldType + `'),'[]'::jsonb)`
}

func saveTaskChoices(ctx context.Context, tx pgx.Tx, spaceID, taskID int64, kind, fieldType string, inputs []taskChoiceInput, preview bool) ([]taskFieldChange, error) {
	options, values := taskChoiceSQL(fieldType, "$2")
	rows, err := tx.Query(ctx, `SELECT f.id,f.name,f.required,f.position,f.multiple,`+options+`,`+values+`
		FROM phara_task_fields f WHERE f.space_id=$1 AND f.kind=$3 AND f.value_type=$4 AND NOT (f.hidden OR f.archived)
		ORDER BY f.position,f.id`, spaceID, taskID, kind, fieldType)
	if err != nil {
		return nil, err
	}
	fields, err := pgx.CollectRows(rows, pgx.RowToStructByPos[taskChoiceValue])
	if err != nil {
		return nil, err
	}
	updates := make(map[int64]taskChoiceInput, len(inputs))
	for _, input := range inputs {
		if _, duplicate := updates[input.ID]; duplicate || !validTaskChoiceIDs(input.Value) {
			return nil, &taskFieldValidationError{code: "task-" + fieldType + "-value", id: input.ID}
		}
		updates[input.ID] = input
	}
	var changes []taskFieldChange
	var editors []taskAssignee
	if fieldType == "employee" && len(fields) != 0 {
		editors, err = listTaskAssignees(ctx, tx, spaceID)
		if err != nil {
			return nil, err
		}
	}
	for _, field := range fields {
		value := field.Value
		if input, changed := updates[field.ID]; changed {
			value = applyTaskChoiceInput(value, input)
			delete(updates, field.ID)
		}
		if field.Required && len(value) == 0 {
			return nil, &taskFieldValidationError{code: "task-" + fieldType + "-required", id: field.ID, name: field.Name}
		}
		if !field.Multiple && len(value) > 1 {
			return nil, &taskFieldValidationError{code: "task-" + fieldType + "-limit", id: field.ID, name: field.Name}
		}
		byID := make(map[int64]taskChoiceOption, len(field.Options))
		for _, option := range field.Options {
			option.Excluded = option.Excluded || fieldType == "employee"
			byID[option.ID] = option
		}
		for _, editor := range editors {
			byID[editor.ID] = taskChoiceOption{ID: editor.ID, Name: editor.Email, Person: editor.Person}
		}
		for _, id := range value {
			if option, allowed := byID[id]; !allowed || option.Excluded {
				return nil, &taskFieldValidationError{code: "task-" + fieldType + "-value", id: field.ID, name: field.Name}
			}
		}
		if slices.Equal(value, field.Value) {
			continue
		}
		changes = append(changes, taskFieldChange{ID: field.ID, Name: field.Name, From: taskChoiceLabels(field.Value, byID), To: taskChoiceLabels(value, byID)})
		if !preview {
			if err := writeTaskChoices(ctx, tx, taskID, field.ID, fieldType, value); err != nil {
				return nil, err
			}
		}
	}
	for id := range updates {
		return nil, &taskFieldValidationError{code: "task-" + fieldType + "-field", id: id}
	}
	return changes, nil
}

func validTaskChoiceIDs(ids []int64) bool {
	seen := make(map[int64]bool, len(ids))
	for _, id := range ids {
		if id <= 0 || seen[id] {
			return false
		}
		seen[id] = true
	}
	return len(ids) <= 200
}

func applyTaskChoiceInput(previous []int64, input taskChoiceInput) []int64 {
	value := slices.Clone(input.Value)
	switch input.mode {
	case "add":
		value = append(value, previous...)
	case "remove":
		value = slices.DeleteFunc(slices.Clone(previous), func(id int64) bool { return slices.Contains(input.Value, id) })
	}
	slices.Sort(value)
	return slices.Compact(value)
}

func taskChoiceLabels(ids []int64, options map[int64]taskChoiceOption) *string {
	if len(ids) == 0 {
		return nil
	}
	names := make([]string, 0, len(ids))
	for _, id := range ids {
		names = append(names, options[id].Name)
	}
	label := strings.Join(names, ", ")
	return &label
}

func writeTaskChoices(ctx context.Context, tx pgx.Tx, taskID, fieldID int64, fieldType string, value []int64) error {
	if fieldType == "employee" {
		if _, err := tx.Exec(ctx, `DELETE FROM phara_task_employee_values WHERE task_id=$1 AND field_id=$2`, taskID, fieldID); err != nil || len(value) == 0 {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO phara_task_employee_values (task_id,field_id,account_id) SELECT $1,$2,id FROM unnest($3::bigint[]) AS ids(id)`, taskID, fieldID, value)
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM phara_task_list_values WHERE task_id=$1 AND field_id=$2`, taskID, fieldID); err != nil || len(value) == 0 {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO phara_task_list_values (task_id,field_id,option_id) SELECT $1,$2,id FROM unnest($3::bigint[]) AS ids(id)`, taskID, fieldID, value)
	return err
}
