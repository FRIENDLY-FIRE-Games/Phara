package auth

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"
)

var defaultSidebarTabs = []string{"overview", "documents", "tasks"}

type navigationPreferences struct {
	VisibleTabs  []string `json:"visibleTabs"`
	RecentSpaces []int64  `json:"recentSpaces"`
}

func validSidebarTabs(tabs []string) bool {
	if tabs == nil || len(tabs) > 6 {
		return false
	}
	seen := map[string]bool{}
	for _, tab := range tabs {
		switch tab {
		case "overview", "documents", "tasks", "notifications", "search", "settings":
		default:
			return false
		}
		if seen[tab] {
			return false
		}
		seen[tab] = true
	}
	return true
}

// Keep old clients and stored arrays compatible while the top-bar actions are
// now permanent: only workspace modules belong in configurable sidebar tabs.
func normalizeSidebarTabs(tabs []string) []string {
	result := make([]string, 0, len(defaultSidebarTabs))
	for _, tab := range tabs {
		switch tab {
		case "overview", "documents", "tasks":
			result = append(result, tab)
		}
	}
	return result
}

func (s *Service) registerNavigation(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/auth/navigation", s.readNavigation)
	mux.HandleFunc("PUT /api/auth/navigation/tabs", s.sameOrigin(s.setNavigationTabs))
	mux.HandleFunc("POST /api/spaces/{space}/visit", s.sameOrigin(s.visitSpace))
}

func (s *Service) readNavigation(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	result := navigationPreferences{VisibleTabs: defaultSidebarTabs, RecentSpaces: []int64{}}
	ctx := r.Context()
	var ids []int64
	err := s.db.QueryRow(ctx, `SELECT visible_tabs,recent_spaces FROM phara_navigation_preferences WHERE account_id=$1`, account.ID).Scan(&result.VisibleTabs, &ids)
	if errors.Is(err, pgx.ErrNoRows) {
		respondAuthorizedPersonalPage(w, r, account.ID, result)
		return
	}
	if err != nil {
		internalError(w, err)
		return
	}
	result.VisibleTabs = normalizeSidebarTabs(result.VisibleTabs)
	if len(ids) > 0 {
		rows, err := s.db.Query(ctx, `SELECT p.id FROM unnest($1::bigint[]) WITH ORDINALITY r(id,ord)
            JOIN phara_spaces p ON p.id=r.id
            LEFT JOIN phara_space_member_access a ON a.space_id=p.id AND a.account_id=$2
            WHERE a.role IS NOT NULL OR $3 OR ($4 AND p.owner_id=$2)
            ORDER BY r.ord`, ids, account.ID, account.Admin, account.MFA)
		if err != nil {
			internalError(w, err)
			return
		}
		result.RecentSpaces, err = pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			internalError(w, err)
			return
		}
		if result.RecentSpaces == nil {
			result.RecentSpaces = []int64{}
		}
	}
	respondAuthorizedPersonalPage(w, r, account.ID, result)
}

func (s *Service) setNavigationTabs(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	var input struct {
		VisibleTabs []string `json:"visibleTabs"`
	}
	if !readRequest(w, r, &input) {
		return
	}
	if !validSidebarTabs(input.VisibleTabs) {
		respond(w, http.StatusBadRequest, map[string]string{"error": "navigation-tabs"})
		return
	}
	input.VisibleTabs = normalizeSidebarTabs(input.VisibleTabs)
	_, err := s.db.Exec(r.Context(), `INSERT INTO phara_navigation_preferences (account_id,visible_tabs)
        VALUES ($1,$2) ON CONFLICT (account_id) DO UPDATE SET visible_tabs=EXCLUDED.visible_tabs`, account.ID, input.VisibleTabs)
	if err != nil {
		internalError(w, err)
		return
	}
	respond(w, http.StatusOK, input)
}

func (s *Service) visitSpace(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("space"), 10, 64)
	if err != nil || id < 1 {
		spaceError(w, pgx.ErrNoRows)
		return
	}
	// Check current access in the same statement as the account-specific update.
	result, err := s.db.Exec(r.Context(), `INSERT INTO phara_navigation_preferences(account_id,recent_spaces)
        SELECT $1,ARRAY[p.id] FROM phara_spaces p
        LEFT JOIN phara_space_member_access a ON a.space_id=p.id AND a.account_id=$1
        WHERE p.id=$2 AND (a.role IS NOT NULL OR $3 OR ($4 AND p.owner_id=$1))
        ON CONFLICT(account_id) DO UPDATE SET recent_spaces=
        (array_prepend($2,array_remove(phara_navigation_preferences.recent_spaces,$2)))[1:5]`,
		account.ID, id, account.Admin, account.MFA)
	if err != nil {
		internalError(w, err)
		return
	}
	if result.RowsAffected() == 0 {
		spaceError(w, pgx.ErrNoRows)
		return
	}
	respond(w, http.StatusOK, map[string]bool{"visited": true})
}
