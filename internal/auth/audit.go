package auth

import (
	"context"
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	auditRetention = 90 * 24 * time.Hour
	auditPageSize  = 50
)

var errAuditAccess = errors.New("audit access denied")

type auditEvent struct {
	actor, space, object, related int64
	action, origin, kind, role    string
	denied                        bool
}

func recordAudit(ctx context.Context, tx pgx.Tx, at time.Time, event auditEvent) error {
	var window *time.Time
	if event.action == "document.autosave" {
		bucket := at.UTC().Truncate(5 * time.Minute)
		window = &bucket
	}
	outcome := "success"
	if event.denied {
		outcome = "denied"
	}
	_, err := tx.Exec(ctx, `INSERT INTO phara_audit_events
		(occurred_at, actor_id, space_id, action, origin, outcome, object_kind, object_id, related_id, role, window_start)
		VALUES ($1, NULLIF($2::bigint,0), NULLIF($3::bigint,0), $4, $5, $6, NULLIF($7,''), NULLIF($8::bigint,0),
			NULLIF($9::bigint,0), NULLIF($10,''), $11)
		ON CONFLICT (actor_id, space_id, object_id, window_start) WHERE window_start IS NOT NULL DO NOTHING`,
		at, event.actor, event.space, event.action, event.origin, outcome, event.kind, event.object, event.related, event.role, window)
	return err
}

func auditDocument(ctx context.Context, tx pgx.Tx, at time.Time, actor, space, document int64, action, origin string) error {
	return recordAudit(ctx, tx, at, auditEvent{actor: actor, space: space, object: document, action: action, origin: origin, kind: "document"})
}

type auditEntry struct {
	ID         int64     `json:"id"`
	At         time.Time `json:"at"`
	ActorID    *int64    `json:"actorId,omitempty"`
	Actor      *string   `json:"actor,omitempty"`
	SpaceID    *int64    `json:"spaceId,omitempty"`
	Space      *string   `json:"space,omitempty"`
	Action     string    `json:"action"`
	Origin     string    `json:"origin"`
	Outcome    string    `json:"outcome"`
	ObjectKind *string   `json:"objectKind,omitempty"`
	ObjectID   *int64    `json:"objectId,omitempty"`
	RelatedID  *int64    `json:"relatedId,omitempty"`
	Role       *string   `json:"role,omitempty"`
}

type auditPage struct {
	Events     []auditEntry `json:"events"`
	NextBefore int64        `json:"nextBefore,omitempty"`
}

func (s *Service) listAudit(scoped bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		account, ok := s.requireAccount(w, r)
		if !ok {
			return
		}
		var before, spaceID int64
		var err error
		if scoped {
			spaceID, err = positiveID(r.PathValue("space"))
			if err != nil {
				libraryError(w, err)
				return
			}
		}
		if raw := r.URL.Query().Get("before"); raw != "" {
			before, err = positiveID(raw)
			if err != nil {
				invalidLibraryInput(w, "audit-cursor")
				return
			}
		}
		ctx := r.Context()
		result := auditPage{}
		err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
			if !account.Admin {
				if spaceID == 0 || !account.MFA {
					return errAuditAccess
				}
				var owner int64
				err := tx.QueryRow(ctx, "SELECT owner_id FROM phara_spaces WHERE id=$1 FOR SHARE", spaceID).Scan(&owner)
				if errors.Is(err, pgx.ErrNoRows) || (err == nil && owner != account.ID) {
					return errAuditAccess
				}
				if err != nil {
					return err
				}
			}
			rows, err := tx.Query(ctx, `SELECT e.id,e.occurred_at,e.actor_id,COALESCE(service.name,a.email),
				e.space_id,p.name,e.action,e.origin,e.outcome,e.object_kind,e.object_id,e.related_id,e.role
				FROM phara_audit_events e
				LEFT JOIN phara_accounts a ON a.id=e.actor_id
				LEFT JOIN phara_service_accounts service ON service.account_id=e.actor_id
				LEFT JOIN phara_spaces p ON p.id=e.space_id
				WHERE e.occurred_at>$1 AND ($2::bigint=0 OR e.space_id=$2) AND ($3::bigint=0 OR e.id<$3)
				ORDER BY e.id DESC LIMIT $4`, s.now().Add(-auditRetention), spaceID, before, auditPageSize+1)
			if err != nil {
				return err
			}
			result.Events, err = pgx.CollectRows(rows, pgx.RowToStructByPos[auditEntry])
			if len(result.Events) > auditPageSize {
				result.Events = result.Events[:auditPageSize]
				result.NextBefore = result.Events[auditPageSize-1].ID
			}
			return err
		})
		if errors.Is(err, errAuditAccess) {
			respond(w, http.StatusForbidden, map[string]string{"error": "audit-access"})
		} else if err != nil {
			internalError(w, err)
		} else {
			respond(w, http.StatusOK, result)
		}
	}
}

func (s *Service) RunAuditCleanup(ctx context.Context) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		cleanup, cancel := context.WithTimeout(ctx, 15*time.Second)
		err := s.purgeAudit(cleanup)
		cancel()
		if err != nil && ctx.Err() == nil {
			log.Printf("audit cleanup failed: %T", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Service) purgeAudit(ctx context.Context) error {
	cutoff := s.now().Add(-auditRetention)
	if _, err := s.db.Exec(ctx, "DELETE FROM phara_account_recovery_events WHERE occurred_at<=$1", cutoff); err != nil {
		return err
	}
	const batch = 5000
	for {
		rows, err := s.db.Exec(ctx, `WITH expired AS (
			SELECT id FROM phara_audit_events WHERE occurred_at<=$1 ORDER BY occurred_at LIMIT $2
			FOR UPDATE SKIP LOCKED
		) DELETE FROM phara_audit_events WHERE id IN (SELECT id FROM expired)`, cutoff, batch)
		if err != nil || rows.RowsAffected() < batch {
			return err
		}
	}
}
