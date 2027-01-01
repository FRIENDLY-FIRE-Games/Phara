package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

var (
	taskSpaceCodePattern = regexp.MustCompile(`^[A-Z][A-Z0-9]{0,15}$`)
	errTaskCodeLocked    = errors.New("space already has tasks")
	errTaskNotConfigured = errors.New("tasks are not configured for this space")
	errTaskConflict      = errors.New("task version changed")
	errTaskArchived      = errors.New("archived task is read-only")
	errTaskStatus        = errors.New("task status does not belong to this space")
	errTaskAssignee      = errors.New("task assignee cannot edit this space")
)

type taskCard struct {
	ID               int64      `json:"id"`
	Number           string     `json:"number"`
	Title            string     `json:"title"`
	StatusID         int64      `json:"statusId"`
	Status           string     `json:"status"`
	Completed        bool       `json:"completed"`
	Version          int64      `json:"version"`
	AssigneeID       *int64     `json:"assigneeId"`
	AssigneeEmail    *string    `json:"assigneeEmail"`
	Archived         bool       `json:"archived"`
	Kind             string     `json:"kind"`
	ParentID         *int64     `json:"parentId"`
	AssignedToMe     bool       `json:"assignedToMe"`
	CreatedByMe      bool       `json:"createdByMe"`
	Watching         bool       `json:"watching"`
	WatchingManually bool       `json:"watchingManually"`
	DueDate          *string    `json:"dueDate"`
	Overdue          bool       `json:"overdue"`
	AssigneePerson   *PersonRef `json:"assigneePerson"`
}

type taskDetailCard struct {
	taskCard
	Description        string            `json:"description"`
	Documents          []taskDocument    `json:"documents"`
	Parent             *relatedTask      `json:"parent"`
	Children           []relatedTask     `json:"children"`
	Blockers           []relatedTask     `json:"blockers"`
	Dependents         []relatedTask     `json:"dependents"`
	NotificationsMuted bool              `json:"notificationsMuted"`
	DateValues         []taskFieldValue  `json:"dateValues"`
	TextValues         []taskFieldValue  `json:"textValues"`
	NumberValues       []taskFieldValue  `json:"numberValues"`
	CheckboxValues     []taskFieldValue  `json:"checkboxValues"`
	ListValues         []taskChoiceValue `json:"listValues"`
	EmployeeValues     []taskChoiceValue `json:"employeeValues"`
}

type taskDescriptionChange struct {
	From         string                  `json:"from"`
	To           string                  `json:"to"`
	FromMentions []taskDescriptionAnchor `json:"fromMentions,omitempty"`
	FromBody     json.RawMessage         `json:"fromBody,omitempty"`
	ToMentions   []taskDescriptionAnchor `json:"toMentions,omitempty"`
	ToBody       json.RawMessage         `json:"toBody,omitempty"`
}

type taskVersion struct {
	Version           int64                  `json:"version"`
	Title             string                 `json:"title"`
	StatusID          int64                  `json:"statusId"`
	Status            string                 `json:"status"`
	Author            string                 `json:"author"`
	AuthorPerson      *PersonRef             `json:"authorPerson"`
	Agent             bool                   `json:"agent,omitempty"`
	CreatedAt         time.Time              `json:"createdAt"`
	AssigneeEmail     *string                `json:"assigneeEmail"`
	DocumentChange    *taskDocumentChange    `json:"documentChange,omitempty"`
	ArchiveChange     *bool                  `json:"archiveChange,omitempty"`
	ParentChange      *taskParentChange      `json:"parentChange,omitempty"`
	DependencyChange  *taskDependencyChange  `json:"dependencyChange,omitempty"`
	DateChanges       []taskFieldChange      `json:"dateChanges,omitempty"`
	TextChanges       []taskFieldChange      `json:"textChanges,omitempty"`
	NumberChanges     []taskFieldChange      `json:"numberChanges,omitempty"`
	CheckboxChanges   []taskFieldChange      `json:"checkboxChanges,omitempty"`
	ListChanges       []taskFieldChange      `json:"listChanges,omitempty"`
	EmployeeChanges   []taskFieldChange      `json:"employeeChanges,omitempty"`
	CopyChange        *taskCopyChange        `json:"copyChange,omitempty"`
	AttachmentChange  *taskAttachmentChange  `json:"attachmentChange,omitempty"`
	DescriptionChange *taskDescriptionChange `json:"descriptionChange,omitempty"`
	TimelineChange    *taskTimelineChange    `json:"timelineChange,omitempty"`
}

type taskVersionChange struct {
	attachment  *taskAttachmentChange
	description *taskDescriptionChange
	document    *taskDocumentChange
	archive     *bool
	parent      *taskParentChange
	dependency  *taskDependencyChange
	timeline    *taskTimelineChange
	taskFieldChanges
}

type taskListRow struct {
	taskCard
	Sequence int64 `json:"-"`
}

type taskStatus struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Start     bool   `json:"start"`
	Completed bool   `json:"completed"`
}

const taskWatching = `(w.account_id IS NOT NULL OR EXISTS (SELECT 1 FROM phara_task_field_watchers fw WHERE fw.task_id=t.id AND fw.account_id=$3))`

const taskCardColumns = `SELECT t.id, p.code || '-' || t.number, t.title, t.status_id, st.name, st.is_completed,
	t.version, t.assignee_id, a.email, t.archived, t.kind, t.parent_id,
	COALESCE(t.assignee_id=$3,false), t.author_id=$3, ` + taskWatching + `, w.account_id IS NOT NULL,
	to_char(due.due_date,'YYYY-MM-DD'), COALESCE(NOT t.archived AND NOT st.is_completed
		AND due.due_date < (statement_timestamp() AT TIME ZONE sp.time_zone)::date,false), phara_space_person_json(t.space_id,t.assignee_id)`
