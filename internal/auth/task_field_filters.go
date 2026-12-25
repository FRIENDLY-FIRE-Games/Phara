package auth

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const taskFieldFilterLimit = 12

type taskFieldFilter struct {
	FieldID  int64   `json:"fieldId"`
	Type     string  `json:"type"`
	Operator string  `json:"operator"`
	Value    *string `json:"value,omitempty"`
	ChoiceID int64   `json:"choiceId,omitempty"`
}

func validTaskFieldFilters(filters []taskFieldFilter) bool {
	if len(filters) > taskFieldFilterLimit {
		return false
	}
	for i := range filters {
		if !filters[i].normalize() {
			return false
		}
	}
	return true
}

func (f *taskFieldFilter) normalize() bool {
	if f.FieldID < 1 || !validTaskFieldType(f.Type) {
		return false
	}
	if f.Operator == "empty" || f.Operator == "set" {
		return f.Value == nil && f.ChoiceID == 0
	}
	if f.Type == "list" || f.Type == "employee" {
		return f.Operator == "has" && f.Value == nil && f.ChoiceID > 0
	}
	if f.Value == nil || f.ChoiceID != 0 {
		return false
	}
	value := strings.TrimSpace(*f.Value)
	switch f.Type {
	case "text":
		if (f.Operator != "eq" && f.Operator != "contains") || value == "" || len(value) > 120 || !validTaskText(value) {
			return false
		}
	case "checkbox":
		if f.Operator != "eq" || (value != "true" && value != "false") {
			return false
		}
	case "date", "number":
		if f.Operator != "eq" && f.Operator != "gte" && f.Operator != "lte" {
			return false
		}
		if f.Type == "date" {
			date, err := time.Parse(taskDateLayout, value)
			if err != nil || date.Year() < 1 || date.Format(taskDateLayout) != value {
				return false
			}
		} else {
			var valid bool
			value, valid = normalizeTaskNumber(value)
			if !valid {
				return false
			}
		}
	}
	f.Value = &value
	return true
}

type taskFieldFilterProblem struct {
	Index      int    `json:"index"`
	FieldName  string `json:"fieldName,omitempty"`
	ChoiceName string `json:"choiceName,omitempty"`
	Reason     string `json:"reason"`
}

func checkTaskFieldFilters(ctx context.Context, tx pgx.Tx, spaceID int64, filters []taskFieldFilter) ([]taskFieldFilterProblem, error) {
	if len(filters) == 0 {
		return nil, nil
	}
	rows, err := tx.Query(ctx, `SELECT (entry.ordinality-1)::int,
		CASE WHEN NOT f.hidden OR f.archived THEN f.name ELSE '' END,
		CASE WHEN NOT f.hidden OR f.archived THEN COALESCE(o.name,'') ELSE '' END,
		CASE WHEN f.id IS NULL OR f.value_type<>criteria.type THEN 'unavailable'
			WHEN f.archived THEN 'archived' WHEN f.hidden THEN 'hidden' ELSE 'unavailable' END
		FROM jsonb_array_elements($2::jsonb) WITH ORDINALITY AS entry(filter,ordinality)
		CROSS JOIN LATERAL jsonb_to_record(entry.filter) AS criteria("fieldId" bigint,type text,"choiceId" bigint)
		LEFT JOIN phara_task_fields f ON f.space_id=$1 AND f.id=criteria."fieldId"
		LEFT JOIN phara_task_list_options o ON f.value_type='list' AND o.field_id=f.id AND o.id=criteria."choiceId"
		WHERE f.id IS NULL OR f.value_type<>criteria.type OR f.archived OR f.hidden
			OR (criteria.type='list' AND criteria."choiceId" IS NOT NULL AND o.id IS NULL)
		ORDER BY entry.ordinality`, spaceID, filters)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[taskFieldFilterProblem])
}

func listTaskEmployeeFilterOptions(ctx context.Context, tx pgx.Tx, spaceID int64) ([]taskChoiceOption, error) {
	rows, err := tx.Query(ctx, `SELECT DISTINCT a.id,a.email,phara_space_person_json(f.space_id,a.id) FROM phara_task_fields f
		JOIN phara_task_employee_values v ON v.field_id=f.id
		JOIN phara_tasks t ON t.id=v.task_id AND t.space_id=f.space_id
		JOIN phara_accounts a ON a.id=v.account_id
		WHERE f.space_id=$1 AND NOT (f.hidden OR f.archived) ORDER BY a.email`, spaceID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (taskChoiceOption, error) {
		var option taskChoiceOption
		err := row.Scan(&option.ID, &option.Name, &option.Person)
		return option, err
	})
}

// Every condition must match a visible field of the card's kind. A missing value
// and a missing field are different: only the former matches "empty".
const taskFieldFilterSQL = `NOT EXISTS (
	SELECT 1 FROM jsonb_to_recordset($12::jsonb) AS criteria("fieldId" bigint, type text, operator text, value text, "choiceId" bigint)
	WHERE NOT EXISTS (
		SELECT 1 ` + taskFieldValuesFrom + `t.id` + taskTextValuesJoin + `t.id` + taskNumberValuesJoin + `t.id` + taskCheckboxValuesJoin + `t.id
		WHERE f.id=criteria."fieldId" AND f.space_id=t.space_id AND f.kind=t.kind AND f.value_type=criteria.type
			AND NOT (f.hidden OR f.archived)
			AND CASE
				WHEN f.value_type IN ('list','employee') THEN (criteria.operator<>'empty') = CASE f.value_type
					WHEN 'list' THEN EXISTS (SELECT 1 FROM phara_task_list_values lv WHERE lv.task_id=t.id AND lv.field_id=f.id
						AND (criteria."choiceId" IS NULL OR lv.option_id=criteria."choiceId"))
					ELSE EXISTS (SELECT 1 FROM phara_task_employee_values ev WHERE ev.task_id=t.id AND ev.field_id=f.id
						AND (criteria."choiceId" IS NULL OR ev.account_id=criteria."choiceId")) END
				WHEN criteria.operator='empty' THEN (` + taskFieldValueSQL + `) IS NULL
				WHEN criteria.operator='set' THEN (` + taskFieldValueSQL + `) IS NOT NULL
				WHEN criteria.operator='eq' THEN (` + taskFieldValueSQL + `)=criteria.value
				WHEN criteria.operator='contains' THEN strpos(lower(v.value),lower(criteria.value))>0
				WHEN f.value_type='date' THEN CASE criteria.operator WHEN 'gte' THEN d.value>=criteria.value::date ELSE d.value<=criteria.value::date END
				WHEN f.value_type='number' THEN CASE criteria.operator WHEN 'gte' THEN n.value>=criteria.value::numeric ELSE n.value<=criteria.value::numeric END
			END
	)
)`
