package auth

import (
	"context"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"
	"phara/internal/visualboard"
)

// Unregistered decision only, not a general two-scope repository export.
// Ordinary boardRepository stays single-scope. Both authorizations use the
// same request/current cookie/transaction; common parents are prelocked by
// ApplyTeamTemplateTransfer before invoking this exact-pair authorizer.
func (s *Service) applyBoardTeamTransfer(r *http.Request, source, destination visualboard.Scope, q visualboard.TeamTemplateTransfer) (visualboard.StructuralAck, error) {
	origins, actors := r.Header.Values("Origin"), r.Header.Values("X-Phara-Account")
	if r.Method != http.MethodPost || len(origins) != 1 || origins[0] != s.origin || len(actors) != 1 || actors[0] != strconv.FormatInt(source.AccountID, 10) || source.AccountID < 1 || source.AccountID != destination.AccountID || source.SpaceID < 1 || destination.SpaceID < 1 || source.SpaceID == destination.SpaceID || len(r.Header.Values("Authorization")) != 0 {
		return visualboard.StructuralAck{}, visualboard.ErrForbidden
	}
	repo, e := visualboard.NewRepository(s.db, func(ctx context.Context, tx pgx.Tx, current visualboard.Scope) (visualboard.Viewer, error) {
		if current != source && current != destination {
			return visualboard.Viewer{}, visualboard.ErrForbidden
		}
		return s.lockBoardWorkspaceViewer(ctx, tx, r, current)
	})
	if e != nil {
		return visualboard.StructuralAck{}, e
	}
	return repo.ApplyTeamTemplateTransfer(r.Context(), source, destination, q)
}