const taskCardTables = `
	FROM phara_tasks t
	JOIN phara_task_spaces p ON p.space_id=t.space_id
	JOIN phara_spaces sp ON sp.id=t.space_id
	JOIN phara_task_statuses st ON st.space_id=t.space_id AND st.id=t.status_id
	LEFT JOIN phara_accounts a ON a.id=t.assignee_id
	LEFT JOIN phara_task_watchers w ON w.task_id=t.id AND w.account_id=$3
	LEFT JOIN phara_task_deadlines due ON due.task_id=t.id`

func (s *Service) registerTasks(mux *http.ServeMux) {
	s.registerTaskCopies(mux)
	s.registerSpaceLinks(mux)
	s.registerTaskTimeline(mux)
	mux.HandleFunc("GET /api/spaces/{space}/task-board-fields", s.taskBoardSettings)
	mux.HandleFunc("PUT /api/spaces/{space}/task-board-fields", s.sameOrigin(s.taskBoardSettings))
	mux.HandleFunc("GET /api/tasks/search", s.findTasks)
	mux.HandleFunc("GET /api/spaces/{space}/rich-task-targets", s.libraryRoute(s.richTaskTargets))
	mux.HandleFunc("GET /api/task-notifications", s.listTaskNotifications)
	mux.HandleFunc("PUT /api/task-notifications/{notification}/read", s.sameOrigin(s.markTaskNotificationRead))
	mux.HandleFunc("PUT /api/task-notifications/read-all", s.sameOrigin(s.markAllTaskNotificationsRead))
	mux.HandleFunc("GET /api/spaces/{space}/tasks", s.listTasks)
	s.registerTaskBulk(mux)
	mux.HandleFunc("POST /api/spaces/{space}/task-date-fields", s.sameOrigin(s.saveTaskField))
	mux.HandleFunc("PUT /api/spaces/{space}/task-date-fields/{field}", s.sameOrigin(s.saveTaskField))
	mux.HandleFunc("POST /api/spaces/{space}/task-fields", s.sameOrigin(s.saveTaskField))
	mux.HandleFunc("PUT /api/spaces/{space}/task-fields/{field}", s.sameOrigin(s.saveTaskField))
	mux.HandleFunc("PUT /api/spaces/{space}/tasks/settings", s.sameOrigin(s.configureTaskSpace))
	mux.HandleFunc("GET /api/spaces/{space}/tasks/transitions", s.taskWorkflow)
	mux.HandleFunc("PUT /api/spaces/{space}/tasks/transitions", s.sameOrigin(s.taskWorkflow))
	mux.HandleFunc("POST /api/spaces/{space}/tasks/transitions/archive", s.sameOrigin(s.archiveTaskStatus))
	mux.HandleFunc("POST /api/spaces/{space}/tasks", s.sameOrigin(s.libraryRoute(s.createTask)))
	mux.HandleFunc("GET /api/spaces/{space}/tasks/parents", s.libraryRoute(s.listTaskParents))
	mux.HandleFunc("GET /api/spaces/{space}/tasks/dependency-targets", s.libraryRoute(s.listTaskDependencyTargets))
	mux.HandleFunc("GET /api/spaces/{space}/task-views", s.taskViews)
	mux.HandleFunc("POST /api/spaces/{space}/task-views", s.sameOrigin(s.taskViews))
	mux.HandleFunc("PUT /api/spaces/{space}/task-views/{view}", s.sameOrigin(s.taskViews))
	mux.HandleFunc("DELETE /api/spaces/{space}/task-views/{view}", s.sameOrigin(s.taskViews))
	mux.HandleFunc("PUT /api/spaces/{space}/task-views/current", s.sameOrigin(s.taskViews))
	mux.HandleFunc("PUT /api/spaces/{space}/task-views/default", s.sameOrigin(s.taskViews))
	mux.HandleFunc("GET /api/spaces/{space}/tasks/{task}", s.libraryRoute(s.readTask))
	mux.HandleFunc("PUT /api/spaces/{space}/tasks/{task}", s.sameOrigin(s.libraryRoute(s.editTask)))
	mux.HandleFunc("PUT /api/spaces/{space}/tasks/{task}/dependencies", s.sameOrigin(s.libraryRoute(s.editTaskDependency)))
	mux.HandleFunc("PUT /api/spaces/{space}/tasks/{task}/watch", s.sameOrigin(s.libraryRoute(s.watchTask)))
	mux.HandleFunc("PUT /api/spaces/{space}/tasks/{task}/notifications", s.sameOrigin(s.libraryRoute(s.setTaskNotificationPreference)))
	mux.HandleFunc("GET /api/spaces/{space}/tasks/{task}/comments", s.taskComments)
	mux.HandleFunc("GET /api/spaces/{space}/tasks/{task}/comments/mention-targets", s.libraryRoute(s.listTaskMentionRecipients))
	mux.HandleFunc("POST /api/spaces/{space}/tasks/{task}/comments", s.sameOrigin(s.taskComments))
	mux.HandleFunc("PUT /api/spaces/{space}/tasks/{task}/comments/{comment}", s.sameOrigin(s.taskComments))
	mux.HandleFunc("DELETE /api/spaces/{space}/tasks/{task}/comments/{comment}", s.sameOrigin(s.taskComments))
	mux.HandleFunc("POST /api/spaces/{space}/tasks/{task}/comments/{comment}/hide", s.sameOrigin(s.taskComments))
}

type taskListFilter struct {
	completed, archived *bool
	unassigned          bool
	mine                string
	term                taskSearchTerms
	fields              []taskFieldFilter
}

