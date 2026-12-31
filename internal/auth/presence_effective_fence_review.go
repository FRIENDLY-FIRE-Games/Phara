package auth

// Review-only effective policy invalidation. The exact d5866e durable quiet
// wire/outbox/inbox/receiver machinery carries monotonic effective sequence;
// actual quiet/DND/preferences revisions remain separate owner-private map.
// This mode is explicit and never selected by ordinary startup today.
import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"math"
	"phara/internal/platform"
	"phara/internal/presence"
	"phara/internal/quietdelivery/fencecommit"
)

type effectiveFenceBinding struct{ scope, incarnation string }
type effectiveFenceCause string

const (
	effectiveQuietGlobal         effectiveFenceCause = "quiet-global"
	effectivePreferenceGlobal    effectiveFenceCause = "preference-global"
	effectiveQuietRecipient      effectiveFenceCause = "quiet-recipient"
	effectiveAvailability        effectiveFenceCause = "availability"
	effectivePreferenceRecipient effectiveFenceCause = "preference-recipient"
)

var errEffectiveFence = errors.New("effective owner fence unavailable or obsolete")

type effectiveGlobalRevisions struct{ quiet, prefs, generation int64 }
type effectiveRecipientRevisions struct{ quiet, availability, prefs, generation int64 }

// Read actual global revisions while rejecting conflicting policy mutations
// instead of deadlocking opposite quiet/preferences lock orders. The caller's
// own policy row/account is already locked by its authenticated CAS.
func lockEffectiveGlobalActual(ctx context.Context, tx pgx.Tx) (effectiveGlobalRevisions, error) {
	var g effectiveGlobalRevisions
	if e := tx.QueryRow(ctx, `SELECT version FROM phara_draft_notification_quiet_policy WHERE singleton FOR SHARE NOWAIT`).Scan(&g.quiet); e != nil {
		return g, errEffectiveFence
	}
	if e := tx.QueryRow(ctx, `SELECT version FROM phara_presence_review_notification_policy WHERE singleton FOR SHARE NOWAIT`).Scan(&g.prefs); e != nil || g.quiet < 1 || g.prefs < 0 {
		return g, errEffectiveFence
	}
	return g, nil
}
func lockEffectiveRecipientActual(ctx context.Context, tx pgx.Tx, account int64) (effectiveRecipientRevisions, error) {
	r := effectiveRecipientRevisions{availability: 1}
	var id int64
	if e := tx.QueryRow(ctx, `SELECT id FROM phara_accounts WHERE id=$1 AND activated_at IS NOT NULL AND NOT EXISTS(SELECT 1 FROM phara_service_accounts sa WHERE sa.account_id=$1) FOR SHARE NOWAIT`, account).Scan(&id); e != nil {
		return r, errEffectiveFence
	}
	for _, q := range []struct {
		sql  string
		dest *int64
	}{{`SELECT version FROM phara_draft_notification_quiet_preferences WHERE account_id=$1 FOR SHARE NOWAIT`, &r.quiet}, {`SELECT availability_revision FROM phara_presence_review_choices WHERE account_id=$1 FOR SHARE NOWAIT`, &r.availability}, {`SELECT version FROM phara_presence_review_notification_preferences WHERE account_id=$1 FOR SHARE NOWAIT`, &r.prefs}} {
		if e := tx.QueryRow(ctx, q.sql, account).Scan(q.dest); e != nil && !errors.Is(e, pgx.ErrNoRows) {
			return r, errEffectiveFence
		}
	}
	if r.quiet < 0 || r.availability < 1 || r.prefs < 0 {
		return r, errEffectiveFence
	}
	return r, nil
}
func effectiveBindingValid(ctx context.Context, tx pgx.Tx, b effectiveFenceBinding) error {
	var scope, inc string
	if !platform.ValidID(b.scope) || !platform.ValidID(b.incarnation) {
		return errEffectiveFence
	}
	if e := tx.QueryRow(ctx, `SELECT p.server_scope::text,e.incarnation::text FROM phara_platform_config p CROSS JOIN phara_presence_review_epoch e WHERE p.singleton AND e.singleton AND e.phase='open' FOR SHARE OF p,e NOWAIT`).Scan(&scope, &inc); e != nil || scope != b.scope || inc != b.incarnation {
		return errEffectiveFence
	}
	return nil
}
func lockEffectiveFenceGlobal(ctx context.Context, tx pgx.Tx, b effectiveFenceBinding, write bool) (effectiveGlobalRevisions, error) {
	var g effectiveGlobalRevisions
	var generation int64
	lock := " FOR SHARE NOWAIT"
	if write {
		lock = " FOR UPDATE NOWAIT"
	}
	if e := tx.QueryRow(ctx, `SELECT global_generation FROM phara_draft_quiet_fence_context WHERE singleton AND server_scope=$1::uuid AND incarnation=$2::uuid AND phase='open'`+lock, b.scope, b.incarnation).Scan(&generation); e != nil {
		return g, errEffectiveFence
	}
	if e := tx.QueryRow(ctx, `SELECT quiet_revision,preference_policy_revision,generation FROM phara_presence_review_effective_global WHERE singleton AND server_scope=$1::uuid AND incarnation=$2::uuid`+lock, b.scope, b.incarnation).Scan(&g.quiet, &g.prefs, &g.generation); e != nil || g.generation < 1 || g.generation != generation {
		return g, errEffectiveFence
	}
	return g, nil
}
func effectiveGlobalSame(a, b effectiveGlobalRevisions) bool {
	return a.quiet == b.quiet && a.prefs == b.prefs
}
func effectiveRecipientSame(a, b effectiveRecipientRevisions) bool {
	return a.quiet == b.quiet && a.availability == b.availability && a.prefs == b.prefs
}
func previousEffectiveGlobal(now effectiveGlobalRevisions, cause effectiveFenceCause, next int64) (effectiveGlobalRevisions, error) {
	old := now
	if next < 1 {
		return old, errEffectiveFence
	}
	switch cause {
	case effectiveQuietGlobal:
		if now.quiet != next || next <= 1 {
			return old, errEffectiveFence
		}
		old.quiet--
	case effectivePreferenceGlobal:
		if now.prefs != next {
			return old, errEffectiveFence
		}
		old.prefs--
	default:
		return old, errEffectiveFence
	}
	return old, nil
}
func previousEffectiveRecipient(now effectiveRecipientRevisions, cause effectiveFenceCause, next int64) (effectiveRecipientRevisions, error) {
	old := now
	if next < 1 {
		return old, errEffectiveFence
	}
	switch cause {
	case effectiveQuietRecipient:
		if now.quiet != next {
			return old, errEffectiveFence
		}
		old.quiet--
	case effectiveAvailability:
		if now.availability != next || next <= 1 {
			return old, errEffectiveFence
		}
		old.availability--
	case effectivePreferenceRecipient:
		if now.prefs != next {
			return old, errEffectiveFence
		}
		old.prefs--
	default:
		return old, errEffectiveFence
	}
	return old, nil
}

