package auth

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"net/http"
	"time"
)

const timelinePageSize = 200

type timelineRow struct {
	ID        int64   `json:"id"`
	Number    string  `json:"number"`
	Title     string  `json:"title"`
	Kind      string  `json:"kind"`
	ParentID  *int64  `json:"parentId"`
	Version   int64   `json:"version"`
	Status    string  `json:"status"`
	Completed bool    `json:"completed"`
	Archived  bool    `json:"archived"`
	Start     *string `json:"start"`
	End       *string `json:"end"`
	Sequence  int64   `json:"-"`
	Context   bool    `json:"context"`
}
type timelineEdge struct {
	From       int64  `json:"from"`
	To         int64  `json:"to"`
	FromNumber string `json:"fromNumber"`
	ToNumber   string `json:"toNumber"`
	FromTitle  string `json:"fromTitle"`
	ToTitle    string `json:"toTitle"`
}
type taskTimelinePage struct {
	Tasks    []timelineRow  `json:"tasks"`
	Edges    []timelineEdge `json:"edges"`
	Next     *int64         `json:"next"`
	Today    string         `json:"today"`
	Writable bool           `json:"writable"`
}

const timelineColumns = `SELECT t.id,p.code||'-'||t.number,t.title,t.kind,t.parent_id,t.version,
 st.name,st.is_completed,t.archived,to_char(t.timeline_start,'YYYY-MM-DD'),to_char(due.due_date,'YYYY-MM-DD'),t.number`

func (s *Service) registerTaskTimeline(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/spaces/{space}/tasks/timeline", s.libraryRoute(s.listTaskTimeline))
	mux.HandleFunc("PUT /api/spaces/{space}/tasks/{task}/timeline", s.sameOrigin(s.libraryRoute(s.editTaskTimeline)))
}

// Filter like the task list, adding ancestors of selected rows as context.
func (s *Service) listTaskTimeline(w http.ResponseWriter, r *http.Request, accountID, spaceID int64) {
	filter, err := parseTaskListFilter(r.URL.Query())
	if err != nil {
		taskError(w, err)
		return
	}
	var before *int64
	if raw := r.URL.Query().Get("before"); raw != "" {
		id, e := positiveID(raw)
		if e != nil {
			invalidLibraryInput(w, "task-list-cursor")
			return
		}
		before = &id
	}
	result := taskTimelinePage{Tasks: []timelineRow{}, Edges: []timelineEdge{}}
	ctx := r.Context()
	err = pgx.BeginTxFunc(ctx, s.db, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		role, e := libraryRole(ctx, tx, accountID, spaceID)
		if e != nil {
			return e
		}
		result.Writable = role == "editor"
		if e = tx.QueryRow(ctx, `SELECT to_char((statement_timestamp() AT TIME ZONE time_zone)::date,'YYYY-MM-DD') FROM phara_spaces WHERE id=$1`, spaceID).Scan(&result.Today); e != nil {
			return e
		}
		problems, e := checkTaskFieldFilters(ctx, tx, spaceID, filter.fields)
		if e != nil {
			return e
		}
		if len(problems) != 0 {
			return taskInputError("task-field-filter-unavailable")
		}
		limit := timelinePageSize + 1
		rows, e := tx.Query(ctx, timelineColumns+`,false`+taskCardTables+taskListSelection, filter.args(spaceID, accountID, before, &limit)...)
		if e != nil {
			return e
		}
		result.Tasks, e = pgx.CollectRows(rows, pgx.RowToStructByPos[timelineRow])
		if e != nil {
			return e
		}
		if len(result.Tasks) > timelinePageSize {
			next := result.Tasks[timelinePageSize-1].Sequence
			result.Next = &next
			result.Tasks = result.Tasks[:timelinePageSize]
		}
		ids := make([]int64, 0, len(result.Tasks))
		for _, task := range result.Tasks {
			ids = append(ids, task.ID)
		}
		if len(ids) == 0 {
			return nil
		}
		rows, e = tx.Query(ctx, `WITH RECURSIVE ancestors(id) AS (
    SELECT parent_id FROM phara_tasks WHERE space_id=$1 AND id=ANY($2) AND parent_id IS NOT NULL
    UNION SELECT t.parent_id FROM phara_tasks t JOIN ancestors a ON a.id=t.id WHERE t.space_id=$1 AND t.parent_id IS NOT NULL
   ) `+timelineColumns+`,true`+taskCardTables+` WHERE t.space_id=$1 AND t.id IN(SELECT id FROM ancestors) AND NOT(t.id=ANY($2))`, spaceID, ids, accountID)
		if e != nil {
			return e
		}
		parents, e := pgx.CollectRows(rows, pgx.RowToStructByPos[timelineRow])
		if e != nil {
			return e
		}
		result.Tasks = append(result.Tasks, parents...)
		for _, task := range parents {
			ids = append(ids, task.ID)
		}
		rows, e = tx.Query(ctx, `SELECT d.blocker_id,d.blocked_id,p.code||'-'||a.number,p.code||'-'||b.number,a.title,b.title
   FROM phara_task_dependencies d JOIN phara_task_spaces p ON p.space_id=d.space_id
   JOIN phara_tasks a ON a.id=d.blocker_id AND a.space_id=d.space_id JOIN phara_tasks b ON b.id=d.blocked_id AND b.space_id=d.space_id
   WHERE d.space_id=$1 AND (d.blocker_id=ANY($2) OR d.blocked_id=ANY($2)) ORDER BY d.blocker_id,d.blocked_id`, spaceID, ids)
		if e != nil {
			return e
		}
		result.Edges, e = pgx.CollectRows(rows, pgx.RowToStructByPos[timelineEdge])
		return e
	})
	if err != nil {
		taskError(w, err)
		return
	}
	respond(w, http.StatusOK, result)
}

