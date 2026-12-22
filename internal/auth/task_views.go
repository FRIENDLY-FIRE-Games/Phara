package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

var (
	errTaskViewConflict = errors.New("task view version changed")
	errTaskViewDefault  = errors.New("the default task view must be replaced before deletion")
	errTaskViewMissing  = errors.New("task view is unavailable")
)

type taskViewSettings struct {
	Layout        string            `json:"layout"`
	Completion    string            `json:"completion"`
	Mine          string            `json:"mine"`
	Unassigned    bool              `json:"unassigned"`
	Archived      bool              `json:"archived"`
	HiddenColumns []string          `json:"hiddenColumns"`
	FieldFilters  []taskFieldFilter `json:"fieldFilters,omitempty"`
}

func (s taskViewSettings) valid() bool {
	if s.Layout != "table" && s.Layout != "board" || s.Archived && s.Layout != "table" ||
		s.Completion != "" && s.Completion != "open" && s.Completion != "completed" ||
		!validTaskMineFilter(s.Mine) || s.Mine == "assigned" && s.Unassigned {
		return false
	}
	seen := make(map[string]bool, 2)
	for _, column := range s.HiddenColumns {
		if (column != "status" && column != "assignee") || seen[column] {
			return false
		}
		seen[column] = true
	}
	return validTaskFieldFilters(s.FieldFilters)
}

type taskView struct {
	ID        int64            `json:"id"`
	Name      string           `json:"name"`
	Version   int64            `json:"version"`
	Shared    bool             `json:"shared"`
	IsDefault bool             `json:"-"`
	Settings  taskViewSettings `json:"settings"`
}

type taskViewCatalog struct {
	Views     []taskView `json:"views"`
	Selected  int64      `json:"selectedId"`
	Default   int64      `json:"defaultId"`
	CanManage bool       `json:"canManage"`
	CanRead   bool       `json:"canRead"`
}

func (c taskViewCatalog) find(id int64) (taskView, bool) {
	for _, view := range c.Views {
		if view.ID == id {
			return view, true
		}
	}
	return taskView{}, false
}

type taskViewInput struct {
	ID       *int64
	Name     string
	Version  int64
	Shared   bool
	Settings *taskViewSettings
}

func (s *Service) taskViews(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	spaceID, err := positiveID(r.PathValue("space"))
	if err != nil {
		taskError(w, err)
		return
	}
	var viewID int64
	if path := r.PathValue("view"); path != "" {
		viewID, err = positiveID(path)
		if err != nil {
			taskError(w, err)
			return
		}
	}
	write := r.Method != http.MethodGet && r.Method != http.MethodHead
	selection := write && r.Method == http.MethodPut && viewID == 0
	changeDefault := selection && strings.HasSuffix(r.Pattern, "/default")
	var input taskViewInput
	options := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	if write {
		if !readRequest(w, r, &input) {
			return
		}
		options = pgx.TxOptions{}
		input.Name = strings.TrimSpace(input.Name)
		switch {
		case selection:
			if input.ID == nil || *input.ID < 0 {
				invalidLibraryInput(w, "task-view-settings")
				return
			}
		case r.Method == http.MethodDelete:
			if input.Version < 1 {
				invalidLibraryInput(w, "task-view-settings")
				return
			}
		default:
			if !validGroupName(input.Name) || input.Settings == nil || !input.Settings.valid() ||
				viewID != 0 && input.Version < 1 {
				invalidLibraryInput(w, "task-view-settings")
				return
			}
			if input.Settings.HiddenColumns == nil {
				input.Settings.HiddenColumns = []string{}
			}
		}
	}

	ctx := r.Context()
	var catalog taskViewCatalog
	err = pgx.BeginTxFunc(ctx, s.db, options, func(tx pgx.Tx) error {
		var err error
		catalog, err = loadTaskViewCatalog(ctx, tx, account, spaceID, write)
		if err != nil || !write {
			return err
		}
		switch {
		case selection:
			err = selectTaskView(ctx, tx, spaceID, account.ID, catalog, *input.ID, changeDefault)
		case r.Method == http.MethodPost:
			err = createTaskView(ctx, tx, spaceID, account.ID, catalog, input)
		default:
			err = editTaskView(ctx, tx, spaceID, viewID, catalog, input, r.Method == http.MethodDelete)
		}
		if err != nil {
			return err
		}
		catalog, err = readTaskViewCatalog(ctx, tx, spaceID, account.ID, catalog.CanRead, catalog.CanManage)
		return err
	})
	var dbError *pgconn.PgError
	switch {
	case errors.Is(err, errTaskViewConflict):
		respond(w, http.StatusConflict, map[string]string{"error": "task-view-conflict"})
	case errors.Is(err, errTaskViewDefault):
		respond(w, http.StatusConflict, map[string]string{"error": "task-view-default"})
	case errors.Is(err, errTaskViewMissing):
		respond(w, http.StatusNotFound, map[string]string{"error": "task-view-unavailable"})
	case errors.As(err, &dbError) && dbError.ConstraintName == "phara_task_view_name_unique":
		respond(w, http.StatusConflict, map[string]string{"error": "task-view-name-exists"})
	case err != nil:
		taskError(w, err)
	default:
		respond(w, http.StatusOK, catalog)
	}
}