func parseTaskListFilter(query url.Values) (taskListFilter, error) {
	var filter taskListFilter
	switch completion := query.Get("completion"); completion {
	case "":
	case "open", "completed":
		value := completion == "completed"
		filter.completed = &value
	default:
		return filter, taskInputError("task-completion")
	}
	switch query.Get("assignee") {
	case "unassigned":
		filter.unassigned = true
	case "":
	default:
		return filter, taskInputError("task-assignee-filter")
	}
	filter.mine = query.Get("mine")
	if !validTaskMineFilter(filter.mine) {
		return filter, taskInputError("task-personal-filter")
	}
	switch archive := query.Get("archive"); archive {
	case "", "active", "archived":
		value := archive == "archived"
		filter.archived = &value
	case "all":
	default:
		return filter, taskInputError("task-archive-filter")
	}
	var valid bool
	filter.term, valid = parseTaskSearch(query.Get("q"), false)
	if !valid {
		return filter, taskInputError("task-search")
	}
	if raw := query.Get("fieldFilters"); raw != "" {
		if len(raw) > 4000 || json.Unmarshal([]byte(raw), &filter.fields) != nil || !validTaskFieldFilters(filter.fields) {
			return filter, taskInputError("task-field-filter")
		}
	}
	return filter, nil
}

func (filter taskListFilter) args(spaceID, accountID int64, before *int64, limit *int) []any {
	fields := filter.fields
	if fields == nil {
		fields = []taskFieldFilter{}
	}
	return []any{spaceID, before, accountID, filter.completed, filter.unassigned, filter.archived,
		filter.mine, limit, filter.term.code, filter.term.number, filter.term.pattern, fields}
}

var taskListSelection = `
	WHERE t.space_id=$1 AND ($2::bigint IS NULL OR t.number<$2) AND ($6::boolean IS NULL OR t.archived=$6)
	AND ($4::boolean IS NULL OR st.is_completed=$4) AND (NOT $5 OR t.assignee_id IS NULL)
	AND CASE $7::text
		WHEN 'assigned' THEN t.assignee_id=$3
		WHEN 'created' THEN t.author_id=$3
		WHEN 'watching' THEN ` + taskWatching + `
		ELSE true
	END
	AND ` + taskSearchCondition("$9", "$10", "$11") + `
	AND ` + taskFieldFilterSQL + `
	ORDER BY t.number DESC LIMIT $8`

func (s *Service) listTasks(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	spaceID, err := positiveID(r.PathValue("space"))
	if err != nil {
		taskError(w, err)
		return
	}
	var before *int64
	if value := r.URL.Query().Get("before"); value != "" {
		sequence, err := positiveID(value)
		if err != nil {
			invalidLibraryInput(w, "task-list-cursor")
			return
		}
		before = &sequence
	}
	filter, err := parseTaskListFilter(r.URL.Query())
	if err != nil {
		taskError(w, err)
		return
	}
	result := struct {
		Code                string                   `json:"code"`
		Locked              bool                     `json:"locked"`
		CanManage           bool                     `json:"canManage"`
		Role                string                   `json:"role"`
		Tasks               []taskListRow            `json:"tasks"`
		Next                *int64                   `json:"next"`
		Workflow            *taskWorkflowRules       `json:"workflow"`
		DateFields          []taskField              `json:"dateFields"`
		TextFields          []taskField              `json:"textFields"`
		NumberFields        []taskField              `json:"numberFields"`
		CheckboxFields      []taskField              `json:"checkboxFields"`
		ListFields          []taskField              `json:"listFields"`
		EmployeeFields      []taskField              `json:"employeeFields"`
		EmployeeOptions     []taskChoiceOption       `json:"employeeOptions"`
		FieldFilterProblems []taskFieldFilterProblem `json:"fieldFilterProblems,omitempty"`
		Board               *taskBoardData           `json:"board,omitempty"`
	}{Tasks: []taskListRow{}, DateFields: []taskField{}, TextFields: []taskField{}, NumberFields: []taskField{}, CheckboxFields: []taskField{}, ListFields: []taskField{}, EmployeeFields: []taskField{}, EmployeeOptions: []taskChoiceOption{}}
	ctx := r.Context()
	err = pgx.BeginTxFunc(ctx, s.db, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		var ownerID int64
		err := tx.QueryRow(ctx, `SELECT p.owner_id, COALESCE(a.role,''), COALESCE(t.code,''), COALESCE(t.last_number>0,false)
			FROM phara_spaces p
			LEFT JOIN phara_space_member_access a ON a.space_id=p.id AND a.account_id=$2
			LEFT JOIN phara_task_spaces t ON t.space_id=p.id
			WHERE p.id=$1`, spaceID, account.ID).Scan(&ownerID, &result.Role, &result.Code, &result.Locked)
		if err != nil {
			return err
		}
		result.CanManage = canManageTasks(account, ownerID)
		if result.CanManage || result.Role != "" {
			fields, err := listTaskFields(ctx, tx, spaceID, result.CanManage)
			if err != nil {
				return err
			}
			for _, field := range fields {
				switch field.Type {
				case "date":
					result.DateFields = append(result.DateFields, field)
				case "text":
					result.TextFields = append(result.TextFields, field)
				case "number":
					result.NumberFields = append(result.NumberFields, field)
				case "checkbox":
					result.CheckboxFields = append(result.CheckboxFields, field)
				case "list":
					result.ListFields = append(result.ListFields, field)
				case "employee":
					result.EmployeeFields = append(result.EmployeeFields, field)
				}
			}
		}
		if r.URL.Query().Get("board") == "1" && (result.Role != "" || result.CanManage) {
			fields := append(append(append(append(append(append([]taskField{}, result.DateFields...), result.TextFields...), result.NumberFields...), result.CheckboxFields...), result.ListFields...), result.EmployeeFields...)
			settings, err := loadBoardSettings(ctx, tx, spaceID, fields)
			if err != nil {
				return err
			}
			result.Board = &taskBoardData{taskBoardSettings: settings, Assignees: []taskAssignee{}, Cards: []taskBoardCard{}}
			if result.Role == "editor" {
				result.Board.Assignees, err = listTaskAssignees(ctx, tx, spaceID)
				if err != nil {
					return err
				}
			}
		}
		if result.Role == "editor" && len(result.EmployeeFields) != 0 {
			editors, err := listTaskAssignees(ctx, tx, spaceID)
			if err != nil {
				return err
			}
			for _, editor := range editors {
				result.EmployeeOptions = append(result.EmployeeOptions, taskChoiceOption{ID: editor.ID, Name: editor.Email, Person: editor.Person})
			}
		} else if result.Role == "reader" && len(result.EmployeeFields) != 0 {
			result.EmployeeOptions, err = listTaskEmployeeFilterOptions(ctx, tx, spaceID)
			if err != nil {
				return err
			}
		}
		if result.Role != "" || result.CanManage {
			result.FieldFilterProblems, err = checkTaskFieldFilters(ctx, tx, spaceID, filter.fields)
			if err != nil {
				return err
			}
		}
		if result.Role == "" {
			if !result.CanManage {
				return pgx.ErrNoRows
			}
			return nil
		}
		if result.Code == "" {
			return nil
		}
		rules, err := loadTaskWorkflowRules(ctx, tx, spaceID)
		if err != nil {
			return err
		}
		result.Workflow = &rules
		if len(result.FieldFilterProblems) != 0 {
			return nil
		}
		const pageSize = 50
		limit := pageSize + 1
		rows, err := tx.Query(ctx, taskCardColumns+", t.number"+taskCardTables+taskListSelection,
			filter.args(spaceID, account.ID, before, &limit)...)
		if err != nil {
			return err
		}
		result.Tasks, err = pgx.CollectRows(rows, pgx.RowToStructByPos[taskListRow])
		if len(result.Tasks) > pageSize {
			next := result.Tasks[pageSize-1].Sequence
			result.Next = &next
			result.Tasks = result.Tasks[:pageSize]
		}
		if err == nil && result.Board != nil {
			ids := make([]int64, 0, len(result.Tasks))
			for _, card := range result.Tasks {
				ids = append(ids, card.ID)
			}
			result.Board.Cards, err = loadBoardCards(ctx, tx, spaceID, account.ID, ids, result.Board.taskBoardSettings)
		}
		return err
	})
	if err != nil {
		taskError(w, err)
		return
	}
	respondAuthorizedTaskPage(w, r, account.ID, spaceID, result.Role, result)
}

