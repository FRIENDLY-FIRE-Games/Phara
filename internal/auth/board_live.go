package auth

import (
	"context"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
	"phara/internal/visualboard"
)

// Factory only: deliberately NOT registered in Service.Register, no config,
// migration or production route. Explicit test router may mount this handler.
// Cookie/session authority is exactly the existing workspace adapter; neither
// account nor session hash nor role comes from a board command.
func (s *Service) boardLiveHandler(enabled bool, board visualboard.Board, hub *visualboard.Collaboration) http.Handler {
	return visualboard.NewDraftLiveHTTP(visualboard.LiveHTTPConfig{Enabled: enabled, Origin: s.origin, Board: board, Hub: hub, Now: s.now,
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
