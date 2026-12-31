package auth

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"phara/internal/visualboard"
)

// Factory only: deliberately NOT registered in Service.Register, no config,
// migration or production route. Explicit test router may mount this handler.
// Cookie/session authority is exactly the existing workspace adapter; neither
// account nor session hash nor role comes from a board command.
func (s *Service) boardLiveHandler(enabled bool, board visualboard.Board, hub *visualboard.Collaboration) http.Handler {
	return s.boardLiveHandlerWithAuthority(enabled, board, hub, nil)
}
// The ordinary M071 live route and session capability must grant the same
// bounded leaf operation set. There is deliberately no separate schema or
// permission grant: every operation still uses current runtime authority,
// per-space policy, human member Edit permission, lease and exact CAS.
type boardLeafFeatures struct {
	ChildCreate, Reparent, Group, Ungroup, Inverse bool
}

func ordinaryBoardLeafFeatures(liveReady bool) boardLeafFeatures {
	if !liveReady {
		return boardLeafFeatures{}
	}
	return boardLeafFeatures{ChildCreate: true, Reparent: true, Group: true, Ungroup: true, Inverse: true}
}

func (s *Service) boardLiveHandlerWithAuthority(enabled bool, board visualboard.Board, hub *visualboard.Collaboration, authority *visualboard.RuntimeAuthority) http.Handler {
	leaf := ordinaryBoardLeafFeatures(enabled && authority != nil)
	return visualboard.NewDraftLiveHTTP(visualboard.LiveHTTPConfig{Enabled: enabled, ReportHead: authority != nil, AllowRootCreate: authority != nil, AllowRootLabel: authority != nil, AllowRootDelete: authority != nil, AllowConnectorCreate: authority != nil, AllowConnectorMutation: authority != nil, AllowConnectorReanchor: authority != nil, AllowChildCreate: leaf.ChildCreate, AllowLeafReparent: leaf.Reparent, AllowLeafGroup: leaf.Group, AllowLeafUngroup: leaf.Ungroup, AllowLeafInverse: leaf.Inverse, Origin: s.origin, Board: board, Hub: hub, Now: s.now,
		Authorize: func(w http.ResponseWriter, r *http.Request) (visualboard.LiveIdentity, bool) {
			account, ok := s.requireAccount(w, r)
			if !ok {
				return visualboard.LiveIdentity{}, false
			}
			token := s.cookieToken(r, "phara_session")
			if token == "" {
				invalidCredentials(w)
				return visualboard.LiveIdentity{}, false
			}
			identity := visualboard.LiveIdentity{AccountID: account.ID}
			copy(identity.SessionKey[:], hashToken(token))
			return identity, true
		},
		Repository: func(r *http.Request, scope visualboard.Scope) (*visualboard.Repository, error) {
			repo, e := s.boardRepository(r, scope)
			if e != nil {
				return nil, e
			}
			if authority != nil {
				return repo.WithRuntimeCollaboration(hub, authority)
			}
			return repo.WithCollaboration(hub)
		},
		CheckPeer: s.checkBoardLivePeer, SessionExpired: func(e error) bool { return errors.Is(e, errBoardSession) },
	})
}

// A projection poll independently checks every bounded active peer against the
// current committed session/account/membership. No raw bearer or email is
// retained/returned. The calling transaction already holds the board/workspace
// locks and current caller authorization. Peer reads do not lock other account
// rows out of order; actual proactive session revoke/broadcast integration is
// still a production gate. This is a conservative HTTP polling design.
func (s *Service) checkBoardLivePeer(ctx context.Context, tx pgx.Tx, scope visualboard.Scope, id visualboard.LiveIdentity) (visualboard.Viewer, error) {
	if id.AccountID != scope.AccountID || id.SessionKey == ([32]byte{}) {
		return visualboard.Viewer{}, visualboard.ErrForbidden
	}
	var role string
	e := tx.QueryRow(ctx, `SELECT ma.role FROM phara_accounts a JOIN phara_web_sessions ws ON ws.account_id=a.id JOIN phara_space_member_access ma ON ma.account_id=a.id AND ma.space_id=$2 WHERE a.id=$1 AND a.activated_at IS NOT NULL AND ws.token_hash=$3 AND ws.expires_at>$4 AND NOT EXISTS(SELECT 1 FROM phara_service_accounts sa WHERE sa.account_id=a.id)`, scope.AccountID, scope.SpaceID, id.SessionKey[:], s.now()).Scan(&role)
	if errors.Is(e, pgx.ErrNoRows) {
		return visualboard.Viewer{}, visualboard.ErrForbidden
	}
	if e != nil {
		return visualboard.Viewer{}, e
	}
	return visualboard.Viewer{AccountID: scope.AccountID, SpaceID: scope.SpaceID, Active: true, Human: true, Role: visualboard.Role(role)}, nil
}

