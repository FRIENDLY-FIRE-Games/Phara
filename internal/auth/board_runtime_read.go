package auth

import (
	"context"
	"errors"
	"net/http"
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
