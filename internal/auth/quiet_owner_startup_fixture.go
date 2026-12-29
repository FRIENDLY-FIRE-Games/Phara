//go:build phara_quiet_hours_fixture

package auth

// Explicitly tagged hosted synthetic startup seam only. The ordinary binary
// has neither this exported method nor activity endpoint. It uses the actual
// ordinary owner route and current-session credential verifier, plus a
// same-owner-transaction durable generation marker. No real ring/media call,
// independent service dispatch, runtime schema creation, production flag,
// registered migration or global audible-cancellation claim.
import (
	"bytes"
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/gorilla/websocket"
	"github.com/jackc/pgx/v5"
	"phara/internal/platform"
)

const QuietStartupFixturePassword = "startup fixture-only password!"
const QuietStartupFixtureAdmin = "quiet-startup-admin@example.test"
const QuietStartupFixtureMember = "quiet-startup-member@example.test"
const QuietStartupActivityRoute = "/fixture/quiet-startup-activity"
const quietStartupFixtureSchema = 67 // reviewed fixture base only, never a release migration

func (s *Service) quietStartupIsolated(address string) bool {
	if s == nil || s.db == nil || os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" || os.Getenv("PHARA_LOCAL_SYNTHETIC") != "1" || os.Getenv("PHARA_TEST_QUIET_STARTUP") != "1" {
		return false
	}
	cfg := s.db.Config().ConnConfig
	host, rawPort, e := net.SplitHostPort(address)
	port, pe := strconv.Atoi(rawPort)
	return e == nil && pe == nil && host == "127.0.0.1" && port >= 1024 && port <= 65535 && s.origin == "http://"+address && cfg.Host == "127.0.0.1" && cfg.Database == "phara_quiet_startup_fixture" && len(cfg.Fallbacks) == 0
}
func QuietStartupFixtureCode(step int64) string { return totpCode(bytes.Repeat([]byte{79}, 20), step) }

// Seed only the disposable fixture, using actual login hash/AEAD primitives;
// the test then authenticates through actual ordinary login/TOTP HTTP routes.
func (s *Service) SeedQuietStartupFixture(ctx context.Context, address string) (int64, int64, error) {
	if !s.quietStartupIsolated(address) {
		return 0, 0, errQuietOwnerUnavailable
	}
	hash, e := newPassword(QuietStartupFixturePassword)
	if e != nil {
		return 0, 0, e
	}
	defer clear(hash)
	secret := bytes.Repeat([]byte{79}, 20)
	defer clear(secret)
	sealed := s.secrets.Seal(nil, nil, secret, []byte(QuietStartupFixtureAdmin))
	defer clear(sealed)
	var admin, member int64
	e = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var empty bool
		if e := tx.QueryRow(ctx, `SELECT NOT EXISTS(SELECT 1 FROM phara_accounts)`).Scan(&empty); e != nil {
			return e
		}
		if !empty {
			return errQuietOwnerUnavailable
		}
		if e := tx.QueryRow(ctx, `INSERT INTO phara_accounts(email,activated_at,totp_secret,password_hash,is_first_admin) VALUES($1,$2,$3,$4,true) RETURNING id`, QuietStartupFixtureAdmin, s.now(), sealed, hash).Scan(&admin); e != nil {
			return e
		}
		return tx.QueryRow(ctx, `INSERT INTO phara_accounts(email,activated_at,totp_secret,password_hash) VALUES($1,$2,'',$3) RETURNING id`, QuietStartupFixtureMember, s.now(), hash).Scan(&member)
	})
	return admin, member, e
}