func (s *Service) configureTaskSpace(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	spaceID, err := positiveID(r.PathValue("space"))
	if err != nil {
		taskError(w, err)
		return
	}
	var input struct{ Code string }
	if !readRequest(w, r, &input) {
		return
	}
	code := strings.ToUpper(strings.TrimSpace(input.Code))
	if !taskSpaceCodePattern.MatchString(code) {
		invalidLibraryInput(w, "task-space-code")
		return
	}
	ctx := r.Context()
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := taskSettingsAccess(ctx, tx, account, spaceID, true); err != nil {
			return err
		}
		result, err := tx.Exec(ctx, `INSERT INTO phara_task_spaces (space_id, code) VALUES ($1,$2)
			ON CONFLICT (space_id) DO UPDATE SET code=EXCLUDED.code
			WHERE phara_task_spaces.last_number=0 OR phara_task_spaces.code=EXCLUDED.code`, spaceID, code)
		if err != nil {
			return err
		}
		if result.RowsAffected() == 0 {
			return errTaskCodeLocked
		}
		_, err = tx.Exec(ctx, `INSERT INTO phara_task_statuses (space_id, name, position, is_start, is_completed)
			SELECT $1, name, position, is_start, is_completed FROM (VALUES
				('К выполнению',1,true,false), ('В работе',2,false,false),
				('На проверке',3,false,false), ('Готово',4,false,true)
			) AS defaults(name, position, is_start, is_completed)
			WHERE NOT EXISTS (SELECT 1 FROM phara_task_statuses WHERE space_id=$1)`, spaceID)
		return err
	})
	if err != nil {
		taskError(w, err)
		return
	}
	respond(w, http.StatusOK, map[string]string{"code": code})
}

const taskMutationJSONLimit = 256 << 10

type taskCreateInput struct {
	DescriptionMentions   []taskDescriptionAnchor `json:"descriptionMentions,omitempty"`
	DescriptionBody       json.RawMessage         `json:"descriptionBody,omitempty"`
	copyDescriptionSource []taskDescriptionAnchor
	copyingDescription    bool
	Title                 string
	Description           string
	Kind                  string
	ParentID              int64
	DateValues            []taskFieldInput
	TextValues            []taskFieldInput
	NumberValues          []taskFieldInput  `json:",omitempty"`
	CheckboxValues        []taskFieldInput  `json:",omitempty"`
	ListValues            []taskChoiceInput `json:",omitempty"`
	EmployeeValues        []taskChoiceInput `json:",omitempty"`
	AssigneeID            int64             `json:",omitempty"`
	TimelineStart         *string           `json:",omitempty"`
	TimelineEnd           *string           `json:",omitempty"`
}

func (s *Service) createTask(w http.ResponseWriter, r *http.Request, accountID, spaceID int64) {
	var input taskCreateInput
	if !readJSON(w, r, &input, taskMutationJSONLimit) {
		return
	}
	ctx := r.Context()
	alertBroker := s.workspaceAlertReviewBroker
	ctx, alertSources := collectWorkspaceAlertSourcesReview(ctx, alertBroker != nil)
	var card taskCard
	err := s.withLibraryRole(ctx, accountID, spaceID, true, func(tx pgx.Tx, _ string) error {
		var err error
		card, err = s.createTaskRecord(ctx, tx, accountID, spaceID, input)
		return err
	})
	publishWorkspaceAlertSourcesToBrokerReview(err, alertSources, alertBroker)
	if err != nil {
		taskError(w, err)
		return
	}
	respond(w, http.StatusCreated, card)
}

