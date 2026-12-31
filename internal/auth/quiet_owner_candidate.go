package auth

// Review-only owner route candidate. Compiled for code review and the exact
// isolated fixture, but ordinary Service.Register and production startup do
// not call the registration gate. No runtime configuration enables it.
import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"
)

const draftMandatoryQuietPurpose = "phara.settings.quiet-hours.mandatory.v1"

var draftQuietZone = regexp.MustCompile(`^(UTC|[A-Za-z][A-Za-z0-9_+-]*(/[A-Za-z][A-Za-z0-9_+-]*)+)$`)
var draftQuietConflict = errors.New("quiet-hours-conflict")
var draftQuietLocked = errors.New("quiet-hours-mandatory")
var draftQuietInvalid = errors.New("quiet-hours-invalid")

type draftQuietSchedule struct {
	Enabled bool   `json:"enabled"`
	Zone    string `json:"zone"`
	Start   int    `json:"startMinute"`
	End     int    `json:"endMinute"`
}

func draftQuietDisabled() draftQuietSchedule { return draftQuietSchedule{Zone: "UTC"} }
func (q draftQuietSchedule) valid() bool {
	if !q.Enabled {
		return q == draftQuietDisabled()
	}
	if q.Start < 0 || q.Start >= 1440 || q.End < 0 || q.End >= 1440 || q.Start == q.End || len(q.Zone) > 64 || !draftQuietZone.MatchString(q.Zone) {
		return false
	}
	_, err := time.LoadLocation(q.Zone)
	return err == nil
}

// Wall-clock rule: a spring-forward nonexistent minute never occurs; both
// occurrences of an autumn repeated minute receive the same decision.
func (q draftQuietSchedule) quietAt(now time.Time) (bool, error) {
	if !q.valid() {
		return false, draftQuietInvalid
	}
	if !q.Enabled {
		return false, nil
	}
	zone, err := time.LoadLocation(q.Zone)
	if err != nil {
		return false, err
	}
	local := now.In(zone)
	minute := local.Hour()*60 + local.Minute()
	if q.Start < q.End {
		return minute >= q.Start && minute < q.End, nil
	}
	return minute >= q.Start || minute < q.End, nil
}

type draftQuietPolicy struct {
	Version   int64              `json:"version"`
	Mandatory bool               `json:"mandatory"`
	Schedule  draftQuietSchedule `json:"schedule"`
}

// Reject duplicate and unknown keys, missing fields, any trailing JSON, and
// noncanonical values before using a request. No account/server/target in body.
func draftQuietObject(raw []byte, keys ...string) (map[string]json.RawMessage, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	first, e := d.Token()
	if e != nil || first != json.Delim('{') {
		return nil, draftQuietInvalid
	}
	allowed := map[string]bool{}
	for _, k := range keys {
		allowed[k] = true
	}
	out := map[string]json.RawMessage{}
	for d.More() {
		t, e := d.Token()
		k, ok := t.(string)
		if e != nil || !ok || !allowed[k] || out[k] != nil {
			return nil, draftQuietInvalid
		}
		var v json.RawMessage
		if d.Decode(&v) != nil {
			return nil, draftQuietInvalid
		}
		out[k] = v
	}
	end, e := d.Token()
	if e != nil || end != json.Delim('}') || len(out) != len(keys) || d.Decode(new(any)) != io.EOF {
		return nil, draftQuietInvalid
	}
	return out, nil
}

type draftMandatoryQuietIntent struct {
	ExpectedVersion   int64              `json:"expectedVersion"`
	ExpectedMandatory bool               `json:"expectedMandatory"`
	Mandatory         bool               `json:"mandatory"`
	Schedule          draftQuietSchedule `json:"schedule"`
}

func draftMandatoryQuietDigest(intent draftMandatoryQuietIntent) ([32]byte, bool) {
	// Ordinary nonmandatory defaults have their own distinct endpoint. The
	// critical action may change or relax an existing mandatory policy only.
	if intent.ExpectedVersion <= 0 || (!intent.ExpectedMandatory && !intent.Mandatory) || !intent.Schedule.valid() {
		return [32]byte{}, false
	}
	raw, err := json.Marshal(intent)
	if err != nil {
		return [32]byte{}, false
	}
	return sha256.Sum256(append([]byte(draftMandatoryQuietPurpose+"\x00"), raw...)), true
}

