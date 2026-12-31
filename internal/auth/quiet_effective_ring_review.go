package auth

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"phara/internal/platform"
	"phara/internal/presence"
)

// Actual owner-only ring authority for the effective revision protocol. Existing
// Messenger current sender/recipient membership, legacy DND and ignore must
// independently be checked around reserve, consume and local one-use claim.
// This does not register a route or start the provider. It must not be used by
// legacy quiet-only fixtures or a browser. Snapshot carries only generations.
func effectiveRingOwnerAllows(mode presence.Mode, quiet bool) bool {
	if quiet {
		return false
	}
	return mode == presence.Available || mode == presence.ManualAway
}

// A consume receipt is useful for at most one second. Refuse an ordinary
// wall-clock transition into quiet anywhere during that bounded window;
// mutations are independently invalidated by the effective generation fence.
func effectiveRingQuietWindow(schedule draftQuietSchedule, now time.Time) (bool, error) {
	current, e := schedule.quietAt(now)
	if e != nil {
		return false, e
	}
	end, e := schedule.quietAt(now.Add(time.Second))
	if e != nil {
		return false, e
	}
	return current || end, nil
}

func (s *Service) decideEffectiveRingPermit(ctx context.Context, q platform.QuietPermitRequest, cap platform.Capability) (platform.QuietPermitReceipt, bool, error) {
	var out platform.QuietPermitReceipt
	accepted := false
	if s == nil || s.db == nil || s.effectiveFenceReview == nil || q.Scope != cap.ServerScope || q.RecipientID != cap.Subject || q.SessionID != cap.SessionID || q.SessionEpoch != cap.SessionEpoch || !cap.Has("messenger:access") {
		return out, false, errEffectiveFence
	}
	binding := *s.effectiveFenceReview
	if binding.scope != q.Scope || binding.incarnation != q.Incarnation {
		return out, false, errEffectiveFence
	}
	e := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if e := effectiveBindingValid(ctx, tx, binding); e != nil {
			return e
		}
		// Match reviewed scope -> account/current human session -> policy -> fence
		// lock order. Aggregate revision invalidates administrator role ABA.
		var epoch, revision int64
		var expires time.Time
		var admin bool
		e := tx.QueryRow(ctx, `SELECT w.platform_session_epoch,w.expires_at,a.is_first_admin AND w.mfa_verified FROM phara_accounts a JOIN phara_web_sessions w ON w.account_id=a.id WHERE a.id=$1 AND w.platform_session_id=$2::uuid AND a.activated_at IS NOT NULL AND NOT EXISTS(SELECT 1 FROM phara_service_accounts sa WHERE sa.account_id=a.id) FOR UPDATE OF a FOR SHARE OF w`, cap.Subject, cap.SessionID).Scan(&epoch, &expires, &admin)
		if e != nil {
			return e
		}
		if epoch != cap.SessionEpoch || admin != cap.Has("platform:admin") || expires.Unix() < cap.ExpiresAt {
			return pgx.ErrNoRows
		}
		e = tx.QueryRow(ctx, `SELECT version FROM phara_platform_aggregate_versions WHERE aggregate_id='account:'||$1::bigint::text FOR SHARE`, cap.Subject).Scan(&revision)
		if e != nil {
			return e
		}
		if revision <= 0 {
			return draftQuietInvalid
		}
		// A real ring does not borrow text mention preferences. Existing call-only
		// DND, ignore and membership are rechecked by the writer; this owner
		// authority independently denies on persisted account DND and quiet hours.
		intent := presence.NotificationIntent{Scope: q.Scope, Incarnation: q.Incarnation, Recipient: cap.Subject}
		quiet, e := lockNotificationQuietReviewMode(ctx, tx, intent, true)
		if e != nil {
			return e
		}
		var mode presence.Mode
		var availability int64
		if e = tx.QueryRow(ctx, `SELECT mode,availability_revision FROM phara_presence_review_choices WHERE account_id=$1 FOR SHARE`, cap.Subject).Scan(&mode, &availability); e != nil {
			return e
		}
		g, e := lockEffectiveGlobalActual(ctx, tx)
		if e != nil {
			return e
		}
		mappedGlobal, e := lockEffectiveFenceGlobal(ctx, tx, binding, false)
		if e != nil || !effectiveGlobalSame(g, mappedGlobal) {
			return errEffectiveFence
		}
		r, e := lockEffectiveRecipientActual(ctx, tx, cap.Subject)
		if e != nil {
			return e
		}
		mappedRecipient, e := lockEffectiveFenceRecipient(ctx, tx, binding, cap.Subject, false)
		if e != nil || !effectiveRecipientSame(r, mappedRecipient) || mappedRecipient.generation <= 0 || g.prefs <= 0 || r.prefs <= 0 || quiet.global != g.quiet || quiet.personal != r.quiet || availability != r.availability {
			return errEffectiveFence
		}
		global, ownGeneration := mappedGlobal.generation, mappedRecipient.generation
		if global <= 0 {
			return errEffectiveFence
		}
		effective := quiet.effective
		clock := func() (time.Time, error) {
			var now time.Time
			e := tx.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&now)
			if e != nil {
				return now, e
			}
			if !expires.After(now) || cap.ExpiresAt <= now.Unix() || !q.Valid(binding.scope, binding.incarnation, now) {
				return now, pgx.ErrNoRows
			}
			return now.UTC(), nil
		}
		now, e := clock()
		if e != nil {
			return e
		}
		dispatch := q.QuietPermitDispatch
		if q.Operation == platform.QuietPermitSnapshot {
			dispatch.GlobalGeneration = global
			dispatch.OwnGeneration = ownGeneration
			accepted = true
		} else {
			quiet, e := effectiveRingQuietWindow(effective, now)
			if e != nil {
				return e
			}
			current := q.GlobalGeneration == global && q.OwnGeneration == ownGeneration
			if q.Operation == platform.QuietPermitReserve {
				state := "reserved"
				var terminal *time.Time
				if !effectiveRingOwnerAllows(mode, quiet) || !current {
					state = "denied"
					terminal = &now
				}
				tag, e := tx.Exec(ctx, `INSERT INTO phara_draft_quiet_durable_permits(dispatch_id,server_scope,incarnation,recipient_id,session_id,session_epoch,authority_revision,connection_id,instance_id,lease_id,global_generation,own_generation,created_at,expires_at,state,terminal_at) VALUES($1::uuid,$2::uuid,$3::uuid,$4,$5::uuid,$6,$7,$8::uuid,$9::uuid,$10::uuid,$11,$12,$13,$14,$15,$16) ON CONFLICT DO NOTHING`, q.DispatchID, q.Scope, q.Incarnation, cap.Subject, cap.SessionID, epoch, revision, q.ConnectionID, q.InstanceID, q.LeaseID, q.GlobalGeneration, q.OwnGeneration, now, now.Add(time.Second), state, terminal)
				if e != nil {
					return e
				}
				accepted = state == "reserved" && tag.RowsAffected() == 1
			} else {
				var scope, incarnation, session, connection, instance, lease, state string
				var recipient, oldEpoch, oldRevision, oldGlobal, oldOwn int64
				var created, deadline time.Time
				e = tx.QueryRow(ctx, `SELECT server_scope::text,incarnation::text,recipient_id,session_id::text,session_epoch,authority_revision,connection_id::text,instance_id::text,lease_id::text,global_generation,own_generation,created_at,expires_at,state FROM phara_draft_quiet_durable_permits WHERE dispatch_id=$1::uuid FOR UPDATE`, q.DispatchID).Scan(&scope, &incarnation, &recipient, &session, &oldEpoch, &oldRevision, &connection, &instance, &lease, &oldGlobal, &oldOwn, &created, &deadline, &state)
				if errors.Is(e, pgx.ErrNoRows) {
					return nil
				}
				if e != nil {
					return e
				}
				if scope != q.Scope || incarnation != q.Incarnation || recipient != cap.Subject || session != cap.SessionID || oldEpoch != epoch || connection != q.ConnectionID || instance != q.InstanceID || lease != q.LeaseID || oldGlobal != q.GlobalGeneration || oldOwn != q.OwnGeneration || state != "reserved" {
					return nil
				}
				now, e = clock()
				if e != nil {
					return e
				}
				quiet, e = effectiveRingQuietWindow(effective, now)
				if e != nil {
					return e
				}
				terminal := "denied"
				if current && effectiveRingOwnerAllows(mode, quiet) && revision == oldRevision && !now.Before(created) && now.Before(deadline) {
					terminal = "consumed"
				}
				tag, e := tx.Exec(ctx, `UPDATE phara_draft_quiet_durable_permits SET state=$2,terminal_at=$3 WHERE dispatch_id=$1::uuid AND state='reserved'`, q.DispatchID, terminal, now)
				if e != nil {
					return e
				}
				if tag.RowsAffected() != 1 {
					return draftQuietConflict
				}
				accepted = terminal == "consumed"
			}
		}
		if accepted {
			out = platform.QuietPermitReceipt{Version: 1, Source: "identity-owner", Audience: "messenger", Scope: q.Scope, Incarnation: q.Incarnation, RequestID: q.RequestID, Operation: q.Operation, QuietPermitTarget: q.QuietPermitTarget, QuietPermitDispatch: dispatch, AuthorityRevision: revision, ObservedAt: now}
		}
		return nil
	})
	if e != nil {
		return platform.QuietPermitReceipt{}, false, e
	}
	return out, accepted, nil
}