// Global fence serializes all global changes; recipient changes share the
// context and serialize exact recipient row. Existing durable receiver sees
// one monotonically advancing opaque generation, not private revisions.
func advanceEffectiveGlobalFence(ctx context.Context, tx pgx.Tx, b effectiveFenceBinding, cause effectiveFenceCause, next int64) error {
	if e := effectiveBindingValid(ctx, tx, b); e != nil {
		return e
	}
	actual, e := lockEffectiveGlobalActual(ctx, tx)
	if e != nil {
		return e
	}
	previous, e := previousEffectiveGlobal(actual, cause, next)
	if e != nil {
		return e
	}
	mapped, e := lockEffectiveFenceGlobal(ctx, tx, b, true)
	if e != nil || !effectiveGlobalSame(mapped, previous) || mapped.generation == math.MaxInt64 {
		return errEffectiveFence
	}
	generation := mapped.generation + 1
	tag, e := tx.Exec(ctx, `UPDATE phara_presence_review_effective_global SET quiet_revision=$1,preference_policy_revision=$2,generation=$3 WHERE singleton AND server_scope=$4::uuid AND incarnation=$5::uuid AND generation=$3-1`, actual.quiet, actual.prefs, generation, b.scope, b.incarnation)
	if e != nil || tag.RowsAffected() != 1 {
		return errEffectiveFence
	}
	tag, e = tx.Exec(ctx, `UPDATE phara_draft_quiet_fence_context SET global_generation=$1 WHERE singleton AND server_scope=$2::uuid AND incarnation=$3::uuid AND phase='open' AND global_generation=$1-1`, generation, b.scope, b.incarnation)
	if e != nil || tag.RowsAffected() != 1 {
		return errEffectiveFence
	}
	if _, e = fencecommit.Insert(ctx, tx, b.scope, b.incarnation, platform.QuietFenceGlobal, 0, generation); e != nil {
		return errEffectiveFence
	}
	return nil
}
func lockEffectiveFenceRecipient(ctx context.Context, tx pgx.Tx, b effectiveFenceBinding, account int64, write bool) (effectiveRecipientRevisions, error) {
	var mapped effectiveRecipientRevisions
	lock := " FOR SHARE NOWAIT"
	if write {
		lock = " FOR UPDATE NOWAIT"
	}
	var generation int64
	e := tx.QueryRow(ctx, `SELECT own_generation FROM phara_draft_quiet_fence_recipient WHERE recipient_id=$1`+lock, account).Scan(&generation)
	if e != nil && !errors.Is(e, pgx.ErrNoRows) {
		return mapped, errEffectiveFence
	}
	e = tx.QueryRow(ctx, `SELECT quiet_revision,availability_revision,preference_revision,generation FROM phara_presence_review_effective_recipient WHERE incarnation=$1::uuid AND account_id=$2`+lock, b.incarnation, account).Scan(&mapped.quiet, &mapped.availability, &mapped.prefs, &mapped.generation)
	if errors.Is(e, pgx.ErrNoRows) && generation == 0 {
		return effectiveRecipientRevisions{availability: 1}, nil
	}
	if e != nil || mapped.generation != generation {
		return mapped, errEffectiveFence
	}
	return mapped, nil
}
func advanceEffectiveRecipientFence(ctx context.Context, tx pgx.Tx, b effectiveFenceBinding, account int64, cause effectiveFenceCause, next int64) error {
	if e := effectiveBindingValid(ctx, tx, b); e != nil {
		return e
	}
	g, e := lockEffectiveGlobalActual(ctx, tx)
	if e != nil {
		return e
	}
	current, e := lockEffectiveFenceGlobal(ctx, tx, b, false)
	if e != nil || !effectiveGlobalSame(g, current) {
		return errEffectiveFence
	}
	actual, e := lockEffectiveRecipientActual(ctx, tx, account)
	if e != nil {
		return e
	}
	previous, e := previousEffectiveRecipient(actual, cause, next)
	if e != nil {
		return e
	}
	mapped, e := lockEffectiveFenceRecipient(ctx, tx, b, account, true)
	if e != nil || !effectiveRecipientSame(mapped, previous) || mapped.generation == math.MaxInt64 {
		return errEffectiveFence
	}
	generation := mapped.generation + 1
	// Existing account lock serializes owner mutations. An absent mapping can
	// only begin at exact baseline (quiet0/DND1/prefs0), not reconstruct prior
	// missing revisions after migration/recovery. Prior configured state must
	// be initialized explicitly in reviewed migration.
	tag, e := tx.Exec(ctx, `INSERT INTO phara_presence_review_effective_recipient(incarnation,account_id,quiet_revision,availability_revision,preference_revision,generation) VALUES($1::uuid,$2,$3,$4,$5,$6) ON CONFLICT(incarnation,account_id) DO UPDATE SET quiet_revision=EXCLUDED.quiet_revision,availability_revision=EXCLUDED.availability_revision,preference_revision=EXCLUDED.preference_revision,generation=EXCLUDED.generation WHERE phara_presence_review_effective_recipient.generation=EXCLUDED.generation-1`, b.incarnation, account, actual.quiet, actual.availability, actual.prefs, generation)
	if e != nil || tag.RowsAffected() != 1 {
		return errEffectiveFence
	}
	tag, e = tx.Exec(ctx, `INSERT INTO phara_draft_quiet_fence_recipient(recipient_id,own_generation) VALUES($1,$2) ON CONFLICT(recipient_id) DO UPDATE SET own_generation=EXCLUDED.own_generation WHERE phara_draft_quiet_fence_recipient.own_generation=EXCLUDED.own_generation-1`, account, generation)
	if e != nil || tag.RowsAffected() != 1 {
		return errEffectiveFence
	}
	if _, e = fencecommit.Insert(ctx, tx, b.scope, b.incarnation, platform.QuietFenceRecipient, account, generation); e != nil {
		return errEffectiveFence
	}
	return nil
}
func (s *Service) recordEffectiveFence(ctx context.Context, tx pgx.Tx, inc string, account int64, cause effectiveFenceCause, next int64) error {
	if s.effectiveFenceReview == nil {
		var absent bool
		if e := tx.QueryRow(ctx, `SELECT to_regclass('public.phara_presence_review_effective_global') IS NULL`).Scan(&absent); e != nil || !absent {
			return errEffectiveFence
		}
		return nil
	}
	b := *s.effectiveFenceReview
	if b.incarnation != inc {
		return errEffectiveFence
	}
	if account == 0 {
		return advanceEffectiveGlobalFence(ctx, tx, b, cause, next)
	}
	if account < 1 {
		return errEffectiveFence
	}
	return advanceEffectiveRecipientFence(ctx, tx, b, account, cause, next)
}

