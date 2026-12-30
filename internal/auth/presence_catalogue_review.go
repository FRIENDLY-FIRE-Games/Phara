package auth

// Review-only typed fresh owner action. No ordinary route, UI or reusable
// verification token; the action handle is a short immutable intent transport.
import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"phara/internal/platform"
	"phara/internal/presence"
)

const presenceCataloguePurpose = "presence.catalogue.edit.v1"

type presenceCatalogueIntent struct {
	ID                string `json:"id"`
	ExpectedCatalogue int64  `json:"expectedCatalogue"`
	ExpectedTemplate  int64  `json:"expectedTemplate"`
	Name              string `json:"name"`
	Emoji             string `json:"emoji"`
	Enabled           bool   `json:"enabled"`
}
type presenceCataloguePrepared struct {
	Handle    string
	ExpiresAt time.Time
	Intent    presenceCatalogueIntent
}

func presenceCatalogueDigest(in presenceCatalogueIntent) ([32]byte, bool) {
	if !platform.ValidID(in.ID) || in.ExpectedCatalogue < 1 || in.ExpectedCatalogue == math.MaxInt64 || in.ExpectedTemplate < 0 || in.ExpectedTemplate == math.MaxInt64 || !presence.ValidTemplateText(in.Name, in.Emoji) {
		return [32]byte{}, false
	}
	raw, e := json.Marshal(in)
	if e != nil {
		return [32]byte{}, false
	}
	return sha256.Sum256(append([]byte(presenceCataloguePurpose+"\x00"), raw...)), true
}

// All catalogue writes go through the singleton CAS lock; account/current role
// and review incarnation are acquired first by the shared purpose boundary.
func lockPresenceCatalogueReview(ctx context.Context, tx freshOwnerQueryer, in presenceCatalogueIntent) (presence.Template, error) {
	var current int64
	if e := tx.QueryRow(ctx, `SELECT version FROM phara_presence_review_catalog WHERE singleton FOR UPDATE`).Scan(&current); e != nil {
		return presence.Template{}, e
	}
	if current != in.ExpectedCatalogue {
		return presence.Template{}, presence.ErrConflict
	}
	var old presence.Template
	e := tx.QueryRow(ctx, `SELECT id::text,name,emoji,enabled,version FROM phara_presence_review_templates WHERE id=$1::uuid FOR UPDATE`, in.ID).Scan(&old.ID, &old.Name, &old.Emoji, &old.Enabled, &old.Version)
	if errors.Is(e, pgx.ErrNoRows) {
		if in.ExpectedTemplate != 0 {
			return old, presence.ErrConflict
		}
		var count int
		if e = tx.QueryRow(ctx, `SELECT count(*) FROM phara_presence_review_templates`).Scan(&count); e != nil {
			return old, e
		}
		if count >= presence.MaxTemplates {
			return old, presence.ErrCapacity
		}
	} else if e != nil {
		return old, e
	} else if old.Version != in.ExpectedTemplate || old.ID != in.ID {
		return old, presence.ErrConflict
	}
	// Existing approved emoji validator; lock custom reference to serialize
	// archive until commit. Retiring may preserve an already archived emoji
	// only when retaining the exact existing emoji; enabling requires active.
	archivedAllowed := old.ID == in.ID && !in.Enabled && old.Emoji == in.Emoji
	if custom, ok := customEmojiID(in.Emoji); ok {
		var archived bool
		if e = tx.QueryRow(ctx, `SELECT archived FROM phara_custom_emojis WHERE public_id=$1 FOR SHARE`, custom).Scan(&archived); e != nil {
			return old, e
		}
		if archived && !archivedAllowed {
			return old, presence.ErrInvalid
		}
	}
	if e = validateEmojiValue(ctx, tx, in.Emoji, archivedAllowed); e != nil {
		return old, e
	}
	return old, nil
}