func (s *Service) createTaskRecord(ctx context.Context, tx pgx.Tx, accountID, spaceID int64, input taskCreateInput) (taskCard, error) {
	var card taskCard
	title := strings.TrimSpace(input.Title)
	if !validGroupName(title) {
		return card, taskInputError("task-title")
	}
	if !validTimelineDate(input.TimelineStart) || !validTimelineDate(input.TimelineEnd) {
		return card, taskInputError("task-timeline-range")
	}
	input.Description = strings.TrimSpace(input.Description)
	if !validTaskText(input.Description) {
		return card, taskInputError("task-description")
	}
	var richBody json.RawMessage
	if input.DescriptionBody != nil {
		var err error
		richBody, err = normalizeCompactText(ctx, tx, accountID, input.DescriptionBody, nil, input.Description, input.DescriptionMentions, input.copyingDescription)
		if err != nil {
			return card, err
		}
	}
	mentions, err := validateDescriptionAnchors(ctx, tx, spaceID, input.Description, input.DescriptionMentions, input.copyDescriptionSource, input.copyingDescription)
	if err != nil {
		return card, err
	}
	if richBody != nil && input.copyingDescription && !slices.Equal(mentions, input.DescriptionMentions) {
		richBody = flattenCompactPeople(richBody, mentions)
	}
	if input.Kind == "" {
		input.Kind = taskKindTask
	}
	if !validTaskKind(input.Kind) {
		return card, taskInputError("task-kind")
	}
	parent, err := requireTaskParent(ctx, tx, spaceID, input.Kind, input.ParentID)
	if err != nil {
		return card, err
	}
	if input.AssigneeID != 0 {
		if err := requireTaskAssignee(ctx, tx, spaceID, input.AssigneeID); err != nil {
			return card, err
		}
	}
	var number int64
	err = tx.QueryRow(ctx, `UPDATE phara_task_spaces SET last_number=last_number+1
			WHERE space_id=$1 RETURNING last_number`, spaceID).Scan(&number)
	if errors.Is(err, pgx.ErrNoRows) {
		return card, errTaskNotConfigured
	}
	if err != nil {
		return card, err
	}
	var id int64
	err = tx.QueryRow(ctx, `INSERT INTO phara_tasks (space_id, number, status_id, title, kind, parent_id, author_id, description,description_body)
			SELECT space_id, $2, id, $3, $4, NULLIF($5::bigint,0), $6, $7, $8 FROM phara_task_statuses WHERE space_id=$1 AND is_start
			RETURNING id`, spaceID, number, title, input.Kind, input.ParentID, accountID, input.Description, richBody).Scan(&id)
	if err != nil {
		return card, err
	}
	if input.AssigneeID != 0 {
		if _, err := tx.Exec(ctx, `UPDATE phara_tasks SET assignee_id=$2 WHERE id=$1`, id, input.AssigneeID); err != nil {
			return card, err
		}
	}
	changes, err := saveTaskFieldValues(ctx, tx, spaceID, id, input.Kind, input.DateValues, input.TextValues, input.NumberValues, input.CheckboxValues, input.ListValues, input.EmployeeValues, false)
	if err != nil {
		return card, err
	}
	card, err = loadTaskCard(ctx, tx, spaceID, id, accountID)
	if err != nil {
		return card, err
	}
	change := taskVersionChange{taskFieldChanges: changes}
	if input.TimelineStart != nil || input.TimelineEnd != nil {
		var hasDeadline bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM phara_task_fields WHERE space_id=$1 AND kind=$2 AND value_type='date' AND deadline AND NOT(hidden OR archived))`, spaceID, input.Kind).Scan(&hasDeadline); err != nil {
			return card, err
		}
		end := input.TimelineEnd
		if hasDeadline {
			if end != nil && !sameTimelineDate(end, card.DueDate) {
				return card, taskInputError("task-timeline-range")
			}
			end = card.DueDate
		}
		if input.TimelineStart != nil && (end == nil || *input.TimelineStart > *end) {
			return card, taskInputError("task-timeline-range")
		}
		var fallbackEnd *string
		if !hasDeadline {
			fallbackEnd = end
		}
		if _, err := tx.Exec(ctx, `UPDATE phara_tasks SET timeline_start=$3::text::date,timeline_end=$4::text::date WHERE id=$1 AND space_id=$2`, id, spaceID, input.TimelineStart, fallbackEnd); err != nil {
			return card, err
		}
		change.timeline = &taskTimelineChange{To: timelineRange{Start: input.TimelineStart, End: end}}
		card, err = loadTaskCard(ctx, tx, spaceID, id, accountID)
		if err != nil {
			return card, err
		}
	}
	if input.Description != "" {
		change.description = &taskDescriptionChange{To: input.Description, ToMentions: mentions, ToBody: richBody}
	}
	if parent != nil {
		change.parent = &taskParentChange{To: parent}
	}
	return card, s.recordTaskVersion(ctx, tx, card, accountID, change)
}

type taskDetail struct {
	taskDetailCard
	DescriptionMentions []taskDescriptionAnchor  `json:"descriptionMentions"`
	DescriptionPeople   map[int64]PersonRef      `json:"descriptionPeople,omitempty"`
	DescriptionBody     json.RawMessage          `json:"descriptionBody,omitempty"`
	DescriptionTasks    map[int64]richTaskTarget `json:"descriptionTasks,omitempty"`
	Statuses            []taskStatus             `json:"statuses"`
	History             []taskVersion            `json:"history"`
	Assignees           []taskAssignee           `json:"assignees"`
	Attachments         []taskAttachment         `json:"attachments"`
	AttachmentMaxBytes  int64                    `json:"attachmentMaxBytes,omitempty"`
}

func (s *Service) readTask(w http.ResponseWriter, r *http.Request, accountID, spaceID int64) {
	id, err := positiveID(r.PathValue("task"))
	if err != nil {
		taskError(w, err)
		return
	}
	var result taskDetail
	ctx := r.Context()
	var admittedRole string
	err = s.withLibraryRole(ctx, accountID, spaceID, false, func(tx pgx.Tx, role string) error {
		admittedRole = role
		result, err = loadTaskDetail(ctx, tx, accountID, spaceID, id, role)
		result.AttachmentMaxBytes = s.taskAttachmentLimit
		return err
	})
	if err != nil {
		taskError(w, err)
		return
	}
	// The complete current role- and actor-specific task representation must
	// succeed before any conditional reuse. No shortcut on task version alone.
	respondAuthorizedTaskDetail(w, r, accountID, spaceID, id, admittedRole, result)
}

func loadTaskDetail(ctx context.Context, tx pgx.Tx, accountID, spaceID, id int64, role string) (taskDetail, error) {
	result := taskDetail{Assignees: []taskAssignee{}}
	current, err := tx.Query(ctx, taskCardColumns+`, t.description`+taskDocumentsColumn+taskHierarchyColumns+taskDependenciesColumns+`,
			EXISTS (SELECT 1 FROM phara_task_notification_mutes m WHERE m.task_id=t.id AND m.account_id=$3)`+
		taskFieldValuesColumn("date")+taskFieldValuesColumn("text")+taskFieldValuesColumn("number")+taskFieldValuesColumn("checkbox")+taskChoiceValuesColumn("list")+taskChoiceValuesColumn("employee")+taskCardTables+`
			WHERE t.id=$1 AND t.space_id=$2`, id, spaceID, accountID)
	if err != nil {
		return result, err
	}
	card, err := pgx.CollectExactlyOneRow(current, pgx.RowToStructByPos[taskDetailCard])
	if err != nil {
		return result, err
	}
	result.taskDetailCard = card
	if err := tx.QueryRow(ctx, `SELECT description_body FROM phara_tasks WHERE id=$1`, id).Scan(&result.DescriptionBody); err != nil {
		return result, err
	}
	result.Attachments, err = listTaskAttachments(ctx, tx, id)
	if err != nil {
		return result, err
	}
	statuses, err := tx.Query(ctx, taskStatusOptions+`
			AND (st.id=$2 OR NOT p.restrict_transitions OR EXISTS (
				SELECT 1 FROM phara_task_transitions tr
				WHERE tr.space_id=$1 AND tr.from_status_id=$2 AND tr.to_status_id=st.id
			)) ORDER BY st.position`, spaceID, card.StatusID)
	if err != nil {
		return result, err
	}
	result.Statuses, err = pgx.CollectRows(statuses, pgx.RowToStructByPos[taskStatus])
	if err != nil {
		return result, err
	}
	if role == "editor" {
		result.Assignees, err = listTaskAssignees(ctx, tx, spaceID)
		if err != nil {
			return result, err
		}
	}
	rows, err := tx.Query(ctx, `SELECT v.version, v.title, v.status_id, v.status, a.email, phara_space_person_json($4,v.author_id), v.agent_job_id IS NOT NULL, v.created_at,
			v.assignee_email, v.document_change, v.archive_change, v.parent_change, v.dependency_change, v.date_changes, v.text_changes, v.number_changes, v.checkbox_changes, v.list_changes, v.employee_changes, `+taskCopyHistoryColumn+`, v.attachment_change, v.description_change, v.timeline_change
			FROM phara_task_versions v JOIN phara_accounts a ON a.id=v.author_id`+taskCopyHistoryJoins+`
			WHERE v.task_id=$1 AND v.version<=$2 ORDER BY v.version DESC`, id, card.Version, accountID, spaceID)
	if err != nil {
		return result, err
	}
	result.History, err = pgx.CollectRows(rows, pgx.RowToStructByPos[taskVersion])
	if err != nil {
		return result, err
	}
	result.DescriptionMentions, err = loadDescriptionAnchors(ctx, tx, id)
	if err != nil {
		return result, err
	}
	groups := [][]taskDescriptionAnchor{result.DescriptionMentions}
	richBodies := []json.RawMessage{result.DescriptionBody}
	for _, version := range result.History {
		if version.DescriptionChange != nil {
			groups = append(groups, version.DescriptionChange.FromMentions, version.DescriptionChange.ToMentions)
			richBodies = append(richBodies, version.DescriptionChange.FromBody, version.DescriptionChange.ToBody)
		}
	}
	result.DescriptionPeople, err = descriptionPeople(ctx, tx, spaceID, groups...)
	if err != nil {
		return result, err
	}
	result.DescriptionTasks, err = compactTaskTargets(ctx, tx, accountID, richBodies...)
	return result, err
}

type taskUpdateInput struct {
	DescriptionMentions []taskDescriptionAnchor `json:"descriptionMentions,omitempty"`
	DescriptionBody     json.RawMessage         `json:"descriptionBody,omitempty"`
	Title               *string
	Description         *string
	StatusID            *int64
	AssigneeID          *int64
	DocumentLink        *taskDocumentEdit
	ParentID            *int64
	Archived            *bool
	Version             int64
	DateValues          []taskFieldInput
	TextValues          []taskFieldInput
	NumberValues        []taskFieldInput  `json:",omitempty"`
	CheckboxValues      []taskFieldInput  `json:",omitempty"`
	ListValues          []taskChoiceInput `json:",omitempty"`
	EmployeeValues      []taskChoiceInput `json:",omitempty"`
	expectedParentID    int64
	preview             bool
}

func (s *Service) editTask(w http.ResponseWriter, r *http.Request, accountID, spaceID int64) {
	id, err := positiveID(r.PathValue("task"))
	if err != nil {
		taskError(w, err)
		return
	}
	var input taskUpdateInput
	if !readJSON(w, r, &input, taskMutationJSONLimit) {
		return
	}
	ctx := r.Context()
	alertBroker := s.workspaceAlertReviewBroker
	ctx, alertSources := collectWorkspaceAlertSourcesReview(ctx, alertBroker != nil)
	var card taskCard
	err = s.withLibraryRole(ctx, accountID, spaceID, true, func(tx pgx.Tx, _ string) error {
		var err error
		card, err = s.updateTaskRecord(ctx, tx, accountID, spaceID, id, input)
		return err
	})
	publishWorkspaceAlertSourcesToBrokerReview(err, alertSources, alertBroker)
	if err != nil {
		taskError(w, err)
		return
	}
	respond(w, http.StatusOK, card)
}

func (s *Service) updateTaskRecord(ctx context.Context, tx pgx.Tx, accountID, spaceID, id int64, input taskUpdateInput) (taskCard, error) {
	var card taskCard
	editFields := input.Title != nil || input.StatusID != nil || input.AssigneeID != nil
	editContent := editFields || input.Description != nil || input.DocumentLink != nil || input.ParentID != nil ||
		len(input.DateValues)+len(input.TextValues)+len(input.NumberValues)+len(input.CheckboxValues)+len(input.ListValues)+len(input.EmployeeValues) > 0
	editArchive := input.Archived != nil
	if input.Version < 1 || editArchive == editContent || ((input.DescriptionMentions != nil || input.DescriptionBody != nil) && input.Description == nil) {
		return card, taskInputError("task-update")
	}
	if input.DocumentLink != nil && (input.DocumentLink.DocumentID < 1 || input.DocumentLink.Linked == nil) {
		return card, taskInputError("task-document")
	}
	if input.Title != nil {
		*input.Title = strings.TrimSpace(*input.Title)
		if !validGroupName(*input.Title) {
			return card, taskInputError("task-update")
		}
	}
	if input.Description != nil {
		*input.Description = strings.TrimSpace(*input.Description)
		if !validTaskText(*input.Description) {
			return card, taskInputError("task-description")
		}
	}
	var currentVersion, currentStatusID int64
	var currentArchived bool
	var kind, description string
	var priorBody json.RawMessage
	var parentID *int64
	lock := " FOR UPDATE"
	if input.preview {
		lock = ""
	}
	if err := tx.QueryRow(ctx, `SELECT version, status_id, archived, kind, parent_id, description,description_body FROM phara_tasks
			WHERE id=$1 AND space_id=$2`+lock, id, spaceID).
		Scan(&currentVersion, &currentStatusID, &currentArchived, &kind, &parentID, &description, &priorBody); err != nil {
		return card, err
	}
	if currentVersion != input.Version {
		return card, errTaskConflict
	}
	if currentArchived && editContent {
		return card, errTaskArchived
	}
	if input.StatusID != nil && *input.StatusID != currentStatusID {
		if err := requireTaskTransition(ctx, tx, spaceID, currentStatusID, *input.StatusID); err != nil {
			return card, err
		}
	}
	if input.AssigneeID != nil && *input.AssigneeID != 0 {
		if err := requireTaskAssignee(ctx, tx, spaceID, *input.AssigneeID); err != nil {
			return card, err
		}
	}
	change := taskVersionChange{}
	if input.Description != nil {
		prior, err := loadDescriptionAnchors(ctx, tx, id)
		if err != nil {
			return card, err
		}
		if input.DescriptionMentions == nil && *input.Description != description && len(prior) > 0 {
			return card, errTaskDescriptionUpgrade
		}
		next := prior
		if input.DescriptionMentions != nil {
			next, err = validateDescriptionAnchors(ctx, tx, spaceID, *input.Description, input.DescriptionMentions, prior, false)
			if err != nil {
				return card, err
			}
		}
		nextBody := priorBody
		if input.DescriptionBody != nil {
			nextBody, err = normalizeCompactText(ctx, tx, accountID, input.DescriptionBody, priorBody, *input.Description, next, false)
			if err != nil {
				return card, err
			}
		} else if priorBody != nil && (*input.Description != description || !slices.Equal(prior, next)) {
			return card, errTaskDescriptionUpgrade
		}
		if *input.Description != description || !slices.Equal(prior, next) || !equalCompactBody(priorBody, nextBody) {
			change.description = &taskDescriptionChange{From: description, To: *input.Description, FromMentions: prior, ToMentions: next, FromBody: priorBody, ToBody: nextBody}
		}
	}
	var err error
	if editContent {
		change.taskFieldChanges, err = saveTaskFieldValues(ctx, tx, spaceID, id, kind, input.DateValues, input.TextValues, input.NumberValues, input.CheckboxValues, input.ListValues, input.EmployeeValues, input.preview)
		if err != nil {
			return card, err
		}
	}
	if err := validateTimelineDateChanges(ctx, tx, spaceID, id, kind, change.dates); err != nil {
		return card, err
	}
	if input.expectedParentID != 0 && (parentID == nil || *parentID != input.expectedParentID) {
		return card, errTaskParent
	}
	if input.ParentID != nil {
		change.parent, err = changeTaskParent(ctx, tx, spaceID, kind, parentID, *input.ParentID)
		if err != nil {
			return card, err
		}
	}
	if input.DocumentLink != nil {
		change.document, err = changeTaskDocument(ctx, tx, spaceID, id, *input.DocumentLink)
		if err != nil {
			return card, err
		}
	}
	if editArchive && *input.Archived != currentArchived {
		change.archive = input.Archived
	}
	changed := editFields || change.description != nil || change.document != nil || change.archive != nil || change.parent != nil ||
		len(change.dates)+len(change.text)+len(change.numbers)+len(change.checkboxes)+len(change.lists)+len(change.employees) > 0
	if input.preview {
		card.Version = currentVersion
		if changed {
			card.Version++
		}
		return card, nil
	}
	if changed {
		if change.description != nil {
			if _, err := tx.Exec(ctx, `UPDATE phara_tasks SET description_body=$2 WHERE id=$1`, id, change.description.ToBody); err != nil {
				return card, err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE phara_tasks t
				SET title=COALESCE($3,t.title), description=COALESCE($8,t.description), status_id=COALESCE($4,t.status_id), version=t.version+1,
					assignee_id=CASE WHEN $5::bigint IS NULL THEN t.assignee_id ELSE NULLIF($5,0) END,
					archived=COALESCE($6,t.archived),
					parent_id=CASE WHEN $7::bigint IS NULL THEN t.parent_id ELSE NULLIF($7,0) END
				WHERE t.id=$1 AND t.space_id=$2`,
			id, spaceID, input.Title, input.StatusID, input.AssigneeID, change.archive, input.ParentID, input.Description); err != nil {
			return card, err
		}
	}
	card, err = loadTaskCard(ctx, tx, spaceID, id, accountID)
	if err != nil || !changed {
		return card, err
	}
	return card, s.recordTaskVersion(ctx, tx, card, accountID, change)
}