func loadTaskViewCatalog(ctx context.Context, tx pgx.Tx, account browserSession, spaceID int64, write bool) (taskViewCatalog, error) {
	query := `SELECT p.owner_id, EXISTS (SELECT 1 FROM phara_task_spaces WHERE space_id=p.id)
		FROM phara_spaces p WHERE p.id=$1`
	if write {
		// Serialize view selection, deletion and changes to the space default.
		query += " FOR UPDATE OF p"
	}
	var ownerID int64
	var configured bool
	if err := tx.QueryRow(ctx, query, spaceID).Scan(&ownerID, &configured); err != nil {
		return taskViewCatalog{}, err
	}
	if write {
		if err := lockSpaceTeams(ctx, tx, spaceID); err != nil {
			return taskViewCatalog{}, err
		}
	}
	_, err := libraryRole(ctx, tx, account.ID, spaceID)
	canRead, manage := err == nil, canManageTasks(account, ownerID)
	if err != nil && (!errors.Is(err, pgx.ErrNoRows) || !manage) {
		return taskViewCatalog{}, err
	}
	if !configured {
		return taskViewCatalog{}, errTaskNotConfigured
	}
	return readTaskViewCatalog(ctx, tx, spaceID, account.ID, canRead, manage)
}

func readTaskViewCatalog(ctx context.Context, tx pgx.Tx, spaceID, accountID int64, canRead, canManage bool) (taskViewCatalog, error) {
	catalog := taskViewCatalog{CanRead: canRead, CanManage: canManage}
	rows, err := tx.Query(ctx, `SELECT id, name, version, owner_id IS NULL, is_default, settings
		FROM phara_task_views WHERE space_id=$1 AND (owner_id IS NULL OR (owner_id=$2 AND $3))
		ORDER BY owner_id IS NOT NULL, lower(name), id`, spaceID, accountID, canRead)
	if err != nil {
		return catalog, err
	}
	catalog.Views, err = pgx.CollectRows(rows, pgx.RowToStructByPos[taskView])
	if err != nil {
		return catalog, err
	}
	for _, view := range catalog.Views {
		if view.IsDefault {
			catalog.Default = view.ID
			break
		}
	}
	catalog.Selected = catalog.Default
	var selected *int64
	err = tx.QueryRow(ctx, `SELECT view_id FROM phara_task_view_selections WHERE space_id=$1 AND account_id=$2`,
		spaceID, accountID).Scan(&selected)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return catalog, nil
	case err != nil:
		return catalog, err
	case selected == nil:
		catalog.Selected = 0
	default:
		if _, ok := catalog.find(*selected); ok {
			catalog.Selected = *selected
		}
	}
	return catalog, nil
}

func createTaskView(ctx context.Context, tx pgx.Tx, spaceID, accountID int64, catalog taskViewCatalog, input taskViewInput) error {
	var ownerID *int64
	if input.Shared {
		if !catalog.CanManage {
			return errLibraryReadOnly
		}
	} else {
		if !catalog.CanRead {
			return errLibraryReadOnly
		}
		ownerID = &accountID
	}
	if err := validateTaskViewFieldFilters(ctx, tx, spaceID, input.Settings.FieldFilters); err != nil {
		return err
	}
	var id int64
	if err := tx.QueryRow(ctx, `INSERT INTO phara_task_views (space_id, owner_id, name, settings)
		VALUES ($1,$2,$3,$4) RETURNING id`, spaceID, ownerID, input.Name, input.Settings).Scan(&id); err != nil {
		return err
	}
	return rememberTaskView(ctx, tx, spaceID, accountID, id)
}

func editTaskView(ctx context.Context, tx pgx.Tx, spaceID, id int64, catalog taskViewCatalog, input taskViewInput, remove bool) error {
	view, ok := catalog.find(id)
	if !ok {
		return errTaskViewMissing
	}
	if view.Shared && !catalog.CanManage {
		return errLibraryReadOnly
	}
	if view.Version != input.Version {
		return errTaskViewConflict
	}
	if remove {
		if view.IsDefault {
			return errTaskViewDefault
		}
		_, err := tx.Exec(ctx, `DELETE FROM phara_task_views WHERE space_id=$1 AND id=$2`, spaceID, id)
		return err
	}
	if err := validateTaskViewFieldFilters(ctx, tx, spaceID, input.Settings.FieldFilters); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE phara_task_views SET name=$3, settings=$4, version=version+1
		WHERE space_id=$1 AND id=$2`, spaceID, id, input.Name, input.Settings)
	return err
}

func validateTaskViewFieldFilters(ctx context.Context, tx pgx.Tx, spaceID int64, filters []taskFieldFilter) error {
	problems, err := checkTaskFieldFilters(ctx, tx, spaceID, filters)
	if err != nil {
		return err
	}
	if len(problems) > 0 {
		return taskInputError("task-field-filter-unavailable")
	}
	return nil
}

func selectTaskView(ctx context.Context, tx pgx.Tx, spaceID, accountID int64, catalog taskViewCatalog, id int64, changeDefault bool) error {
	if changeDefault && !catalog.CanManage {
		return errLibraryReadOnly
	}
	if id != 0 {
		view, ok := catalog.find(id)
		if !ok || (changeDefault && !view.Shared) {
			return errTaskViewMissing
		}
	}
	if !changeDefault {
		return rememberTaskView(ctx, tx, spaceID, accountID, id)
	}
	if _, err := tx.Exec(ctx, `UPDATE phara_task_views SET is_default=false WHERE space_id=$1 AND is_default AND id<>$2`,
		spaceID, id); err != nil {
		return err
	}
	if id != 0 {
		_, err := tx.Exec(ctx, `UPDATE phara_task_views SET is_default=true WHERE space_id=$1 AND id=$2`, spaceID, id)
		return err
	}
	return nil
}

func rememberTaskView(ctx context.Context, tx pgx.Tx, spaceID, accountID, id int64) error {
	_, err := tx.Exec(ctx, `INSERT INTO phara_task_view_selections (space_id, account_id, view_id) VALUES ($1,$2,NULLIF($3::bigint,0))
		ON CONFLICT (space_id,account_id) DO UPDATE SET view_id=EXCLUDED.view_id`, spaceID, accountID, id)
	return err
}