const draftQuietStepPrepare = "/api/auth/admin/draft/quiet-hours-mandatory/prepare"
const draftQuietStepApply = "/api/auth/admin/draft/quiet-hours-mandatory/apply"
const draftQuietStepAudit = "settings.notification-quiet-hours-mandatory"

type draftQuietPrepared struct {
	Handle    string                    `json:"handle"`
	ExpiresAt time.Time                 `json:"expiresAt"`
	Intent    draftMandatoryQuietIntent `json:"intent"`
}

func draftQuietIntentParse(raw []byte) (draftMandatoryQuietIntent, error) {
	var intent draftMandatoryQuietIntent
	obj, e := draftQuietObject(raw, "expectedVersion", "expectedMandatory", "mandatory", "schedule")
	if e != nil {
		return intent, e
	}
	for _, v := range obj {
		if bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
			return intent, draftQuietInvalid
		}
	}
	fields, e := draftQuietObject(obj["schedule"], "enabled", "zone", "startMinute", "endMinute")
	if e != nil {
		return intent, e
	}
	for _, v := range fields {
		if bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
			return intent, draftQuietInvalid
		}
	}
	if json.Unmarshal(raw, &intent) != nil {
		return intent, draftQuietInvalid
	}
	if _, ok := draftMandatoryQuietDigest(intent); !ok {
		return intent, draftQuietInvalid
	}
	return intent, nil
}

// The optional trusted fence is a same-owner-transaction write selected only
// by internal reviewed code, not browser input. It must not perform network
// I/O or emit an event; a failure rolls back policy, proof, OTP and audit.
// No normal production registration or fence caller exists in this draft.
type quietOwnerCommitFence func(context.Context, pgx.Tx, int64) error

func (s *Service) draftQuietStepUpHandler(apply bool) http.HandlerFunc {
	return s.draftQuietStepUpHandlerWithFence(apply, nil)
}

