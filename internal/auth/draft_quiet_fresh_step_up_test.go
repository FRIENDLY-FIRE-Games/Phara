package auth

// TEST ONLY. Fresh password and TOTP are verified from the current owner DB
// using the real login admission, credential primitives, durable account-wide
// attempts and replay watermark. No login/recovery endpoint is used as reauth;
// no reusable proof, production registration, new session or login challenge.
import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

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

func (s *Service) draftQuietStepUpHandler(apply bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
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
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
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

func testDraftQuietFreshStepUp(t *testing.T, ctx context.Context, db *pgxpool.Pool) {
	t.Helper()
	schema, e := os.ReadFile("../../docs/drafts-notification-quiet-hours-step-up.sql")
	if e != nil {
		t.Fatal(e)
	}
	var schemaBefore int
	if e = db.QueryRow(ctx, `SELECT max(version) FROM phara_schema_migrations`).Scan(&schemaBefore); e != nil {
		t.Fatal(e)
	}
	// Disposable dry-run only: proposed additive DDL is transactional against
	// the exact migrated fixture; rollback leaves no table or version record.
	dry, e := db.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer dry.Rollback(ctx)
	if _, e = dry.Exec(ctx, string(schema)); e != nil {
		t.Fatal(e)
	}
	if e = dry.Rollback(ctx); e != nil {
		t.Fatal(e)
	}
	var absent bool
	if e = db.QueryRow(ctx, `SELECT to_regclass('phara_draft_quiet_step_up_actions') IS NULL`).Scan(&absent); e != nil || !absent {
		t.Fatal("draft DDL rollback not isolated", e)
	}
	if _, e = db.Exec(ctx, string(schema)); e != nil {
		t.Fatal(e)
	}
	var clock atomic.Int64
	initial := time.Unix(time.Now().Unix()/30*30+5, 0).UTC()
	clock.Store(initial.UnixNano())
	now := func() time.Time { return time.Unix(0, clock.Load()).UTC() }
	advance := func(d time.Duration) { clock.Store(now().Add(d).UnixNano()) }
	const origin = "http://127.0.0.1:18080"
	s, e := New(db, origin, base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if e != nil {
		t.Fatal(e)
	}
	s.now = now
	mux := http.NewServeMux()
	s.Register(mux)
	for _, route := range []string{draftQuietStepPrepare, draftQuietStepApply} {
		if _, p := mux.Handler(httptest.NewRequest("POST", route, nil)); p != "" {
			t.Fatal("step-up fixture reachable in normal auth mux")
		}
	}
	mux.HandleFunc("POST "+draftQuietStepPrepare, s.sameOrigin(s.draftQuietStepUpHandler(false)))
	mux.HandleFunc("POST "+draftQuietStepApply, s.sameOrigin(s.draftQuietStepUpHandler(true)))
	mux.HandleFunc("PUT "+draftQuietAdminRoute, s.sameOrigin(s.draftQuietAdmin))
	const password = "fixture-only long password!"
	hash, e := newPassword(password)
	if e != nil {
		t.Fatal(e)
	}
	var adminID int64
	var adminEmail string
	if e = db.QueryRow(ctx, `SELECT id,email FROM phara_accounts WHERE is_first_admin`).Scan(&adminID, &adminEmail); e != nil {
		t.Fatal(e)
	}
	secret := bytes.Repeat([]byte{77}, 20)
	sealed := s.secrets.Seal(nil, nil, secret, []byte(adminEmail))
	if _, e = db.Exec(ctx, `UPDATE phara_accounts SET password_hash=$2,totp_secret=$3,last_totp_step=-1,failed_attempts=0,attempts_reset_at=NULL WHERE id=$1`, adminID, hash, sealed); e != nil {
		t.Fatal(e)
	}
	var memberID int64
	memberEmail := "quiet-step-space-owner@example.test"
	memberSecret := bytes.Repeat([]byte{78}, 20)
	if e = db.QueryRow(ctx, `INSERT INTO phara_accounts(email,activated_at,totp_secret,password_hash) VALUES($1,$2,$3,$4) RETURNING id`, memberEmail, now(), s.secrets.Seal(nil, nil, memberSecret, []byte(memberEmail)), hash).Scan(&memberID); e != nil {
		t.Fatal(e)
	}
	if _, e = db.Exec(ctx, `INSERT INTO phara_spaces(name,owner_id) VALUES('quiet-step-space-owner',$1)`, memberID); e != nil {
		t.Fatal(e)
	}
	type actor struct {
		id     int64
		cookie string
	}
	call := func(method, path string, body any, who actor, originHeader string, totpCookie string, want int) *httptest.ResponseRecorder {
		t.Helper()
		raw, _ := json.Marshal(body)
		r := httptest.NewRequest(method, path, bytes.NewReader(raw))
		r.Header.Set("Content-Type", "application/json")
		if originHeader != "" {
			r.Header.Set("Origin", originHeader)
		}
		if who.id > 0 {
			r.Header.Set("X-Phara-Account", strconv.FormatInt(who.id, 10))
			r.AddCookie(&http.Cookie{Name: "phara_session", Value: who.cookie})
		}
		if totpCookie != "" {
			r.AddCookie(&http.Cookie{Name: "phara_totp", Value: totpCookie})
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s %s status=%d want=%d", method, path, w.Code, want)
		}
		return w
	}
	cookie := func(w *httptest.ResponseRecorder, name string) string {
		t.Helper()
		for _, c := range w.Result().Cookies() {
			if c.Name == name && c.Value != "" {
				return c.Value
			}
		}
		t.Fatal("expected real login cookie")
		return ""
	}
	loginStart := func(email, pw string, want int) *httptest.ResponseRecorder {
		return call("POST", "/api/auth/login", map[string]any{"email": email, "password": pw}, actor{}, origin, "", want)
	}
	loginFinish := func(challenge, code string, want int) *httptest.ResponseRecorder {
		return call("POST", "/api/auth/totp", map[string]string{"code": code}, actor{}, origin, challenge, want)
	}
	login := func(id int64, email string, sec []byte) actor {
		c := cookie(loginStart(email, password, 200), "phara_totp")
		return actor{id, cookie(loginFinish(c, totpCode(sec, now().Unix()/30), 200), "phara_session")}
	}
	a := login(adminID, adminEmail, secret)
	advance(30 * time.Second)
	b := login(adminID, adminEmail, secret)
	owner := login(memberID, memberEmail, memberSecret)
	policy := func() draftQuietPolicy {
		t.Helper()
		var p draftQuietPolicy
		if e := db.QueryRow(ctx, `SELECT version,mandatory,enabled,zone,start_minute,end_minute FROM phara_draft_notification_quiet_policy WHERE singleton`).Scan(&p.Version, &p.Mandatory, &p.Schedule.Enabled, &p.Schedule.Zone, &p.Schedule.Start, &p.Schedule.End); e != nil {
			t.Fatal(e)
		}
		return p
	}
	initialPolicy := policy()
	intent := draftMandatoryQuietIntent{ExpectedVersion: initialPolicy.Version, ExpectedMandatory: initialPolicy.Mandatory, Mandatory: true, Schedule: draftQuietSchedule{Enabled: true, Zone: "UTC", Start: 60, End: 120}}
	prepare := func(who actor, i draftMandatoryQuietIntent) draftQuietPrepared {
		t.Helper()
		r := call("POST", draftQuietStepPrepare, i, who, origin, "", 200)
		var out draftQuietPrepared
		if json.Unmarshal(r.Body.Bytes(), &out) != nil || !validToken(out.Handle) || out.Intent != i || out.ExpiresAt.Sub(now()) != draftCriticalStepUpTTL {
			t.Fatal("preview binding")
		}
		return out
	}
	apply := func(who actor, p draftQuietPrepared, i draftMandatoryQuietIntent, pw, otp string, want int) {
		t.Helper()
		r := call("POST", draftQuietStepApply, map[string]any{"handle": p.Handle, "intent": i, "password": pw, "code": otp}, who, origin, "", want)
		if want == 204 && (r.Body.Len() != 0 || len(r.Result().Cookies()) != 0) {
			t.Fatal("reusable proof or session issued")
		}
	}
	call("POST", draftQuietStepPrepare, intent, owner, origin, "", 403)
	call("POST", draftQuietStepPrepare, intent, a, "http://forged.example.test", "", 403)
	call("POST", draftQuietStepPrepare, intent, actor{owner.id, a.cookie}, origin, "", 401)
	call("PUT", draftQuietAdminRoute, map[string]any{"version": intent.ExpectedVersion, "mandatory": true, "schedule": intent.Schedule}, a, origin, "", 409)
	prepared := prepare(a, intent)
	cancelled, cancelAction := context.WithCancel(ctx)
	cancelAction()
	ranBinder := false
	result, err := s.runFreshOwnerAction(cancelled, adminID, hashToken(a.cookie), freshOwnerMandatoryQuiet, password, totpCode(secret, now().Unix()/30), func(context.Context, freshOwnerQueryer, freshOwnerAuthority) (*freshOwnerBoundAction, error) {
		ranBinder = true
		return nil, nil
	})
	if err == nil || result != freshOwnerObsolete || ranBinder || len(s.passwordSlots) != 0 {
		t.Fatal("cancelled fresh action escaped owner transaction/admission")
	}
	// Same process-local password admission as the real login handler. No
	// separate step-up CPU lane can bypass occupied password work slots.
	s.passwordSlots <- struct{}{}
	s.passwordSlots <- struct{}{}
	apply(a, prepared, intent, password, totpCode(secret, now().Unix()/30), 429)
	<-s.passwordSlots
	<-s.passwordSlots
	changed := intent
	changed.Schedule.End++
	oldCode := totpCode(secret, now().Unix()/30)
	apply(b, prepared, intent, password, oldCode, 409)
	apply(a, prepared, changed, password, oldCode, 409)
	apply(a, prepared, intent, password, oldCode, 401)
	if policy() != initialPolicy {
		t.Fatal("action applied from ordinary MFA/replayed credential")
	}
	advance(30 * time.Second)
	freshCode := totpCode(secret, now().Unix()/30)
	var sessionsBefore int
	if e = db.QueryRow(ctx, `SELECT count(*) FROM phara_web_sessions WHERE account_id=$1`, adminID).Scan(&sessionsBefore); e != nil {
		t.Fatal(e)
	}
	apply(a, prepared, intent, password, freshCode, 204)
	updated := policy()
	if updated.Version != initialPolicy.Version+1 || !updated.Mandatory || updated.Schedule != intent.Schedule {
		t.Fatal("fresh action did not commit exact preview")
	}
	apply(a, prepared, intent, password, freshCode, 409)
	var sessionsAfter int
	if e = db.QueryRow(ctx, `SELECT count(*) FROM phara_web_sessions WHERE account_id=$1`, adminID).Scan(&sessionsAfter); e != nil || sessionsAfter != sessionsBefore {
		t.Fatal("step-up changed login sessions")
	}
	loginChallenge := cookie(loginStart(adminEmail, password, 200), "phara_totp")
	loginFinish(loginChallenge, freshCode, 401)
	// Shared durable lockout: mix actual login and step-up failures; current
	// session still MFA but fresh proof cannot bypass account-wide failure cap.
	relax := draftMandatoryQuietIntent{ExpectedVersion: updated.Version, ExpectedMandatory: true, Mandatory: false, Schedule: draftQuietDisabled()}
	pending := prepare(a, relax)
	apply(a, pending, relax, "wrong password", freshCode, 401)
	loginStart(adminEmail, "wrong password", 401)
	apply(a, pending, relax, "wrong password", freshCode, 401)
	loginStart(adminEmail, "wrong password", 401)
	var attempts int
	if e = db.QueryRow(ctx, `SELECT failed_attempts FROM phara_accounts WHERE id=$1`, adminID).Scan(&attempts); e != nil || attempts < 5 {
		t.Fatal("shared login/step-up failure counter not enforced", attempts, e)
	}
	advance(30 * time.Second)
	apply(a, pending, relax, password, totpCode(secret, now().Unix()/30), 401)
	if policy() != updated {
		t.Fatal("locked account altered policy")
	}
	advance(11 * time.Minute)
	apply(a, pending, relax, password, totpCode(secret, now().Unix()/30), 409)
	// Fresh bound action, concurrent apply with same code: one commit, one
	// obsolete action. No duplicated privileged operation or replay proof.
	pending = prepare(a, relax)
	code := totpCode(secret, now().Unix()/30)
	// Failure injected in the DRAFT disposable DB only: no committed action,
	// consumed proof, or OTP watermark may escape a rolled-back transaction.
	var beforeStep int64
	if e = db.QueryRow(ctx, `SELECT last_totp_step FROM phara_accounts WHERE id=$1`, adminID).Scan(&beforeStep); e != nil {
		t.Fatal(e)
	}
	if _, e = db.Exec(ctx, `CREATE FUNCTION phara_draft_quiet_fail_audit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.action='settings.notification-quiet-hours-mandatory' AND NEW.outcome='success' THEN RAISE EXCEPTION 'synthetic audit failure'; END IF; RETURN NEW; END $$; CREATE TRIGGER phara_draft_quiet_fail_audit BEFORE INSERT ON phara_audit_events FOR EACH ROW EXECUTE FUNCTION phara_draft_quiet_fail_audit()`); e != nil {
		t.Fatal(e)
	}
	apply(a, pending, relax, password, code, 500)
	var afterStep int64
	var state string
	if e = db.QueryRow(ctx, `SELECT last_totp_step FROM phara_accounts WHERE id=$1`, adminID).Scan(&afterStep); e != nil || afterStep != beforeStep {
		t.Fatal("rollback leaked accepted TOTP watermark", e)
	}
	if e = db.QueryRow(ctx, `SELECT state FROM phara_draft_quiet_step_up_actions WHERE challenge_hash=$1`, hashToken(pending.Handle)).Scan(&state); e != nil || state != "prepared" || policy() != updated {
		t.Fatal("rollback leaked action state or policy", e)
	}
	if _, e = db.Exec(ctx, `DROP TRIGGER phara_draft_quiet_fail_audit ON phara_audit_events; DROP FUNCTION phara_draft_quiet_fail_audit()`); e != nil {
		t.Fatal(e)
	}
	gate := make(chan struct{})
	results := make(chan int, 2)
	for i := 0; i < 2; i++ {
		go func() {
			<-gate
			raw, _ := json.Marshal(map[string]any{"handle": pending.Handle, "intent": relax, "password": password, "code": code})
			r := httptest.NewRequest("POST", draftQuietStepApply, bytes.NewReader(raw))
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Origin", origin)
			r.Header.Set("X-Phara-Account", strconv.FormatInt(a.id, 10))
			r.AddCookie(&http.Cookie{Name: "phara_session", Value: a.cookie})
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, r)
			results <- w.Code
		}()
	}
	close(gate)
	one, two := <-results, <-results
	if !(one == 204 && two == 409 || two == 204 && one == 409) {
		t.Fatalf("concurrent action statuses %d %d", one, two)
	}
	relaxed := policy()
	if relaxed.Version != updated.Version+1 || relaxed.Mandatory || relaxed.Schedule != draftQuietDisabled() {
		t.Fatal("relaxation not committed exactly once")
	}
	// Current session epoch changed by the real trigger: prepared authority is
	// obsolete even if same cookie remains otherwise active and MFA verified.
	next := draftMandatoryQuietIntent{ExpectedVersion: relaxed.Version, ExpectedMandatory: false, Mandatory: true, Schedule: intent.Schedule}
	stale := prepare(b, next)
	if _, e = db.Exec(ctx, `UPDATE phara_web_sessions SET expires_at=expires_at+interval '1 minute' WHERE token_hash=$1`, hashToken(b.cookie)); e != nil {
		t.Fatal(e)
	}
	advance(30 * time.Second)
	apply(b, stale, next, password, totpCode(secret, now().Unix()/30), 409)
	if policy() != relaxed {
		t.Fatal("stale session changed policy")
	}
	roleStale := prepare(a, next)
	if _, e = db.Exec(ctx, `UPDATE phara_accounts SET is_first_admin=false WHERE id=$1`, adminID); e != nil {
		t.Fatal(e)
	}
	apply(a, roleStale, next, password, totpCode(secret, now().Unix()/30), 403)
	// A real revoke then regrant must not resurrect the prepared proof even
	// when the same ordinary MFA session is still present. M065 account
	// aggregate revision advances on both role transitions with capture off.
	if _, e = db.Exec(ctx, `UPDATE phara_accounts SET is_first_admin=true WHERE id=$1`, adminID); e != nil {
		t.Fatal(e)
	}
	apply(a, roleStale, next, password, totpCode(secret, now().Unix()/30), 409)
	if _, e = db.Exec(ctx, `UPDATE phara_accounts SET is_first_admin=false WHERE id=$1`, adminID); e != nil {
		t.Fatal(e)
	}
	if policy() != relaxed {
		t.Fatal("revoked admin altered policy")
	}
	var total, clean int
	if e = db.QueryRow(ctx, `SELECT count(*) FILTER(WHERE outcome='success'),count(*) FILTER(WHERE outcome='success' AND actor_id=$1 AND origin='web' AND space_id IS NULL AND object_kind IS NULL AND object_id IS NULL AND related_id IS NULL AND role IS NULL AND window_start IS NULL) FROM phara_audit_events WHERE action=$2`, adminID, draftQuietStepAudit).Scan(&total, &clean); e != nil || total != 2 || clean != 2 {
		t.Fatal("mandatory action audit mismatch", total, clean, e)
	}
	var schemaAfter int
	if e = db.QueryRow(ctx, `SELECT max(version) FROM phara_schema_migrations`).Scan(&schemaAfter); e != nil || schemaAfter != schemaBefore {
		t.Fatal("draft registered a migration", schemaBefore, schemaAfter, e)
	}
	t.Log("fresh step-up: real password/TOTP and login shared replay/attempts, active admin session and exact intent, concurrent one commit, atomic rollback, metadata-only audit, no session/schema activation")
}