type taskTimelineInput struct {
	Version int64   `json:"version"`
	Start   *string `json:"start"`
	End     *string `json:"end"`
	Clear   bool    `json:"clear,omitempty"`
}
type timelineRange struct {
	Start *string `json:"start"`
	End   *string `json:"end"`
}
type taskTimelineChange struct {
	From timelineRange `json:"from"`
	To   timelineRange `json:"to"`
}

func validTimelineDate(value *string) bool {
	if value == nil {
		return true
	}
	date, err := time.Parse(taskDateLayout, *value)
	return err == nil && date.Year() >= 1 && date.Year() <= 9999 && date.Format(taskDateLayout) == *value
}
func sameTimelineDate(a, b *string) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}
func (s *Service) editTaskTimeline(w http.ResponseWriter, r *http.Request, accountID, spaceID int64) {
	id, err := positiveID(r.PathValue("task"))
	if err != nil {
		taskError(w, err)
		return
	}
	var input taskTimelineInput
	if !readRequest(w, r, &input) {
		return
	}
	if input.Version < 1 || input.Clear != (input.Start == nil && input.End == nil) || !validTimelineDate(input.Start) || !validTimelineDate(input.End) || (input.Start == nil) != (input.End == nil) || (input.Start != nil && *input.Start > *input.End) {
		invalidLibraryInput(w, "task-timeline-range")
		return
	}
	ctx := r.Context()
	var card taskCard
	err = s.withLibraryRole(ctx, accountID, spaceID, true, func(tx pgx.Tx, _ string) error {
		var before timelineRange
		if e := tx.QueryRow(ctx, `SELECT to_char(timeline_start,'YYYY-MM-DD') FROM phara_tasks WHERE space_id=$1 AND id=$2 FOR UPDATE`, spaceID, id).Scan(&before.Start); e != nil {
			return e
		}
		card, err = loadTaskCard(ctx, tx, spaceID, id, accountID)
		if err != nil {
			return err
		}
		if card.Version != input.Version {
			return errTaskConflict
		}
		if card.Archived {
			return errTaskArchived
		}
		before.End = card.DueDate
		if sameTimelineDate(before.Start, input.Start) && sameTimelineDate(before.End, input.End) {
			return nil
		}
		var deadline taskFieldValue
		fieldErr := tx.QueryRow(ctx, `SELECT id,name,required,position FROM phara_task_fields WHERE space_id=$1 AND kind=$2 AND value_type='date' AND deadline AND NOT(hidden OR archived)`, spaceID, card.Kind).Scan(&deadline.ID, &deadline.Name, &deadline.Required, &deadline.Position)
		if fieldErr != nil && !errors.Is(fieldErr, pgx.ErrNoRows) {
			return fieldErr
		}
		change := taskVersionChange{timeline: &taskTimelineChange{From: before, To: timelineRange{Start: input.Start, End: input.End}}}
		var fallbackEnd *string
		if fieldErr == nil {
			if deadline.Required && input.End == nil {
				return &taskFieldValidationError{code: "task-date-required", id: deadline.ID, name: deadline.Name}
			}
			if !sameTimelineDate(before.End, input.End) {
				if e := saveTaskDateValue(ctx, tx, id, deadline, input.End); e != nil {
					return e
				}
				change.dates = append(change.dates, taskFieldChange{ID: deadline.ID, Name: deadline.Name, From: before.End, To: input.End})
			}
		} else {
			fallbackEnd = input.End
		}
		if _, e := tx.Exec(ctx, `UPDATE phara_tasks SET timeline_start=$3::text::date,timeline_end=$4::text::date,version=version+1 WHERE id=$1 AND space_id=$2`, id, spaceID, input.Start, fallbackEnd); e != nil {
			return e
		}
		card, err = loadTaskCard(ctx, tx, spaceID, id, accountID)
		if err != nil {
			return err
		}
		return s.recordTaskVersion(ctx, tx, card, accountID, change)
	})
	if err != nil {
		taskError(w, err)
		return
	}
	respond(w, http.StatusOK, card)
}

// Reject an explicit general-field edit that puts the deadline before the start.
func validateTimelineDateChanges(ctx context.Context, tx pgx.Tx, spaceID, taskID int64, kind string, dates []taskFieldChange) error {
	if len(dates) == 0 {
		return nil
	}
	var id int64
	var start *string
	err := tx.QueryRow(ctx, `SELECT f.id,to_char(t.timeline_start,'YYYY-MM-DD') FROM phara_tasks t JOIN phara_task_fields f ON f.space_id=t.space_id AND f.kind=t.kind AND f.value_type='date' AND f.deadline AND NOT(f.hidden OR f.archived) WHERE t.id=$1 AND t.space_id=$2 AND t.kind=$3`, taskID, spaceID, kind).Scan(&id, &start)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && start == nil) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, change := range dates {
		if change.ID == id && change.To != nil && *change.To < *start {
			return taskInputError("task-timeline-range")
		}
	}
	return nil
}