func (s *Service) draftQuietStepUpHandlerWithFence(apply bool, fence quietOwnerCommitFence) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), freshOwnerWorkTimeout)
		defer cancel()
		r = r.WithContext(ctx)
		bound := ownCurrentSessionActor(r.Header.Values("X-Phara-Account"))
		if bound == 0 || r.URL.RawQuery != "" || r.URL.ForceQuery {
			invalidCredentials(w)
			return
		}
		actor, ok := s.requireAdminAccount(w, r)
		if !ok {
			return
		}
		if actor.ID != bound {
			invalidCredentials(w)
			return
		}
		var raw json.RawMessage
		if !readJSON(w, r, &raw, 4096) {
			return
		}
		var intent draftMandatoryQuietIntent
		var handle, password, code string
		var e error
		if apply {
			obj, err := draftQuietObject(raw, "handle", "intent", "password", "code")
			if err != nil || json.Unmarshal(obj["handle"], &handle) != nil || json.Unmarshal(obj["password"], &password) != nil || json.Unmarshal(obj["code"], &code) != nil || !validToken(handle) || len(password) == 0 || len(password) > maxPasswordBytes || len(code) != 6 {
				respond(w, 400, map[string]string{"error": "request"})
				return
			}
			intent, e = draftQuietIntentParse(obj["intent"])
		} else {
			intent, e = draftQuietIntentParse(raw)
		}
		if e != nil {
			respond(w, 400, map[string]string{"error": "request"})
			return
		}
		digest, _ := draftMandatoryQuietDigest(intent)
		status := 409
		var prepared draftQuietPrepared
		sessionHash := hashToken(s.cookieToken(r, "phara_session"))
		readPolicy := func(ctx context.Context, tx freshOwnerQueryer, exclusive bool) (draftQuietPolicy, error) {
			var current draftQuietPolicy
			q := `SELECT version,mandatory,enabled,zone,start_minute,end_minute FROM phara_draft_notification_quiet_policy WHERE singleton FOR SHARE`
			if exclusive {
				q = `SELECT version,mandatory,enabled,zone,start_minute,end_minute FROM phara_draft_notification_quiet_policy WHERE singleton FOR UPDATE`
			}
			err := tx.QueryRow(ctx, q).Scan(&current.Version, &current.Mandatory, &current.Schedule.Enabled, &current.Schedule.Zone, &current.Schedule.Start, &current.Schedule.End)
			return current, err
		}
		matches := func(current draftQuietPolicy) bool {
			return current.Version == intent.ExpectedVersion && current.Mandatory == intent.ExpectedMandatory && current.Schedule.valid()
		}
		if !apply {
			e = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
				identity, e := s.lockFreshOwnerIdentity(ctx, tx, actor.ID, sessionHash, false)
				if e != nil {
					return e
				}
				authority := identity.authority
				current, e := readPolicy(ctx, tx, false)
				if e != nil {
					return e
				}
				if !matches(current) {
					return nil
				}
				now := s.now().UTC()
				if !authority.expires.After(now) {
					return pgx.ErrNoRows
				}
				var count int
				if e = tx.QueryRow(ctx, `SELECT count(*) FROM phara_draft_quiet_step_up_actions WHERE actor_id=$1 AND issued_at>$2`, authority.id, now.Add(-10*time.Minute)).Scan(&count); e != nil {
					return e
				}
				if count >= 10 {
					status = 429
					return nil
				}
				if _, e = tx.Exec(ctx, `UPDATE phara_draft_quiet_step_up_actions SET state='invalidated' WHERE actor_id=$1 AND state='prepared'`, authority.id); e != nil {
					return e
				}
				token, hash := newToken()
				deadline := now.Add(freshOwnerActionTTL)
				_, e = tx.Exec(ctx, `INSERT INTO phara_draft_quiet_step_up_actions(challenge_hash,server_scope,actor_id,session_hash,session_epoch,authority_revision,purpose,intent_hash,issued_at,expires_at,state) VALUES($1,$2::uuid,$3,$4,$5,$6,$7,$8,$9,$10,'prepared')`, hash, authority.scope, authority.id, authority.sessionDigest[:], authority.epoch, authority.revision, draftMandatoryQuietPurpose, digest[:], now, deadline)
				if e != nil {
					return e
				}
				prepared = draftQuietPrepared{token, deadline, intent}
				status = 200
				return nil
			})
		} else {
			var result freshOwnerResult
			result, e = s.runFreshOwnerAction(ctx, actor.ID, sessionHash, freshOwnerMandatoryQuiet, password, code, func(ctx context.Context, tx freshOwnerQueryer, authority freshOwnerAuthority) (*freshOwnerBoundAction, error) {
				// Binder only locks/validates exact current policy and prepared
				// envelope. All writes are in the server-owned apply callback,
				// invoked exclusively after real fresh credentials are accepted.
				current, e := readPolicy(ctx, tx, true)
				if e != nil {
					return nil, e
				}
				if !matches(current) {
					return nil, nil
				}
				var actionScope, purpose, state string
				var owner, epoch, revision int64
				var session, actionDigest []byte
				var issued, deadline time.Time
				e = tx.QueryRow(ctx, `SELECT server_scope::text,actor_id,session_hash,session_epoch,authority_revision,purpose,intent_hash,issued_at,expires_at,state FROM phara_draft_quiet_step_up_actions WHERE challenge_hash=$1 FOR UPDATE`, hashToken(handle)).Scan(&actionScope, &owner, &session, &epoch, &revision, &purpose, &actionDigest, &issued, &deadline, &state)
				if errors.Is(e, pgx.ErrNoRows) {
					return nil, nil
				}
				if e != nil {
					return nil, e
				}
				if actionScope != authority.scope || owner != authority.id || !bytes.Equal(session, authority.sessionDigest[:]) || epoch != authority.epoch || revision != authority.revision || purpose != draftMandatoryQuietPurpose || !bytes.Equal(actionDigest, digest[:]) || state != "prepared" {
					return nil, nil
				}
				return &freshOwnerBoundAction{issued: issued, deadline: deadline, apply: func(ctx context.Context, tx pgx.Tx, _ time.Time) error {
					marked, e := tx.Exec(ctx, `UPDATE phara_draft_quiet_step_up_actions SET state='consumed' WHERE challenge_hash=$1 AND state='prepared'`, hashToken(handle))
					if e != nil {
						return e
					}
					if marked.RowsAffected() != 1 {
						return draftQuietConflict
					}
					changed, e := tx.Exec(ctx, `UPDATE phara_draft_notification_quiet_policy SET version=version+1,mandatory=$1,enabled=$2,zone=$3,start_minute=$4,end_minute=$5 WHERE singleton AND version=$6 AND mandatory=$7`, intent.Mandatory, intent.Schedule.Enabled, intent.Schedule.Zone, intent.Schedule.Start, intent.Schedule.End, intent.ExpectedVersion, intent.ExpectedMandatory)
					if e != nil {
						return e
					}
					if changed.RowsAffected() != 1 {
						return draftQuietConflict
					}
					if s.effectiveFenceReview != nil {
						return s.recordEffectiveFence(ctx, tx, s.effectiveFenceReview.incarnation, 0, effectiveQuietGlobal, intent.ExpectedVersion+1)
					}
					if e := s.recordEffectiveFence(ctx, tx, "", 0, effectiveQuietGlobal, intent.ExpectedVersion+1); e != nil {
						return e
					}
					if fence != nil {
						return fence(ctx, tx, intent.ExpectedVersion+1)
					}
					return nil
				}}, nil
			})
			switch result {
			case freshOwnerDenied:
				status = 401
			case freshOwnerRateLimited:
				status = 429
			case freshOwnerCommitted:
				status = 204
			}
		}
		if errors.Is(e, pgx.ErrNoRows) {
			invalidCredentials(w)
			return
		}
		if errors.Is(e, errFreshOwnerAdmin) {
			forbiddenAdmin(w)
			return
		}
		if e != nil {
			internalError(w, e)
			return
		}
		switch status {
		case 200:
			respond(w, 200, prepared)
		case 204:
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.WriteHeader(204)
		case 401:
			invalidCredentials(w)
		case 429:
			limited(w)
		default:
			respond(w, 409, map[string]string{"error": "quiet-step-up-obsolete"})
		}
	}
}