const ownerEffectiveRingPath = "/internal/presence-review/v1/ring-permit"

// Dedicated directional HMAC + same private mTLS peer. No browser auth or
// forwarded client identity; the exact signed recipient ticket is in the
// bounded private request. Full manifest/lifecycle readiness still blocks all.
func (o *ownerPresenceProductionReview) effectiveRingPermitHandler(ctx context.Context, w http.ResponseWriter, r *http.Request) {
	if o == nil || r == nil || r.URL == nil || !ownerPresenceProductionConfigValid(o.config) || !ownerPresencePrivatePeer(r, o.config.PeerSPKI) || r.Host != o.config.PrivateHost || r.Method != http.MethodPost || r.URL.Path != ownerEffectiveRingPath || r.URL.RawPath != "" || r.URL.RawQuery != "" || r.URL.ForceQuery || r.URL.Fragment != "" || r.Body == nil || r.ContentLength <= 0 || r.ContentLength > platform.MaxEventBytes || len(r.TransferEncoding) != 0 || r.TLS == nil || r.TLS.Version != tls.VersionTLS13 || len(r.Header.Values("Content-Type")) != 1 || r.Header.Get("Content-Type") != "application/json" {
		http.NotFound(w, r)
		return
	}
	for _, h := range []string{"Origin", "Cookie", "Authorization", "Content-Encoding", "X-Phara-Account", "X-Forwarded-Client-Cert", "X-Client-Cert", "X-Phara-Capability", "X-Phara-Presence-Handle", "X-Phara-Review-Readiness-MAC", "X-Phara-Audience-MAC", "X-Phara-Notification-Worker-MAC", "X-Phara-Projection-MAC", "X-Phara-Socket-Current-MAC", "X-Phara-App-Current-MAC"} {
		if len(r.Header.Values(h)) != 0 {
			http.NotFound(w, r)
			return
		}
	}
	raw, e := io.ReadAll(io.LimitReader(r.Body, platform.MaxEventBytes+1))
	if e != nil || len(raw) > platform.MaxEventBytes || int64(len(raw)) != r.ContentLength {
		http.NotFound(w, r)
		return
	}
	now := time.Now()
	verifier := platform.WebhookVerifier{Scope: o.config.Scope, Keys: map[string][]byte{o.config.RingRequest.ID: o.config.RingRequest.Secret}}
	verified, e := verifier.VerifyQuietPermitRequest(r.Header, raw, now, o.config.Incarnation)
	if e != nil {
		http.NotFound(w, r)
		return
	}
	q := verified.Request()
	cap, e := o.config.Verifier.Verify(q.RecipientTicket, now)
	if e != nil || cap.Subject != q.RecipientID || cap.SessionID != q.SessionID || cap.SessionEpoch != q.SessionEpoch || !cap.Has("messenger:access") {
		http.NotFound(w, r)
		return
	}
	if !o.mentionProviderReady(ctx) {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	receipt, accepted, e := o.service.decideEffectiveRingPermit(ctx, q, cap)
	if e != nil || !accepted {
		http.NotFound(w, r)
		return
	}
	body, headers, e := o.config.RingReceipt.SignQuietPermitReceipt(receipt, q, time.Now())
	if e != nil {
		http.NotFound(w, r)
		return
	}
	for k, values := range headers {
		for _, v := range values {
			w.Header().Add(k, v)
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(body)
}