// Prepare verifies actual current global admin+MFA and current versions; only
// creation receives a server-generated ID. No credential work at prepare.
func (s *Service) preparePresenceCatalogueReview(parent context.Context, account int64, sessionHash []byte, in presenceCatalogueIntent) (presenceCataloguePrepared, error) {
	return s.preparePresenceCatalogueReviewBound(parent, account, sessionHash, "", in)
}
func (s *Service) preparePresenceCatalogueReviewBound(parent context.Context, account int64, sessionHash []byte, scope string, in presenceCatalogueIntent) (presenceCataloguePrepared, error) {
	if in.ExpectedTemplate == 0 {
		if in.ID != "" {
			return presenceCataloguePrepared{}, presence.ErrInvalid
		}
		in.ID = platform.RandomID()
	}
	digest, valid := presenceCatalogueDigest(in)
	if !valid {
		return presenceCataloguePrepared{}, presence.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(parent, freshOwnerWorkTimeout)
	defer cancel()
	var out presenceCataloguePrepared
	e := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		f, e := s.lockFreshOwnerIdentityForPurpose(ctx, tx, account, sessionHash, false, freshOwnerPresenceCatalogue)
		if e != nil {
			return e
		}
		a := f.authority
		if scope != "" && scope != a.scope {
			return presence.ErrDenied
		}
		if _, e = lockPresenceCatalogueReview(ctx, tx, in); e != nil {
			return e
		}
		now := s.now().UTC()
		if !a.expires.After(now) {
			return pgx.ErrNoRows
		}
		deadline := now.Add(freshOwnerActionTTL)
		if a.expires.Before(deadline) {
			deadline = a.expires
		}
		var count int
		if e = tx.QueryRow(ctx, `SELECT count(*) FROM phara_presence_review_catalog_actions WHERE actor_id=$1 AND issued_at>$2`, account, now.Add(-10*time.Minute)).Scan(&count); e != nil {
			return e
		}
		if count >= 10 {
			return presence.ErrCapacity
		}
		// Bounded per-actor retention, no raw secret or old intent body stored.
		if _, e = tx.Exec(ctx, `DELETE FROM phara_presence_review_catalog_actions WHERE actor_id=$1 AND issued_at<=$2`, account, now.Add(-10*time.Minute)); e != nil {
			return e
		}
		if _, e = tx.Exec(ctx, `UPDATE phara_presence_review_catalog_actions SET state='invalidated' WHERE actor_id=$1 AND state='prepared'`, account); e != nil {
			return e
		}
		handle, hash := newToken()
		if _, e = tx.Exec(ctx, `INSERT INTO phara_presence_review_catalog_actions(challenge_hash,server_scope,incarnation,actor_id,session_hash,session_epoch,authority_revision,purpose,intent_hash,issued_at,expires_at,state) VALUES($1,$2::uuid,$3::uuid,$4,$5,$6,$7,$8,$9,$10,$11,'prepared')`, hash, a.scope, a.incarnation, account, a.sessionDigest[:], a.epoch, a.revision, presenceCataloguePurpose, digest[:], now, deadline); e != nil {
			return e
		}
		out = presenceCataloguePrepared{Handle: handle, ExpiresAt: deadline, Intent: in}
		return nil
	})
	if e != nil {
		return presenceCataloguePrepared{}, e
	}
	return out, nil
}

