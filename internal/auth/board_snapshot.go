package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"

	"github.com/jackc/pgx/v5"
	"phara/internal/visualboard"
)

var errBoardSession = errors.New("board session expired")

type boardSnapshotAuth func(http.ResponseWriter, *http.Request) (browserSession, bool)
type boardSnapshotRead func(*http.Request, visualboard.Scope, visualboard.SnapshotRequest) (visualboard.SnapshotPage, error)

// Factory only: deliberately NOT registered in Service.Register, no config
// switch or production migration. Future registration must require explicit
// server feature enable + authorized recovery gate. Its zero/default is OFF.
// Cookie web sessions only; CLI/service-token board reads are later work.
func (s *Service) boardSnapshotHandler(enabled bool) http.HandlerFunc {
	return boardSnapshotHTTP(enabled, s.origin, s.requireAccount, func(r *http.Request, scope visualboard.Scope, req visualboard.SnapshotRequest) (visualboard.SnapshotPage, error) {
		repo, err := s.boardRepository(r, scope)
		if err != nil {
			return visualboard.SnapshotPage{}, err
		}
		return repo.ReadSnapshot(r.Context(), scope, req)
	})
}

// Bind the repository authorizer to this authenticated request and exact Scope.
func (s *Service) boardRepository(r *http.Request, scope visualboard.Scope) (*visualboard.Repository, error) {
	return visualboard.NewRepository(s.db, func(ctx context.Context, tx pgx.Tx, current visualboard.Scope) (visualboard.Viewer, error) {
		if current != scope {
			return visualboard.Viewer{}, visualboard.ErrForbidden
		}
		return s.lockBoardWorkspaceViewer(ctx, tx, r, current)
	})
}

// Re-read current workspace role and cookie session INSIDE the repository
// transaction, not from stale middleware or client-supplied account/role.
// Space/team before account matches space ownership transfer; account before
// session matches account deactivation/recovery that deletes web sessions.
func (s *Service) lockBoardWorkspaceViewer(ctx context.Context, tx pgx.Tx, r *http.Request, scope visualboard.Scope) (visualboard.Viewer, error) {
	owner, err := lockLibraryPolicy(ctx, tx, scope.SpaceID)
	if errors.Is(err, pgx.ErrNoRows) {
		return visualboard.Viewer{}, visualboard.ErrForbidden
	}
	if err != nil {
		return visualboard.Viewer{}, err
	}
	var accountID int64
	err = tx.QueryRow(ctx, `SELECT a.id FROM phara_accounts a WHERE a.id=$1 AND a.activated_at IS NOT NULL AND NOT EXISTS(SELECT 1 FROM phara_service_accounts sa WHERE sa.account_id=a.id) FOR SHARE OF a`, scope.AccountID).Scan(&accountID)
	if errors.Is(err, pgx.ErrNoRows) {
		return visualboard.Viewer{}, errBoardSession
	}
	if err != nil {
		return visualboard.Viewer{}, err
	}
	token := s.cookieToken(r, "phara_session")
	if token == "" {
		return visualboard.Viewer{}, errBoardSession
	}
	err = tx.QueryRow(ctx, `SELECT account_id FROM phara_web_sessions WHERE token_hash=$1 AND account_id=$2 AND expires_at>$3 FOR SHARE`, hashToken(token), scope.AccountID, s.now()).Scan(&accountID)
	if errors.Is(err, pgx.ErrNoRows) {
		return visualboard.Viewer{}, errBoardSession
	}
	if err != nil {
		return visualboard.Viewer{}, err
	}
	current, err := s.querySession(r, tx)
	if errors.Is(err, pgx.ErrNoRows) {
		return visualboard.Viewer{}, errBoardSession
	}
	if err != nil {
		return visualboard.Viewer{}, err
	}
	if current.ID != scope.AccountID || accountID != scope.AccountID {
		return visualboard.Viewer{}, errBoardSession
	}
	role, err := libraryRole(ctx, tx, scope.AccountID, scope.SpaceID)
	if errors.Is(err, pgx.ErrNoRows) {
		return visualboard.Viewer{}, visualboard.ErrForbidden
	}
	if err != nil {
		return visualboard.Viewer{}, err
	}
	return visualboard.Viewer{AccountID: current.ID, SpaceID: scope.SpaceID, Active: true, Human: true, Role: visualboard.Role(role), CanManageSpace: current.Admin || (current.MFA && owner == current.ID)}, nil
}