func loadTaskCard(ctx context.Context, tx pgx.Tx, spaceID, id, accountID int64) (taskCard, error) {
	var card taskCard
	err := tx.QueryRow(ctx, taskCardColumns+taskCardTables+`
		WHERE t.id=$1 AND t.space_id=$2`, id, spaceID, accountID).
		Scan(&card.ID, &card.Number, &card.Title, &card.StatusID, &card.Status, &card.Completed,
			&card.Version, &card.AssigneeID, &card.AssigneeEmail, &card.Archived, &card.Kind, &card.ParentID,
			&card.AssignedToMe, &card.CreatedByMe, &card.Watching, &card.WatchingManually, &card.DueDate, &card.Overdue, &card.AssigneePerson)
	return card, err
}

func (s *Service) recordTaskVersion(ctx context.Context, tx pgx.Tx, card taskCard, authorID int64, change taskVersionChange) error {
	_, err := tx.Exec(ctx, `INSERT INTO phara_task_versions
		(task_id, version, title, status_id, status, author_id, created_at, assignee_email, document_change, archive_change, parent_change, dependency_change, date_changes, text_changes, attachment_change, description_change, number_changes, checkbox_changes, list_changes, employee_changes, timeline_change)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21)`,
		card.ID, card.Version, card.Title, card.StatusID, card.Status, authorID, s.now(), card.AssigneeEmail,
		change.document, change.archive, change.parent, change.dependency, change.dates, change.text, change.attachment, change.description, change.numbers, change.checkboxes, change.lists, change.employees, change.timeline)
	if err != nil {
		return err
	}
	return s.recordDescriptionAnchors(ctx, tx, card, authorID, change.description)
}