func (s *Service) RegisterQuietStartupFixture(ctx context.Context, mux *http.ServeMux, address string) error {
	if !s.quietStartupIsolated(address) || mux == nil {
		return errQuietOwnerUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var owner bool
	e := s.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relname='phara_fixture_quiet_activity_generation' AND c.relkind='r' AND c.relowner=(SELECT oid FROM pg_roles WHERE rolname=current_user) AND c.oid=to_regclass(c.relname))`).Scan(&owner)
	if e != nil || !owner {
		return errQuietOwnerUnavailable
	}
	var generation, policyVersion, actualVersion int64
	e = s.db.QueryRow(ctx, `SELECT g.generation,g.policy_version,p.version FROM phara_fixture_quiet_activity_generation g CROSS JOIN phara_draft_notification_quiet_policy p WHERE g.singleton AND p.singleton`).Scan(&generation, &policyVersion, &actualVersion)
	if e != nil || generation <= 0 || policyVersion != actualVersion {
		return errQuietOwnerUnavailable
	}
	// The fence writes in the exact existing owner transaction after the policy
	// CAS and before commit/audit. This is a local durable activity generation,
	// not an independent-service delivery acknowledgement.
	fence := func(ctx context.Context, tx pgx.Tx, next int64) error {
		row, e := tx.Exec(ctx, `UPDATE phara_fixture_quiet_activity_generation SET generation=generation+1,policy_version=$1 WHERE singleton AND policy_version=$1-1`, next)
		if e != nil {
			return e
		}
		if row.RowsAffected() != 1 {
			return draftQuietConflict
		}
		return nil
	}
	candidate, e := s.quietOwnerCandidate(ctx, quietOwnerGate{enabled: true, exactSchema: quietStartupFixtureSchema, commitFence: fence})
	if e != nil || candidate == nil {
		return errQuietOwnerUnavailable
	}
	// Only exact methods and candidate routes, not a broad mount. All candidate
	// security checks remain the actual same-origin/current account handlers.
	mux.Handle("GET "+draftQuietAdminRoute, candidate)
	mux.Handle("POST "+draftQuietStepPrepare, candidate)
	mux.Handle("POST "+draftQuietStepApply, candidate)
	mux.HandleFunc("GET "+QuietStartupActivityRoute, s.quietStartupActivity)
	return nil
}

type quietStartupFrame struct {
	Type       string `json:"type"`
	Generation int64  `json:"generation,omitempty"`
}

func (s *Service) quietStartupActivitySnapshot(parent context.Context, account int64, sessionHash []byte) (int64, bool, error) {
	ctx, cancel := context.WithTimeout(parent, 500*time.Millisecond)
	defer cancel()
	var generation int64
	var clear bool
	e := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var id int64
		e := tx.QueryRow(ctx, `SELECT a.id FROM phara_accounts a JOIN phara_web_sessions w ON w.account_id=a.id WHERE a.id=$1 AND w.token_hash=$2 AND w.expires_at>$3 AND a.activated_at IS NOT NULL AND NOT EXISTS(SELECT 1 FROM phara_service_accounts sa WHERE sa.account_id=a.id) FOR UPDATE OF a FOR SHARE OF w`, account, sessionHash, s.now().UTC()).Scan(&id)
		if e != nil {
			return e
		}
		var current draftQuietPolicy
		e = tx.QueryRow(ctx, `SELECT version,mandatory,enabled,zone,start_minute,end_minute FROM phara_draft_notification_quiet_policy WHERE singleton FOR SHARE`).Scan(&current.Version, &current.Mandatory, &current.Schedule.Enabled, &current.Schedule.Zone, &current.Schedule.Start, &current.Schedule.End)
		if e != nil {
			return e
		}
		var own bool
		// This targeted startup proof intentionally has no personal override.
		// Never substitute its reduced policy reader for full recipient projection.
		if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM phara_draft_notification_quiet_preferences WHERE account_id=$1)`, id).Scan(&own); e != nil {
			return e
		}
		if own {
			return draftQuietInvalid
		}
		var version int64
		e = tx.QueryRow(ctx, `SELECT generation,policy_version FROM phara_fixture_quiet_activity_generation WHERE singleton FOR SHARE`).Scan(&generation, &version)
		if e != nil {
			return e
		}
		if generation <= 0 || version != current.Version {
			return draftQuietInvalid
		}
		quiet, e := current.Schedule.quietAt(s.now().UTC())
		if e != nil {
			return e
		}
		clear = !quiet
		return nil
	})
	return generation, clear, e
}

func (s *Service) quietStartupActivity(w http.ResponseWriter, r *http.Request) {
	if r.URL.RawQuery != "" || r.URL.ForceQuery || len(r.Header.Values("Origin")) != 1 || r.Header.Get("Origin") != s.origin {
		respond(w, 403, map[string]string{"error": "origin"})
		return
	}
	actor, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	session := hashToken(s.cookieToken(r, "phara_session"))
	generation, _, e := s.quietStartupActivitySnapshot(r.Context(), actor.ID, session)
	if errors.Is(e, pgx.ErrNoRows) {
		invalidCredentials(w)
		return
	}
	if e != nil {
		respond(w, 503, map[string]string{"error": "unavailable"})
		return
	}
	// One loopback synthetic WS only. The generation is pinned to this
	// connection; a client cannot guess a new generation and reuse old socket.
	up := websocket.Upgrader{CheckOrigin: func(req *http.Request) bool {
		return len(req.Header.Values("Origin")) == 1 && req.Header.Get("Origin") == s.origin
	}}
	sock, e := up.Upgrade(w, r, nil)
	if e != nil {
		return
	}
	defer sock.Close()
	sock.SetReadLimit(256)
	send := func(x quietStartupFrame) bool {
		_ = sock.SetWriteDeadline(time.Now().Add(500 * time.Millisecond))
		return sock.WriteJSON(x) == nil
	}
	if !send(quietStartupFrame{Type: "ready", Generation: generation}) {
		return
	}
	for {
		_ = sock.SetReadDeadline(time.Now().Add(15 * time.Second))
		kind, raw, e := sock.ReadMessage()
		if e != nil {
			return
		}
		var in quietStartupFrame
		if kind != websocket.TextMessage || !platform.DecodeStrictJSON(raw, &in) || in.Type != "probe" || in.Generation != generation {
			if !send(quietStartupFrame{Type: "denied"}) {
				return
			}
			continue
		}
		current, clear, e := s.quietStartupActivitySnapshot(r.Context(), actor.ID, session)
		if e != nil || !clear || current != generation {
			if !send(quietStartupFrame{Type: "denied"}) {
				return
			}
			if errors.Is(e, pgx.ErrNoRows) {
				return
			}
			continue
		}
		// A synthetic marker, not actual delivery. Its authorization is
		// linearized with the owner snapshot, not with physical WS visibility.
		if !send(quietStartupFrame{Type: "activity", Generation: generation}) {
			return
		}
	}
}
