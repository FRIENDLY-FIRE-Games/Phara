package auth

import (
	"context"
	"errors"
	"net/http"
	"phara/internal/schema75"
	"phara/internal/visualboard"
	"strconv"
)

// Explicit separately gated read-only runtime. No schema creation/repair,
// policy provisioning or migration registration. A deployment lacking the
// reviewed additive schema refuses startup if someone enables this flag.
// Set to the exact managed workspace migration only in the grouped migration/recovery release.
const visualBoardRegisteredSchema int = schema75.OwnerVersion

func (s *Service) EnableVisualBoardRead(ctx context.Context) error {
	if visualBoardRegisteredSchema == 0 {
		return errors.New("visual board managed migration not registered")
	}
	if s.db == nil {
		return errors.New("visual board read schema unavailable")
	}
	if err := schema75.CheckOwner(ctx, s.db); err != nil {
		return errors.New("visual board measured schema unavailable")
	}
	var version int
	if err := s.db.QueryRow(ctx, `SELECT COALESCE(MAX(version),0) FROM public.phara_schema_migrations`).Scan(&version); err != nil || version != visualBoardRegisteredSchema {
		return errors.New("visual board managed schema mismatch")
	}
	var ready bool
	e := s.db.QueryRow(ctx, `SELECT to_regclass('phara_board_policy') IS NOT NULL AND to_regclass('phara_visual_boards') IS NOT NULL AND to_regclass('phara_board_objects') IS NOT NULL AND to_regclass('phara_board_labels') IS NOT NULL AND to_regclass('phara_board_lines') IS NOT NULL AND to_regclass('phara_board_operations') IS NOT NULL AND to_regclass('phara_board_operation_targets') IS NOT NULL`).Scan(&ready)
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
	mux.HandleFunc("GET /api/spaces/{space}/board/cache-snapshot", s.boardCacheHandler())
	mux.HandleFunc("GET /api/spaces/{space}/board/presentation", s.boardPresentationHandler(true))
	mux.HandleFunc("GET /api/spaces/{space}/board/history", s.boardHistoryHandler(true))
}

// Policy and comments have a separate, fail-closed deployment gate. They do
// not grant structure, presentation or collaboration mutation routes.
func (s *Service) EnableVisualBoardComments(ctx context.Context) error {
	if !s.visualBoardReadEnabled || s.db == nil {
		return errors.New("visual board comments schema unavailable")
	}
	if err := schema75.CheckOwner(ctx, s.db); err != nil {
		return errors.New("visual board measured schema unavailable")
	}
	var version int
	if err := s.db.QueryRow(ctx, `SELECT COALESCE(MAX(version),0) FROM public.phara_schema_migrations`).Scan(&version); err != nil || version != visualBoardRegisteredSchema {
		return errors.New("visual board managed schema mismatch")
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

// Separate explicit default-OFF live runtime; requires the entire reviewed
// structural epoch draft schema. Startup refuses missing/disabled triggers.
func (s *Service) EnableVisualBoardLive(ctx context.Context) error {
	if !s.visualBoardReadEnabled || !s.visualBoardCommentsEnabled || s.db == nil {
		return errors.New("visual board live schema unavailable")
	}
	if s.visualBoardLiveHandler != nil {
		return nil
	}
	if err := schema75.CheckOwner(ctx, s.db); err != nil {
		return errors.New("visual board measured schema unavailable")
	}
	var version int
	if err := s.db.QueryRow(ctx, `SELECT COALESCE(MAX(version),0) FROM public.phara_schema_migrations`).Scan(&version); err != nil || version != visualBoardRegisteredSchema {
		return errors.New("visual board managed schema mismatch")
	}
	var ready bool
	e := s.db.QueryRow(ctx, `SELECT count(*)=8 AND coalesce(bool_and(t.tgenabled='O'),false) FROM (VALUES
 ('phara_board_runtime_epoch_monotonic',to_regclass('phara_board_runtime_authority')),
 ('phara_board_runtime_objects',to_regclass('phara_board_objects')),
 ('phara_board_runtime_labels',to_regclass('phara_board_labels')),
 ('phara_board_runtime_lines',to_regclass('phara_board_lines')),
 ('phara_board_runtime_refs',to_regclass('phara_board_references')),
 ('phara_board_runtime_receipts',to_regclass('phara_board_operations')),
 ('phara_board_runtime_targets',to_regclass('phara_board_operation_targets')),
 ('phara_board_runtime_revision',to_regclass('phara_visual_boards'))) r(name,relation) JOIN pg_trigger t ON t.tgname=r.name AND t.tgrelid=r.relation`).Scan(&ready)
	if e != nil || !ready {
		return errors.New("visual board live schema unavailable")
	}
	authority, e := visualboard.ClaimRuntimeAuthority(ctx, s.db)
	if e != nil {
		return errors.New("visual board live authority unavailable")
	}
	s.visualBoardLiveHandler = s.boardRuntimeLiveHandler(true, authority)
	return nil
}
