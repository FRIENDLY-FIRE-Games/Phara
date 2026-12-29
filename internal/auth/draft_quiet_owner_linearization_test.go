package auth

// TEST ONLY. Separate identity-owner transaction boundary. The normal
// PlatformReader is never used for row locks or granted more privileges. This
// candidate is not registered, and the fixture never sends a real ring.
import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/platform"
)

const draftQuietPermitRoute = "/internal/identity-owner/draft/quiet-ring-permit"
const draftQuietPermitTTL = time.Second

type draftQuietOwner struct {
	service      *Service        // owner DB; not PlatformReader
	config       *PlatformFacade // existing service bearer + signed capability verification only
	beforeCommit func()          // synthetic concurrency observation; no network under locks
}

func (o draftQuietOwner) permit(w http.ResponseWriter, r *http.Request) {
	if !o.config.serviceAuth(r) {
		platformDenied(w)
		return
	}
	if r.URL.RawQuery != "" || r.URL.ForceQuery || len(r.Header.Values("X-Phara-Account")) != 0 {
		respond(w, 400, map[string]string{"error": "request"})
		return
	}
	var raw json.RawMessage
	if !readJSON(w, r, &raw, 4096) {
		return
	}
	obj, e := draftQuietObject(raw, "recipientTicket", "recipient", "dispatchId", "operation")
	var ticket, id, operation string
	var recipient int64
	if e != nil || json.Unmarshal(obj["recipientTicket"], &ticket) != nil || json.Unmarshal(obj["dispatchId"], &id) != nil || json.Unmarshal(obj["operation"], &operation) != nil || !draftQuietNumber(obj["recipient"], &recipient) || recipient <= 0 || !platform.ValidID(id) || (operation != "reserve" && operation != "consume") {
		respond(w, 400, map[string]string{"error": "request"})
		return
	}
	cap, e := o.config.verify.Verify(ticket, o.service.now())
	if e != nil || cap.Subject != recipient {
		platformDenied(w)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	accepted := false
	e = pgx.BeginFunc(ctx, o.service.db, func(tx pgx.Tx) error {
		var scope string
		if e := tx.QueryRow(ctx, `SELECT server_scope::text FROM phara_platform_config WHERE singleton FOR SHARE`).Scan(&scope); e != nil {
			return e
		}
		if scope != cap.ServerScope || scope != o.config.config.Scope {
			return pgx.ErrNoRows
		}
		// Serialize against real personal preference/deactivation writers and
		// current session changes, then fence policy updates in the same order
		// as existing draft. Neither the reader nor Messenger touches this DB.
		var epoch int64
		var expires time.Time
		var admin bool
		e := tx.QueryRow(ctx, `SELECT w.platform_session_epoch,w.expires_at,a.is_first_admin AND w.mfa_verified FROM phara_accounts a JOIN phara_web_sessions w ON w.account_id=a.id WHERE a.id=$1 AND w.platform_session_id=$2::uuid AND a.activated_at IS NOT NULL AND NOT EXISTS(SELECT 1 FROM phara_service_accounts sa WHERE sa.account_id=a.id) FOR UPDATE OF a FOR SHARE OF w`, recipient, cap.SessionID).Scan(&epoch, &expires, &admin)
		if e != nil {
			return e
		}
		if epoch != cap.SessionEpoch || !expires.After(o.service.now()) || expires.Unix() < cap.ExpiresAt || admin != cap.Has("platform:admin") {
			return pgx.ErrNoRows
		}
		// Existing M065 account aggregate revision is monotonic even when
		// capture is disabled. The account lock fences role changes; a
		// conservative profile revision can obsolete a transient permit too.
		// A revoke/regrant ABA must not resurrect the earlier reservation.
		var revision int64
		e = tx.QueryRow(ctx, `SELECT version FROM phara_platform_aggregate_versions WHERE aggregate_id='account:'||$1::bigint::text FOR SHARE`, recipient).Scan(&revision)
		if e != nil && !errors.Is(e, pgx.ErrNoRows) {
			return e
		}
		if revision < 0 {
			return draftQuietInvalid
		}
		current, e := draftQuietRead(ctx, tx, recipient)
		if e != nil {
			return e
		}
		// Use the authoritative owner clock after acquiring the policy fence.
		now := o.service.now().UTC()
		if cap.ExpiresAt <= now.Unix() || !expires.After(now) {
			return pgx.ErrNoRows
		}
		quiet, e := current.Effective.quietAt(now)
		if e != nil {
			return e
		}
		if operation == "reserve" {
			// Burn even quiet-at-admission reservations while retained. A
			// denied event cannot be reissued later if policy changes.
			state := "reserved"
			var terminal *time.Time
			if quiet {
				state = "denied"
				terminal = &now
			}
			// No reserve retry/reissue: same opaque dispatch ID can only ever
			// produce one row while retained. Reservation alone grants nothing.
			result, e := tx.Exec(ctx, `INSERT INTO phara_draft_quiet_dispatch_reservations(dispatch_id,server_scope,recipient_id,session_id,session_epoch,authority_revision,own_version,policy_version,created_at,expires_at,state,terminal_at) VALUES($1::uuid,$2::uuid,$3,$4::uuid,$5,$6,$7,$8,$9,$10,$11,$12) ON CONFLICT DO NOTHING`, id, scope, recipient, cap.SessionID, epoch, revision, current.Own.Version, current.Policy.Version, now, now.Add(draftQuietPermitTTL), state, terminal)
			if e != nil {
				return e
			}
			accepted = !quiet && result.RowsAffected() == 1
			return nil
		}
		var owner, session, state string
		var target, oldEpoch, oldRevision, ownVersion, policyVersion int64
		var created, deadline time.Time
		e = tx.QueryRow(ctx, `SELECT server_scope::text,recipient_id,session_id::text,session_epoch,authority_revision,own_version,policy_version,created_at,expires_at,state FROM phara_draft_quiet_dispatch_reservations WHERE dispatch_id=$1::uuid FOR UPDATE`, id).Scan(&owner, &target, &session, &oldEpoch, &oldRevision, &ownVersion, &policyVersion, &created, &deadline, &state)
		if errors.Is(e, pgx.ErrNoRows) {
			return nil
		}
		if e != nil {
			return e
		}
		if owner != scope || target != recipient || session != cap.SessionID || oldEpoch != epoch || state != "reserved" {
			return nil
		}
		// Clock re-evaluation after reservation lock (can block on another
		// consume); strict expiration and policy version fence, including ABA
		// changes to equivalent schedule values. A stale/quiet row is burned.
		now = o.service.now().UTC()
		if cap.ExpiresAt <= now.Unix() || !expires.After(now) {
			return pgx.ErrNoRows
		}
		quiet, e = current.Effective.quietAt(now)
		if e != nil {
			return e
		}
		terminal := "denied"
		if !now.Before(created) && now.Before(deadline) && !quiet && revision == oldRevision && current.Own.Version == ownVersion && current.Policy.Version == policyVersion {
			terminal = "consumed"
		}
		result, e := tx.Exec(ctx, `UPDATE phara_draft_quiet_dispatch_reservations SET state=$2,terminal_at=$3 WHERE dispatch_id=$1::uuid AND state='reserved'`, id, terminal, now)
		if e != nil {
			return e
		}
		if result.RowsAffected() != 1 {
			return draftQuietConflict
		}
		accepted = terminal == "consumed"
		if accepted && o.beforeCommit != nil {
			o.beforeCommit()
		}
		return nil
	})
	// Authorization is linearized only at successful owner transaction commit.
	// Return no schedule, versions, recipient or durable grant to the caller.
	// A lost response must be treated as denied; repeating consume cannot grant.
	if errors.Is(e, pgx.ErrNoRows) {
		platformDenied(w)
		return
	}
	if e != nil {
		platformUnavailable(w)
		return
	}
	if !accepted {
		respond(w, 409, map[string]string{"error": "quiet-permit-denied"})
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if operation == "reserve" {
		w.WriteHeader(http.StatusAccepted)
	} else {
		w.WriteHeader(http.StatusNoContent)
	}
}

func testDraftQuietOwnerLinearization(t *testing.T, ctx context.Context, db *pgxpool.Pool) {
	t.Helper()
	schema, e := os.ReadFile("../../docs/drafts-notification-quiet-hours-reservation.sql")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = db.Exec(ctx, string(schema)); e != nil {
		t.Fatal(e)
	}
	var scope string
	if e = db.QueryRow(ctx, `SELECT server_scope::text FROM phara_platform_config WHERE singleton`).Scan(&scope); e != nil {
		t.Fatal(e)
	}
	initial := time.Now().UTC().Truncate(time.Microsecond)
	var clock atomic.Int64
	clock.Store(initial.UnixNano())
	now := func() time.Time { return time.Unix(0, clock.Load()).UTC() }
	service, e := New(db, "http://127.0.0.1:18080", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if e != nil {
		t.Fatal(e)
	}
	service.now = now
	reader, e := NewPlatformReader(db, "http://127.0.0.1:18080")
	if e != nil {
		t.Fatal(e)
	}
	reader.now = now
	pub, priv, e := ed25519.GenerateKey(nil)
	if e != nil {
		t.Fatal(e)
	}
	key := bytes.Repeat([]byte{27}, 32)
	facade, e := NewPlatformFacade(reader, PlatformConfig{Scope: scope, Signer: platform.Signer{KeyID: "permit-fixture", Key: priv}, Keys: map[string]ed25519.PublicKey{"permit-fixture": pub}, GatewayKey: bytes.Repeat([]byte{28}, 32), ServiceKey: key, WorkspaceOrigin: "http://127.0.0.1:18080", MessengerOrigin: "http://127.0.0.1:18081"})
	if e != nil {
		t.Fatal(e)
	}
	type actor struct {
		id             int64
		cookie, ticket string
		cap            platform.Capability
	}
	create := func(name string) actor {
		t.Helper()
		var a actor
		if e := db.QueryRow(ctx, `INSERT INTO phara_accounts(email,activated_at,totp_secret) VALUES($1,$2,'') RETURNING id`, name+"@example.test", now()).Scan(&a.id); e != nil {
			t.Fatal(e)
		}
		cookie, digest := newToken()
		a.cookie = cookie
		if _, e := db.Exec(ctx, `INSERT INTO phara_web_sessions(token_hash,account_id,expires_at) VALUES($1,$2,$3)`, digest, a.id, now().Add(time.Hour)); e != nil {
			t.Fatal(e)
		}
		s, e := reader.session(ctx, false, digest)
		if e != nil {
			t.Fatal(e)
		}
		a.ticket, e = facade.config.Signer.Issue(s.Capability, now(), scope, s.Expires)
		if e != nil {
			t.Fatal(e)
		}
		a.cap, e = facade.verify.Verify(a.ticket, now())
		if e != nil {
			t.Fatal(e)
		}
		return a
	}
	a, b := create("permit-owner-a"), create("permit-owner-b")
	owner := draftQuietOwner{service: service, config: facade}
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+draftQuietPermitRoute, owner.permit)
	prod := http.NewServeMux()
	facade.Register(prod)
	if _, p := prod.Handler(httptest.NewRequest("POST", draftQuietPermitRoute, nil)); p != "" {
		t.Fatal("owner fixture registered in platform")
	}
	prod = http.NewServeMux()
	service.Register(prod)
	if _, p := prod.Handler(httptest.NewRequest("POST", draftQuietPermitRoute, nil)); p != "" {
		t.Fatal("owner fixture registered in auth")
	}
	bearer := "Bearer " + base64.StdEncoding.EncodeToString(key)
	request := func(h http.Handler, who actor, id, operation, auth string) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(map[string]any{"recipientTicket": who.ticket, "recipient": who.id, "dispatchId": id, "operation": operation})
		r := httptest.NewRequest("POST", draftQuietPermitRoute, bytes.NewReader(raw))
		r.Header.Set("Content-Type", "application/json")
		if auth != "" {
			r.Header.Set("Authorization", auth)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	check := func(w *httptest.ResponseRecorder, want int) {
		t.Helper()
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("permit status %d want %d", w.Code, want)
		}
		if (want == 202 || want == 204) && w.Body.Len() != 0 {
			t.Fatal("permit leaked decision detail")
		}
	}
	call := func(who actor, id, operation string, want int) {
		t.Helper()
		check(request(mux, who, id, operation, bearer), want)
	}
	setPolicy := func(quiet bool) {
		t.Helper()
		minute := now().Hour()*60 + now().Minute()
		if quiet {
			_, e = db.Exec(ctx, `UPDATE phara_draft_notification_quiet_policy SET version=version+1,mandatory=true,enabled=true,zone='UTC',start_minute=$1,end_minute=$2 WHERE singleton`, (minute+1439)%1440, (minute+2)%1440)
		} else {
			_, e = db.Exec(ctx, `UPDATE phara_draft_notification_quiet_policy SET version=version+1,mandatory=false,enabled=false,zone='UTC',start_minute=0,end_minute=0 WHERE singleton`)
		}
		if e != nil {
			t.Fatal(e)
		}
	}
	waitLock := func(fragment string) {
		t.Helper()
		stop := time.Now().Add(750 * time.Millisecond)
		for time.Now().Before(stop) {
			var waiting bool
			if e := db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE datname=current_database() AND pid<>pg_backend_pid() AND wait_event_type='Lock' AND strpos(query,$1)>0)`, fragment).Scan(&waiting); e != nil {
				t.Fatal(e)
			}
			if waiting {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("expected actual DB lock wait", fragment)
	}
	setPolicy(false)
	id := platform.RandomID()
	check(request(mux, a, id, "reserve", ""), 401)
	call(a, id, "consume", 409)
	call(a, id, "reserve", 202)
	call(a, id, "reserve", 409)
	call(b, id, "consume", 409)
	// Concurrent actual owner transactions: lock and terminal state allow one
	// grant only; a retry after lost response cannot create a second grant.
	goAt := make(chan struct{})
	results := make(chan *httptest.ResponseRecorder, 2)
	for i := 0; i < 2; i++ {
		go func() { <-goAt; results <- request(mux, a, id, "consume", bearer) }()
	}
	close(goAt)
	first, second := <-results, <-results
	if !((first.Code == 204 && second.Code == 409) || (first.Code == 409 && second.Code == 204)) {
		t.Fatalf("one-use consume race statuses %d %d", first.Code, second.Code)
	}
	call(a, id, "consume", 409)
	call(a, id, "reserve", 409)
	// A quiet interval rejects admission; a version change to equivalent clear
	// values also invalidates a previously reserved decision, preventing ABA.
	setPolicy(true)
	neverRequeue := platform.RandomID()
	call(a, neverRequeue, "reserve", 409)
	setPolicy(false)
	call(a, neverRequeue, "reserve", 409)
	call(a, neverRequeue, "consume", 409)
	changed := platform.RandomID()
	call(a, changed, "reserve", 202)
	setPolicy(false)
	call(a, changed, "consume", 409)
	call(a, changed, "consume", 409)
	stale := platform.RandomID()
	call(a, stale, "reserve", 202)
	clock.Store(now().Add(draftQuietPermitTTL).UnixNano())
	call(a, stale, "consume", 409)
	backwards := platform.RandomID()
	call(a, backwards, "reserve", 202)
	clock.Store(now().Add(-time.Millisecond).UnixNano())
	call(a, backwards, "consume", 409)
	clock.Store(now().Add(time.Millisecond).UnixNano())
	call(a, backwards, "consume", 409)
	// Preference writer shares the account lock; while uncommitted it must
	// block consume. Once committed, a changed own version denies the grant.
	ownID := platform.RandomID()
	call(a, ownID, "reserve", 202)
	writer, e := db.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer writer.Rollback(ctx)
	if _, e = writer.Exec(ctx, `SELECT id FROM phara_accounts WHERE id=$1 FOR UPDATE`, a.id); e != nil {
		t.Fatal(e)
	}
	if _, e = writer.Exec(ctx, `INSERT INTO phara_draft_notification_quiet_preferences(account_id,version,overridden,enabled,zone,start_minute,end_minute) VALUES($1,1,true,false,'UTC',0,0)`, a.id); e != nil {
		t.Fatal(e)
	}
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- request(mux, a, ownID, "consume", bearer) }()
	waitLock("FOR UPDATE OF a FOR SHARE OF w")
	if e = writer.Commit(ctx); e != nil {
		t.Fatal(e)
	}
	check(<-done, 409)
	// Policy writer holds exclusive policy row first. The consumer must see the
	// committed version and deny, not use an earlier admission snapshot.
	policyID := platform.RandomID()
	call(a, policyID, "reserve", 202)
	writer, e = db.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer writer.Rollback(ctx)
	if _, e = writer.Exec(ctx, `UPDATE phara_draft_notification_quiet_policy SET version=version+1 WHERE singleton`); e != nil {
		t.Fatal(e)
	}
	go func() { done <- request(mux, a, policyID, "consume", bearer) }()
	waitLock("FROM phara_draft_notification_quiet_policy WHERE singleton FOR SHARE")
	if e = writer.Commit(ctx); e != nil {
		t.Fatal(e)
	}
	check(<-done, 409)
	// Reverse ordering: hold the successful owner consume transaction before
	// commit, prove policy writer blocks, commit grant, then policy writer wins.
	// This explicitly demonstrates the remaining network-delivery race: the
	// grant is valid at commit but not a promise of later visibility.
	linear := platform.RandomID()
	call(a, linear, "reserve", 202)
	entered, release := make(chan struct{}), make(chan struct{})
	held := draftQuietOwner{service: service, config: facade, beforeCommit: func() {
		close(entered)
		select {
		case <-release:
		case <-time.After(1500 * time.Millisecond):
		}
	}}
	heldMux := http.NewServeMux()
	heldMux.HandleFunc("POST "+draftQuietPermitRoute, held.permit)
	go func() { done <- request(heldMux, a, linear, "consume", bearer) }()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("consume did not acquire locks")
	}
	changedPolicy := make(chan error, 1)
	go func() {
		_, e := db.Exec(ctx, `/* quiet-owner-reverse-writer */ UPDATE phara_draft_notification_quiet_policy SET version=version+1,mandatory=true,enabled=true,zone='UTC',start_minute=$1,end_minute=$2 WHERE singleton`, (now().Hour()*60+now().Minute()+1439)%1440, (now().Hour()*60+now().Minute()+2)%1440)
		changedPolicy <- e
	}()
	waitLock("quiet-owner-reverse-writer")
	close(release)
	check(<-done, 204)
	if e = <-changedPolicy; e != nil {
		t.Fatal(e)
	}
	call(a, linear, "consume", 409)
	call(a, platform.RandomID(), "reserve", 409)
	setPolicy(false)
	epochID := platform.RandomID()
	call(b, epochID, "reserve", 202)
	if _, e = db.Exec(ctx, `UPDATE phara_web_sessions SET expires_at=expires_at+interval '1 minute' WHERE platform_session_id=$1::uuid`, b.cap.SessionID); e != nil {
		t.Fatal(e)
	}
	call(b, epochID, "consume", 401)
	refreshed, e := reader.session(ctx, false, hashToken(b.cookie))
	if e != nil {
		t.Fatal(e)
	}
	b.ticket, e = facade.config.Signer.Issue(refreshed.Capability, now(), scope, refreshed.Expires)
	if e != nil {
		t.Fatal(e)
	}
	b.cap, e = facade.verify.Verify(b.ticket, now())
	if e != nil {
		t.Fatal(e)
	}
	call(b, epochID, "consume", 409)
	revokeID := platform.RandomID()
	call(b, revokeID, "reserve", 202)
	if _, e = db.Exec(ctx, `DELETE FROM phara_web_sessions WHERE platform_session_id=$1::uuid`, b.cap.SessionID); e != nil {
		t.Fatal(e)
	}
	call(b, revokeID, "consume", 401)
	// Real current global-admin MFA session; role revocation changes M065
	// authority revision even if the same cookie/session remains current.
	// Regranting the role makes the signed capability look equivalent again,
	// but must not resurrect the earlier reservation.
	var admin actor
	if e = db.QueryRow(ctx, `SELECT id FROM phara_accounts WHERE is_first_admin`).Scan(&admin.id); e != nil {
		t.Fatal(e)
	}
	cookie, digest := newToken()
	admin.cookie = cookie
	if _, e = db.Exec(ctx, `INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,mfa_verified) VALUES($1,$2,$3,true)`, digest, admin.id, now().Add(time.Hour)); e != nil {
		t.Fatal(e)
	}
	adminSession, e := reader.session(ctx, false, digest)
	if e != nil {
		t.Fatal(e)
	}
	admin.ticket, e = facade.config.Signer.Issue(adminSession.Capability, now(), scope, adminSession.Expires)
	if e != nil {
		t.Fatal(e)
	}
	admin.cap, e = facade.verify.Verify(admin.ticket, now())
	if e != nil || !admin.cap.Has("platform:admin") {
		t.Fatal("actual admin cap unavailable", e)
	}
	aba := platform.RandomID()
	call(admin, aba, "reserve", 202)
	var original, currentRevision int64
	if e = db.QueryRow(ctx, `SELECT authority_revision FROM phara_draft_quiet_dispatch_reservations WHERE dispatch_id=$1::uuid`, aba).Scan(&original); e != nil {
		t.Fatal(e)
	}
	if _, e = db.Exec(ctx, `UPDATE phara_accounts SET is_first_admin=false WHERE id=$1`, admin.id); e != nil {
		t.Fatal(e)
	}
	call(admin, aba, "consume", 401)
	if _, e = db.Exec(ctx, `UPDATE phara_accounts SET is_first_admin=true WHERE id=$1`, admin.id); e != nil {
		t.Fatal(e)
	}
	if e = db.QueryRow(ctx, `SELECT version FROM phara_platform_aggregate_versions WHERE aggregate_id='account:'||$1::bigint::text`, admin.id).Scan(&currentRevision); e != nil || currentRevision <= original {
		t.Fatal("M065 authority revision did not advance", e)
	}
	call(admin, aba, "consume", 409)
	var terminal string
	if e = db.QueryRow(ctx, `SELECT state FROM phara_draft_quiet_dispatch_reservations WHERE dispatch_id=$1::uuid`, aba).Scan(&terminal); e != nil || terminal != "denied" {
		t.Fatal("obsolete role ABA reservation not burned", e)
	}
	fresh := platform.RandomID()
	call(admin, fresh, "reserve", 202)
	call(admin, fresh, "consume", 204)
	if _, e = db.Exec(ctx, `DELETE FROM phara_web_sessions WHERE token_hash=$1`, digest); e != nil {
		t.Fatal(e)
	}
	t.Log("owner permit authority revision: actual admin role revoke/regrant ABA rejected and obsolete reservation burned; fresh permit works")
	// Restricted platform-like reader cannot read reservations, even in this
	// isolated DB. Owner-only protocol does not authorize role expansion.
	role, e := db.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer role.Rollback(ctx)
	if _, e = role.Exec(ctx, `CREATE ROLE quiet_permit_reader NOLOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT; GRANT SELECT(id,activated_at,is_first_admin) ON phara_accounts TO quiet_permit_reader; SET LOCAL ROLE quiet_permit_reader`); e != nil {
		t.Fatal(e)
	}
	var row int64
	if e = role.QueryRow(ctx, `SELECT id FROM phara_accounts LIMIT 1`).Scan(&row); e != nil {
		t.Fatal(e)
	}
	var pe *pgconn.PgError
	if _, e = role.Exec(ctx, `SELECT dispatch_id FROM phara_draft_quiet_dispatch_reservations LIMIT 1`); !errors.As(e, &pe) || pe.Code != "42501" {
		t.Fatal("reader can access owner reservation")
	}
	_ = role.Rollback(ctx)
	t.Log("owner one-use permit: one concurrent consume, strict expiry, version/own/policy lock races, revoke denied, reader denied reservation, post-commit delivery gap remains")
}