func boardSnapshotInteger(value string, minimum int64) (int64, bool) {
	n, err := strconv.ParseInt(value, 10, 64)
	return n, err == nil && n >= minimum && n <= visualboard.MaxWireInteger && strconv.FormatInt(n, 10) == value
}
func parseBoardSnapshotQuery(raw string) (visualboard.SnapshotRequest, bool) {
	req := visualboard.SnapshotRequest{Limit: visualboard.MaxSnapshotPage}
	if len(raw) > 512 {
		return req, false
	}
	query, err := url.ParseQuery(raw)
	if err != nil {
		return req, false
	}
	for key, values := range query {
		if len(values) != 1 || values[0] == "" {
			return req, false
		}
		switch key {
		case "limit":
			n, ok := boardSnapshotInteger(values[0], 1)
			if !ok || n > visualboard.MaxSnapshotPage {
				return req, false
			}
			req.Limit = int(n)
		case "board":
			req.BoardID = visualboard.ID(values[0])
		case "generation":
			n, ok := boardSnapshotInteger(values[0], 1)
			if !ok {
				return req, false
			}
			req.Generation = n
		case "revision":
			n, ok := boardSnapshotInteger(values[0], 0)
			if !ok {
				return req, false
			}
			req.Revision = n
		case "after":
			req.After = visualboard.ID(values[0])
		default:
			return req, false
		}
	}
	// revision=0 is legitimate but an explicit continuation must supply all four
	// fields. Never interpret a partial cursor as a fresh first page.
	cursorFields := 0
	for _, key := range []string{"board", "generation", "revision", "after"} {
		if _, ok := query[key]; ok {
			cursorFields++
		}
	}
	return req, (cursorFields == 0 || cursorFields == 4) && req.Validate() == nil
}

// Narrow read-only handler contract, separately testable without a real DB.
// Auth and repository are server-side dependencies. No handler has been
// installed on the real router. A denied/missing/disabled board is the same
// neutral 404, never a response with metadata, cursor, or source projections.
func boardSnapshotHTTP(enabled bool, origin string, authorize boardSnapshotAuth, read boardSnapshotRead) http.HandlerFunc {
	unavailable := func(w http.ResponseWriter) { respond(w, http.StatusNotFound, map[string]string{"error": "board"}) }
	invalid := func(w http.ResponseWriter) {
		respond(w, http.StatusBadRequest, map[string]string{"error": "board-request"})
	}
	return func(w http.ResponseWriter, r *http.Request) {
		if !enabled || origin == "" || authorize == nil || read == nil {
			unavailable(w)
			return
		}
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			respond(w, http.StatusMethodNotAllowed, map[string]string{"error": "method"})
			return
		}
		if origins := r.Header.Values("Origin"); len(origins) > 1 || (len(origins) == 1 && origins[0] != origin) {
			respond(w, http.StatusForbidden, map[string]string{"error": "origin"})
			return
		}
		if len(r.Header.Values("Authorization")) != 0 {
			invalidCredentials(w)
			return
		}
		if r.ContentLength != 0 || len(r.TransferEncoding) != 0 {
			invalid(w)
			return
		}
		space, ok := boardSnapshotInteger(r.PathValue("space"), 1)
		if !ok {
			invalid(w)
			return
		}
		req, ok := parseBoardSnapshotQuery(r.URL.RawQuery)
		if !ok {
			invalid(w)
			return
		}
		account, ok := authorize(w, r)
		if !ok {
			return
		}
		if account.ID <= 0 {
			invalidCredentials(w)
			return
		}
		page, err := read(r, visualboard.Scope{AccountID: account.ID, SpaceID: space}, req)
		switch {
		case errors.Is(err, errBoardSession):
			invalidCredentials(w)
			return
		case errors.Is(err, visualboard.ErrForbidden):
			unavailable(w)
			return
		case errors.Is(err, visualboard.ErrConflict):
			respond(w, http.StatusConflict, map[string]string{"error": "board-snapshot-stale"})
			return
		case err != nil:
			internalError(w, err)
			return
		}
		if err = page.Validate(space, req); err != nil {
			internalError(w, err)
			return
		}
		raw, err := json.Marshal(page)
		if err != nil || len(raw)+1 > visualboard.MaxSnapshotBytes {
			internalError(w, visualboard.ErrInvalid)
			return
		}
		respond(w, http.StatusOK, json.RawMessage(raw))
	}
}