// One bounded registry for an explicitly claimed database epoch. Never
// evict/recreate a room during its epoch: that would split the lease authority.
// Mounted only by the explicit default-off runtime gate (or synthetic fixture).
// All commands go through the one bound writer.
func (s *Service) boardRuntimeLiveHandler(enabled bool, authority *visualboard.RuntimeAuthority) http.Handler {
	type room struct{ handler http.Handler }
	authorized := enabled && authority != nil && authority.BindRouter()
	var mu sync.Mutex
	rooms := map[int64]room{}
	slots := make(chan struct{}, 8)
	var tokens float64 = 60
	var rateAt time.Time
	unavailable := func(w http.ResponseWriter) { respond(w, 404, map[string]string{"error": "board"}) }
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !authorized {
			unavailable(w)
			return
		}
		if r.Method != "POST" {
			w.Header().Set("Allow", "POST")
			respond(w, 405, map[string]string{"error": "method"})
			return
		}
		if origins := r.Header.Values("Origin"); len(origins) != 1 || origins[0] != s.origin {
			respond(w, 403, map[string]string{"error": "origin"})
			return
		}
		if len(r.Header.Values("Authorization")) != 0 {
			invalidCredentials(w)
			return
		}
		space, ok := boardSnapshotInteger(r.PathValue("space"), 1)
		if !ok {
			unavailable(w)
			return
		}
		if r.URL.RawQuery != "" || r.URL.ForceQuery {
			respond(w, 400, map[string]string{"error": "board-request"})
			return
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			respond(w, 429, map[string]string{"error": "board-busy"})
			return
		}
		mu.Lock()
		now := s.now()
		if rateAt.IsZero() {
			rateAt = now
		}
		if now.After(rateAt) {
			tokens += now.Sub(rateAt).Seconds() * 600
			if tokens > 60 {
				tokens = 60
			}
			rateAt = now
		}
		if tokens < 1 {
			mu.Unlock()
			respond(w, 429, map[string]string{"error": "board-busy"})
			return
		}
		tokens--
		mu.Unlock()
		a, ok := s.requireAccount(w, r)
		if !ok {
			return
		}
		actors := r.Header.Values("X-Phara-Account")
		if len(actors) != 1 || actors[0] != strconv.FormatInt(a.ID, 10) {
			invalidCredentials(w)
			return
		}
		mu.Lock()
		entry, found := rooms[space]
		mu.Unlock()
		if !found {
			scope := visualboard.Scope{AccountID: a.ID, SpaceID: space}
			repo, e := s.boardRepository(r, scope)
			if e != nil {
				unavailable(w)
				return
			}
			page, e := repo.ReadSnapshot(r.Context(), scope, visualboard.SnapshotRequest{Limit: 1})
			if e != nil {
				unavailable(w)
				return
			}
			hub, e := authority.Hub(page.Board, s.now)
			if e != nil {
				unavailable(w)
				return
			}
			mu.Lock()
			entry, found = rooms[space]
			if !found {
				if len(rooms) >= 64 {
					mu.Unlock()
					respond(w, 429, map[string]string{"error": "board-busy"})
					return
				}
				entry = room{handler: s.boardLiveHandlerWithAuthority(true, page.Board, hub, authority)}
				rooms[space] = entry
			}
			mu.Unlock()
		}
		entry.handler.ServeHTTP(w, r)
	})
}