func validTaskText(text string) bool {
	return utf8.ValidString(text) && utf8.RuneCountInString(text) <= 10000 && !strings.ContainsRune(text, 0)
}

type taskInputError string

func (e taskInputError) Error() string { return string(e) }

func taskError(w http.ResponseWriter, err error) {
	var dbError *pgconn.PgError
	var fieldError *taskFieldValidationError
	var inputError taskInputError
	switch {
	case errors.As(err, &inputError):
		invalidLibraryInput(w, string(inputError))
	case errors.As(err, &fieldError):
		respond(w, http.StatusBadRequest, map[string]any{"error": fieldError.code, "fieldId": fieldError.id, "fieldName": fieldError.name})
	case errors.Is(err, errTaskCodeLocked):
		respond(w, http.StatusConflict, map[string]string{"error": "task-space-code-locked"})
	case errors.As(err, &dbError) && dbError.ConstraintName == "phara_task_space_code_unique":
		respond(w, http.StatusConflict, map[string]string{"error": "task-space-code-exists"})
	case errors.Is(err, errTaskNotConfigured):
		respond(w, http.StatusConflict, map[string]string{"error": "task-space-not-configured"})
	case errors.Is(err, errTaskRequestKeyConflict):
		respond(w, http.StatusConflict, map[string]string{"error": "task-request-key-conflict"})
	case errors.Is(err, errTaskCopyAttachment):
		respond(w, http.StatusConflict, map[string]string{"error": "task-copy-attachment"})
	case errors.Is(err, errTaskDescriptionUpgrade):
		respond(w, http.StatusConflict, map[string]string{"error": "task-description-mentions-upgrade"})
	case errors.Is(err, errTaskConflict):
		respond(w, http.StatusConflict, map[string]string{"error": "task-version-conflict"})
	case errors.Is(err, errTaskArchived):
		respond(w, http.StatusConflict, map[string]string{"error": "task-archived"})
	case errors.Is(err, errTaskStatus):
		invalidLibraryInput(w, "task-status")
	case errors.Is(err, errTaskAssignee):
		invalidLibraryInput(w, "task-assignee")
	case errors.Is(err, errTaskDocument):
		invalidLibraryInput(w, "task-document")
	case errors.Is(err, errTaskParent):
		invalidLibraryInput(w, "task-parent")
	case errors.Is(err, errTaskDependency):
		invalidLibraryInput(w, "task-dependency")
	case errors.Is(err, errTaskDependencyCycle):
		respond(w, http.StatusConflict, map[string]string{"error": "task-dependency-cycle"})
	case errors.Is(err, errTaskTransitionForbidden):
		respond(w, http.StatusConflict, map[string]string{"error": "task-transition-forbidden"})
	default:
		libraryError(w, err)
	}
}