// Actual current signed permit transaction reads both effective generations
// and all exact mapped revisions. Missing/stale map cannot authorize a worker.
func (s *Service) bindEffectiveFenceRevisions(ctx context.Context, tx pgx.Tx, intent presence.NotificationIntent, rev *presence.NotificationRevision) error {
	if s.effectiveFenceReview == nil {
		var absent bool
		if e := tx.QueryRow(ctx, `SELECT to_regclass('public.phara_presence_review_effective_global') IS NULL`).Scan(&absent); e != nil || !absent {
			return errEffectiveFence
		}
		return nil
	}
	b := *s.effectiveFenceReview
	if intent.Scope != b.scope || intent.Incarnation != b.incarnation {
		return errEffectiveFence
	}
	g, e := lockEffectiveFenceGlobal(ctx, tx, b, false)
	if e != nil || g.quiet != rev.QuietGlobal || g.prefs != rev.PreferencePolicy {
		return errEffectiveFence
	}
	r, e := lockEffectiveFenceRecipient(ctx, tx, b, intent.Recipient, false)
	if e != nil || r.quiet != rev.QuietPersonal || r.availability != rev.Availability || r.prefs != rev.Preferences || r.generation <= 0 {
		return errEffectiveFence
	}
	rev.EffectiveGlobal = g.generation
	rev.EffectiveRecipient = r.generation
	return nil
}
