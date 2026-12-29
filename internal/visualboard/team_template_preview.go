package visualboard

import (
	"context"
	"encoding/hex"
	"github.com/jackc/pgx/v5"
	"time"
)

type TeamTemplatePreviewRequest struct {
	BoardID, FrameID             ID
	Generation, Revision, TeamID int64
	IncludeText                  bool
}

func (q TeamTemplatePreviewRequest) Validate() error {
	if !q.BoardID.Valid() || !q.FrameID.Valid() || q.Generation < 1 || q.Generation > MaxWireInteger || q.Revision < 1 || q.Revision > MaxWireInteger || q.TeamID < 1 || q.TeamID > MaxWireInteger {
		return ErrInvalid
	}
	return nil
}

type TeamTemplatePreview struct {
	Layout       TeamTemplateLayout `json:"layout"`
	LayoutSHA256 string             `json:"layoutSha256"`
	IncludeText  bool               `json:"includeText"`
	Omitted      bool               `json:"omitted"`
}

// Exact current source Edit and roster/grant, read-only anonymous capture;
// subsequent reviewed Save re-derives and compares the digest under its
// exclusive source board decision. Preview is never a capability.
func (r *Repository) PreviewTeamTemplate(ctx context.Context, scope Scope, q TeamTemplatePreviewRequest) (TeamTemplatePreview, error) {
	if q.Validate() != nil {
		return TeamTemplatePreview{}, ErrInvalid
	}
	if r.collaboration != nil {
		return TeamTemplatePreview{}, ErrForbidden
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var out TeamTemplatePreview
	e := pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		b, _, e := r.versionScope(ctx, tx, scope, q.BoardID, q.Generation, true)
		if e != nil {
			return e
		}
		if b.Revision != q.Revision {
			return ErrConflict
		}
		if e = lockTemplateTeam(ctx, tx, scope, q.TeamID); e != nil {
			return e
		}
		objects, e := readObjects(ctx, tx, b)
		if e != nil {
			return e
		}
		p, e := readPresentation(ctx, tx, b)
		if e != nil {
			return e
		}
		layout, e := captureTeamTemplate(b, objects, p, q.FrameID, q.IncludeText)
		if e != nil {
			return e
		}
		_, digest, e := encodeTeamTemplate(layout, q.IncludeText)
		if e != nil {
			return e
		}
		out = TeamTemplatePreview{Layout: layout, LayoutSHA256: hex.EncodeToString(digest[:]), IncludeText: q.IncludeText, Omitted: layout.Omitted}
		return nil
	})
	if e != nil {
		return TeamTemplatePreview{}, e
	}
	return out, nil
}