// The candidate is never called by production startup. A future release must
// independently bind a signed, registered migration and reviewed image to this
// exact schema before invoking the gate; it must NOT take a schema number from
// an environment variable or infer one from the DB. The only current caller
// passes the disposable fixture's compiled schema version explicitly.
type quietOwnerGate struct {
	enabled     bool
	exactSchema int
	commitFence quietOwnerCommitFence
}

var errQuietOwnerUnavailable = errors.New("quiet owner migration/owner unavailable")

const draftQuietAdminRoute = "/api/auth/admin/notification-quiet-hours-default"

// Registration is all-or-nothing. OFF returns before touching DB or mux. ON
// checks the exact ledger, owner boundary, table identity and accessible
// columns before constructing handlers. No fallback to a reader or runtime
// schema creation. Production integration must treat any error as fatal at
// startup, not continue serving with an inconsistent capability.
func (s *Service) quietOwnerCandidate(ctx context.Context, gate quietOwnerGate) (*http.ServeMux, error) {
	if !gate.enabled {
		return nil, nil
	}
	if gate.exactSchema <= 0 || s.db == nil {
		return nil, errQuietOwnerUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, freshOwnerWorkTimeout)
	defer cancel()
	var version int
	var owner bool
	err := s.db.QueryRow(ctx, `SELECT COALESCE(max(version),0) FROM phara_schema_migrations`).Scan(&version)
	if err != nil || version != gate.exactSchema {
		return nil, errQuietOwnerUnavailable
	}
	err = s.db.QueryRow(ctx, `SELECT count(*)=2 AND COALESCE(bool_and(c.relowner=(SELECT oid FROM pg_roles WHERE rolname=current_user) AND c.relkind='r' AND c.oid=to_regclass(c.relname)),false)
 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relname IN ('phara_draft_notification_quiet_policy','phara_draft_quiet_step_up_actions')`).Scan(&owner)
	if err != nil || !owner {
		return nil, errQuietOwnerUnavailable
	}
	var p draftQuietPolicy
	err = s.db.QueryRow(ctx, `SELECT version,mandatory,enabled,zone,start_minute,end_minute FROM phara_draft_notification_quiet_policy WHERE singleton`).Scan(&p.Version, &p.Mandatory, &p.Schedule.Enabled, &p.Schedule.Zone, &p.Schedule.Start, &p.Schedule.End)
	if err != nil || p.Version <= 0 || !p.Schedule.valid() {
		return nil, errQuietOwnerUnavailable
	}
	// Query parsing/type identity is a readiness sanity check, not a substitute
	// for the approved DDL manifest. No secret rows are read or returned.
	rows, err := s.db.Query(ctx, `SELECT challenge_hash,server_scope,actor_id,session_hash,session_epoch,authority_revision,purpose,intent_hash,issued_at,expires_at,state FROM phara_draft_quiet_step_up_actions WHERE false`)
	if err != nil {
		return nil, errQuietOwnerUnavailable
	}
	rows.Close()
	if rows.Err() != nil {
		return nil, errQuietOwnerUnavailable
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+draftQuietStepPrepare, s.sameOrigin(s.draftQuietStepUpHandler(false)))
	mux.HandleFunc("POST "+draftQuietStepApply, s.sameOrigin(s.draftQuietStepUpHandlerWithFence(true, gate.commitFence)))
	mux.HandleFunc("GET "+draftQuietAdminRoute, s.quietOwnerReadPolicy)
	return mux, nil
}