// No alternate admin writer. Exact intent and prepared authority are bound by
// shared real password/TOTP admission, durable throttle/replay/audit; no bool
// or externally supplied callback. Success only after actual transaction commit.
func (s *Service) applyPresenceCatalogueReview(parent context.Context, account int64, sessionHash []byte, handle, password, code string, in presenceCatalogueIntent) (freshOwnerResult, error) {
	return s.applyPresenceCatalogueReviewBound(parent, account, sessionHash, "", handle, password, code, in)
}
func (s *Service) applyPresenceCatalogueReviewBound(parent context.Context, account int64, sessionHash []byte, expectedScope, handle, password, code string, in presenceCatalogueIntent) (freshOwnerResult, error) {
	digest, valid := presenceCatalogueDigest(in)
	if !valid || !validToken(handle) {
		return freshOwnerObsolete, presence.ErrInvalid
	}
	return s.runFreshOwnerAction(parent, account, sessionHash, freshOwnerPresenceCatalogue, password, code, func(ctx context.Context, tx freshOwnerQueryer, a freshOwnerAuthority) (*freshOwnerBoundAction, error) {
		if expectedScope != "" && expectedScope != a.scope {
			return nil, nil
		}
		old, e := lockPresenceCatalogueReview(ctx, tx, in)
		if errors.Is(e, presence.ErrConflict) || errors.Is(e, presence.ErrCapacity) {
			return nil, nil
		}
		if e != nil {
			return nil, e
		}
		var scope, inc, purpose, state string
		var actor, epoch, revision int64
		var session, stored []byte
		var issued, deadline time.Time
		e = tx.QueryRow(ctx, `SELECT server_scope::text,incarnation::text,actor_id,session_hash,session_epoch,authority_revision,purpose,intent_hash,issued_at,expires_at,state FROM phara_presence_review_catalog_actions WHERE challenge_hash=$1 FOR UPDATE`, hashToken(handle)).Scan(&scope, &inc, &actor, &session, &epoch, &revision, &purpose, &stored, &issued, &deadline, &state)
		if errors.Is(e, pgx.ErrNoRows) {
			return nil, nil
		}
		if e != nil {
			return nil, e
		}
		if scope != a.scope || inc != a.incarnation || actor != a.id || epoch != a.epoch || revision != a.revision || purpose != presenceCataloguePurpose || state != "prepared" || !bytes.Equal(session, a.sessionDigest[:]) || !bytes.Equal(stored, digest[:]) {
			return nil, nil
		}
		return &freshOwnerBoundAction{issued: issued, deadline: deadline, apply: func(ctx context.Context, tx pgx.Tx, _ time.Time) error {
			marked, e := tx.Exec(ctx, `UPDATE phara_presence_review_catalog_actions SET state='consumed' WHERE challenge_hash=$1 AND state='prepared'`, hashToken(handle))
			if e != nil {
				return e
			}
			if marked.RowsAffected() != 1 {
				return presence.ErrConflict
			}
			if old.ID == in.ID && old.Name == in.Name && old.Emoji == in.Emoji && old.Enabled == in.Enabled {
				return nil
			}
			if old.ID == "" {
				_, e = tx.Exec(ctx, `INSERT INTO phara_presence_review_templates(id,name,emoji,enabled,version) VALUES($1::uuid,$2,$3,$4,1)`, in.ID, in.Name, in.Emoji, in.Enabled)
			} else {
				var tagRows int64
				tag, err := tx.Exec(ctx, `UPDATE phara_presence_review_templates SET name=$2,emoji=$3,enabled=$4,version=version+1 WHERE id=$1::uuid AND version=$5`, in.ID, in.Name, in.Emoji, in.Enabled, old.Version)
				e = err
				tagRows = tag.RowsAffected()
				if e == nil && tagRows != 1 {
					return presence.ErrConflict
				}
			}
			if e != nil {
				return e
			}
			tag, e := tx.Exec(ctx, `UPDATE phara_presence_review_catalog SET version=version+1 WHERE singleton AND version=$1`, in.ExpectedCatalogue)
			if e != nil {
				return e
			}
			if tag.RowsAffected() != 1 {
				return presence.ErrConflict
			}
			return nil
		}}, nil
	})
}

// Optional explicit cancel under actual current admin+MFA identity. No OTP
// consumed or catalogue changed; old role/session/incarnation is already denied.
func (s *Service) cancelPresenceCatalogueReview(parent context.Context, account int64, sessionHash []byte, handle string) error {
	return s.cancelPresenceCatalogueReviewBound(parent, account, sessionHash, "", handle)
}
func (s *Service) cancelPresenceCatalogueReviewBound(parent context.Context, account int64, sessionHash []byte, scope, handle string) error {
	if !validToken(handle) {
		return presence.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(parent, freshOwnerWorkTimeout)
	defer cancel()
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		f, e := s.lockFreshOwnerIdentityForPurpose(ctx, tx, account, sessionHash, false, freshOwnerPresenceCatalogue)
		if e != nil {
			return e
		}
		a := f.authority
		if scope != "" && scope != a.scope {
			return presence.ErrDenied
		}
		tag, e := tx.Exec(ctx, `UPDATE phara_presence_review_catalog_actions SET state='invalidated' WHERE challenge_hash=$1 AND server_scope=$2::uuid AND incarnation=$3::uuid AND actor_id=$4 AND session_hash=$5 AND session_epoch=$6 AND authority_revision=$7 AND purpose=$8 AND state='prepared'`, hashToken(handle), a.scope, a.incarnation, a.id, a.sessionDigest[:], a.epoch, a.revision, presenceCataloguePurpose)
		if e != nil {
			return e
		}
		if tag.RowsAffected() != 1 {
			return presence.ErrDenied
		}
		return nil
	})
}
