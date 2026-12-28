package auth

import (
	"context"
	"errors"
	"net/http"
	"strconv"
)

// Explicit separately gated read-only runtime. No schema creation/repair,
// policy provisioning or migration registration. A deployment lacking the
// reviewed additive schema refuses startup if someone enables this flag.
func (s *Service) EnableVisualBoardRead(ctx context.Context) error {
	if s.db == nil {
		return errors.New("visual board read schema unavailable")
	}
	var ready bool
	e := s.db.QueryRow(ctx, `SELECT to_regclass('phara_board_policy') IS NOT NULL AND to_regclass('phara_visual_boards') IS NOT NULL AND to_regclass('phara_board_objects') IS NOT NULL AND to_regclass('phara_board_labels') IS NOT NULL AND to_regclass('phara_board_lines') IS NOT NULL`).Scan(&ready)
	if e != nil || !ready {
		return errors.New("visual board read schema unavailable")
	}
	s.visualBoardReadEnabled = true
	return nil
}
func (s *Service) registerVisualBoardRead(mux *http.ServeMux) {
	// Only current read projections; no lazy create or generic writes, no
	// collaboration/reference mutation, team templates or policy management.
	mux.HandleFunc("GET /api/spaces/{space}/board/snapshot", s.boardSnapshotHandler(true))
	mux.HandleFunc("GET /api/spaces/{space}/board/presentation", s.boardPresentationHandler(true))
}

// Policy and comments have a separate, fail-closed deployment gate. They do
// not grant structure, presentation or collaboration mutation routes.
func (s *Service) EnableVisualBoardComments(ctx context.Context) error {
	if !s.visualBoardReadEnabled || s.db == nil {
		return errors.New("visual board comments schema unavailable")
	}
	var ready bool
	e := s.db.QueryRow(ctx, `SELECT to_regclass('phara_board_policy_history') IS NOT NULL AND to_regclass('phara_board_comment_state') IS NOT NULL AND to_regclass('phara_board_comment_threads') IS NOT NULL AND to_regclass('phara_board_comment_commands') IS NOT NULL AND to_regclass('phara_board_comment_messages') IS NOT NULL`).Scan(&ready)
	if e != nil || !ready {
		return errors.New("visual board comments schema unavailable")
	}
	s.visualBoardCommentsEnabled = true
	return nil
}
func (s *Service) registerVisualBoardComments(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/spaces/{space}/board/policy", s.boardPolicyHandler(true))
	mux.HandleFunc("PUT /api/spaces/{space}/board/policy", s.boardPolicyHandler(true))
	comments := s.boardCommentsHandler(true)
	bound := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		a, ok := s.requireAccount(w, r)
		if !ok {
			return
		}
		actors := r.Header.Values("X-Phara-Account")
		if len(actors) != 1 || actors[0] != strconv.FormatInt(a.ID, 10) {
			invalidCredentials(w)
			return
		}
		comments(w, r)
	}
	mux.HandleFunc("GET /api/spaces/{space}/board/comments", bound)
	mux.HandleFunc("POST /api/spaces/{space}/board/comments", bound)
}