func (s *Service) quietOwnerReadPolicy(w http.ResponseWriter, r *http.Request) {
	// Browser GET normally omits Origin; reject any supplied nonexact origin,
	// and require the account-bound non-simple header. Never advertise CORS.
	origins := r.Header.Values("Origin")
	if len(origins) > 0 && (len(origins) != 1 || origins[0] != s.origin) {
		respond(w, 403, map[string]string{"error": "origin"})
		return
	}
	bound := ownCurrentSessionActor(r.Header.Values("X-Phara-Account"))
	if bound == 0 || r.URL.RawQuery != "" || r.URL.ForceQuery {
		invalidCredentials(w)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), freshOwnerWorkTimeout)
	defer cancel()
	r = r.WithContext(ctx)
	actor, ok := s.requireAdminAccount(w, r)
	if !ok {
		return
	}
	if actor.ID != bound {
		invalidCredentials(w)
		return
	}
	var p draftQuietPolicy
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		identity, e := s.lockFreshOwnerIdentity(ctx, tx, actor.ID, hashToken(s.cookieToken(r, "phara_session")), false)
		if e != nil {
			return e
		}
		e = tx.QueryRow(ctx, `SELECT version,mandatory,enabled,zone,start_minute,end_minute FROM phara_draft_notification_quiet_policy WHERE singleton FOR SHARE`).Scan(&p.Version, &p.Mandatory, &p.Schedule.Enabled, &p.Schedule.Zone, &p.Schedule.Start, &p.Schedule.End)
		if e != nil {
			return e
		}
		if !identity.authority.expires.After(s.now().UTC()) {
			return pgx.ErrNoRows
		}
		if p.Version <= 0 || !p.Schedule.valid() {
			return draftQuietInvalid
		}
		return nil
	})
	if errors.Is(err, pgx.ErrNoRows) {
		invalidCredentials(w)
		return
	}
	if errors.Is(err, errFreshOwnerAdmin) {
		forbiddenAdmin(w)
		return
	}
	if err != nil {
		internalError(w, err)
		return
	}
	respond(w, 200, p)
}
