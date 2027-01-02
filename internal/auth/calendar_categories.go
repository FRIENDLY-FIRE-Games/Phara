package auth

import (
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

var calendarColor = regexp.MustCompile(`^#[0-9a-f]{6}$`)

type calendarCategory struct {
	ID        int64    `json:"id"`
	Kind      string   `json:"kind"`
	Name      string   `json:"name"`
	Color     string   `json:"color,omitempty"`
	CanEdit   bool     `json:"canEdit"`
	CanManage bool     `json:"canManage"`
	Version   int64    `json:"version,omitempty"`
	Editors   []string `json:"editors,omitempty"`
}

type calendarCategoryInput struct {
	Name    string   `json:"name"`
	Color   string   `json:"color"`
	Common  bool     `json:"common"`
	Editors []string `json:"editors"`
	Version int64    `json:"version"`
}

func (input *calendarCategoryInput) validate() error {
	input.Name = strings.TrimSpace(input.Name)
	if !validGroupName(input.Name) {
		return calendarInputError("calendar-name")
	}
	if !calendarColor.MatchString(input.Color) {
		return calendarInputError("calendar-color")
	}
	if len(input.Editors) > 100 {
		return calendarInputError("calendar-editors")
	}
	for i, email := range input.Editors {
		input.Editors[i] = strings.ToLower(strings.TrimSpace(email))
	}
	slices.Sort(input.Editors)
	input.Editors = slices.Compact(input.Editors)
	return nil
}

func (s *Service) listCalendarCategories(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	result := []calendarCategory{}
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT c.id,c.owner_id,c.name,c.color,c.version,
			EXISTS(SELECT 1 FROM phara_calendar_editors e WHERE e.category_id=c.id AND e.account_id=$1),
			ARRAY(SELECT a.email FROM phara_calendar_editors e JOIN phara_accounts a ON a.id=e.account_id WHERE e.category_id=c.id AND $2 ORDER BY a.email)
			FROM phara_calendar_categories c WHERE c.owner_id=$1 OR c.owner_id IS NULL ORDER BY c.owner_id NULLS LAST,c.name,c.id`, account.ID, account.Admin)
		if err != nil {
			return err
		}
		var item calendarCategory
		var owner *int64
		var editor bool
		var editors []string
		if _, err := pgx.ForEachRow(rows, []any{&item.ID, &owner, &item.Name, &item.Color, &item.Version, &editor, &editors}, func() error {
			rights := calendarCategoryRights(owner, account, editor)
			next := item
			next.Kind, next.CanEdit, next.CanManage = "personal", rights.write, rights.manage
			if owner == nil {
				next.Kind = "common"
				if account.Admin {
					next.Editors = slices.Clone(editors)
				}
			}
			result = append(result, next)
			return nil
		}); err != nil {
			return err
		}
		if s.tasksDisabled {
			return nil
		}
		rows, err = tx.Query(ctx, `SELECT sp.id,sp.name,m.role='editor' FROM phara_space_member_access m
			JOIN phara_spaces sp ON sp.id=m.space_id JOIN phara_task_spaces p ON p.space_id=sp.id
			WHERE m.account_id=$1 ORDER BY sp.name,sp.id`, account.ID)
		if err != nil {
			return err
		}
		space := calendarCategory{Kind: "space"}
		_, err = pgx.ForEachRow(rows, []any{&space.ID, &space.Name, &space.CanEdit}, func() error {
			result = append(result, space)
			return nil
		})
		return err
	})
	if err != nil {
		calendarError(w, err)
		return
	}
	respondCalendar(w, r, account.ID, map[string]any{"categories": result, "canCreateCommon": account.Admin})
}
