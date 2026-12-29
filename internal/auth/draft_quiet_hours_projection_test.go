package auth

// TEST ONLY. A recipient capability is obtained from the already scope-checked
// active target session, never from a caller-selected account. This route is
// deliberately not registered by PlatformFacade.Register or exposed by the
// gateway; the fixture uses an independent HTTP handler and normal service auth.
import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/platform"
)

const draftQuietProjectionRoute = "/internal/platform/draft/notification-quiet-ring"

type draftQuietProjection struct {
	Scope         string    `json:"scope"`
	Recipient     int64     `json:"recipient"`
	Nonce         string    `json:"nonce"`
	OwnVersion    int64     `json:"ownVersion"`
	PolicyVersion int64     `json:"policyVersion"`
	ObservedAt    time.Time `json:"observedAt"`
	Clear         bool      `json:"clear"`
}

func (f *PlatformFacade) draftQuietProjection(w http.ResponseWriter, r *http.Request) {
	if !f.serviceAuth(r) {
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
	fields, err := draftQuietObject(raw, "recipientTicket", "recipient", "nonce")
	var ticket, nonce string
	var recipient int64
	if err != nil || json.Unmarshal(fields["recipientTicket"], &ticket) != nil || json.Unmarshal(fields["nonce"], &nonce) != nil || !platform.ValidID(nonce) || !draftQuietNumber(fields["recipient"], &recipient) || recipient <= 0 {
		respond(w, 400, map[string]string{"error": "request"})
		return
	}
	cap, err := f.verify.Verify(ticket, f.reader.now())
	if err != nil || cap.Subject != recipient {
		platformDenied(w)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	var out draftQuietProjection
	err = pgx.BeginFunc(ctx, f.reader.db, func(tx pgx.Tx) error {
		var scope string
		if e := tx.QueryRow(ctx, `SELECT server_scope::text FROM phara_platform_config WHERE singleton FOR SHARE`).Scan(&scope); e != nil {
			return e
		}
		if scope != f.config.Scope || scope != cap.ServerScope {
			return pgx.ErrNoRows
		}
		// Same actor lock as personal PUT and same policy lock as its CAS.
		// Validate current recipient SESSION as well as subject and active account;
		// service accounts, revoked/expired sessions, epoch and role changes fail.
		var epoch int64
		var expires time.Time
		var admin bool
		e := tx.QueryRow(ctx, `SELECT w.platform_session_epoch,w.expires_at,a.is_first_admin AND w.mfa_verified FROM phara_accounts a JOIN phara_web_sessions w ON w.account_id=a.id WHERE a.id=$1 AND w.platform_session_id=$2::uuid AND a.activated_at IS NOT NULL AND NOT EXISTS(SELECT 1 FROM phara_service_accounts sa WHERE sa.account_id=a.id) FOR UPDATE OF a FOR SHARE OF w`, recipient, cap.SessionID).Scan(&epoch, &expires, &admin)
		if e != nil {
			return e
		}
		now := f.reader.now().UTC()
		if epoch != cap.SessionEpoch || !expires.After(now) || expires.Unix() < cap.ExpiresAt || cap.ExpiresAt <= now.Unix() || admin != cap.Has("platform:admin") {
			return pgx.ErrNoRows
		}
		current, e := draftQuietRead(ctx, tx, recipient)
		if e != nil {
			return e
		}
		now = f.reader.now().UTC()
		if cap.ExpiresAt <= now.Unix() || !expires.After(now) {
			return pgx.ErrNoRows
		}
		quiet, e := current.Effective.quietAt(now)
		if e != nil {
			return e
		}
		// No schedule, sender, policy source, or private choice is projected.
		out = draftQuietProjection{scope, recipient, nonce, current.Own.Version, current.Policy.Version, now, !quiet}
		return nil
	})
	if errors.Is(err, pgx.ErrNoRows) {
		platformDenied(w)
		return
	}
	if err != nil {
		platformUnavailable(w)
		return
	}
	respond(w, 200, out)
}

func testDraftQuietProjection(t *testing.T, ctx context.Context, db *pgxpool.Pool, now time.Time, recipient, foreign int64, recipientCookie, foreignCookie string) {
	var scope string
	if e := db.QueryRow(ctx, `SELECT server_scope::text FROM phara_platform_config WHERE singleton`).Scan(&scope); e != nil {
		t.Fatal(e)
	}
	pub, priv, e := ed25519.GenerateKey(nil)
	if e != nil {
		t.Fatal(e)
	}
	reader, e := NewPlatformReader(db, "http://127.0.0.1:18080")
	if e != nil {
		t.Fatal(e)
	}
	reader.now = func() time.Time { return now }
	key := bytes.Repeat([]byte{7}, 32)
	f, e := NewPlatformFacade(reader, PlatformConfig{Scope: scope, Signer: platform.Signer{KeyID: "fixture", Key: priv}, Keys: map[string]ed25519.PublicKey{"fixture": pub}, GatewayKey: bytes.Repeat([]byte{8}, 32), ServiceKey: key, WorkspaceOrigin: "http://127.0.0.1:18080", MessengerOrigin: "http://127.0.0.1:18081"})
	if e != nil {
		t.Fatal(e)
	}
	production := http.NewServeMux()
	f.Register(production)
	if _, pattern := production.Handler(httptest.NewRequest("POST", draftQuietProjectionRoute, nil)); pattern != "" {
		t.Fatal("draft projection registered in normal mux")
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+draftQuietProjectionRoute, f.draftQuietProjection)
	issue := func(cookie, scope string) string {
		s, err := reader.session(ctx, false, hashToken(cookie))
		if err != nil {
			t.Fatal(err)
		}
		ticket, err := f.config.Signer.Issue(s.Capability, now, scope, s.Expires)
		if err != nil {
			t.Fatal(err)
		}
		return ticket
	}
	rt, ft := issue(recipientCookie, scope), issue(foreignCookie, scope)
	nonce := platform.RandomID()
	service := "Bearer " + base64.StdEncoding.EncodeToString(key)
	body := func(ticket string, recipient int64) []byte {
		b, err := json.Marshal(map[string]any{"recipientTicket": ticket, "recipient": recipient, "nonce": nonce})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	send := func(raw []byte, auth, path string, want int) draftQuietProjection {
		t.Helper()
		req := httptest.NewRequest("POST", path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		res := httptest.NewRecorder()
		mux.ServeHTTP(res, req)
		if res.Code != want || res.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("projection status=%d want=%d", res.Code, want)
		}
		var out draftQuietProjection
		if want == 200 {
			if _, err := draftQuietObject(res.Body.Bytes(), "scope", "recipient", "nonce", "ownVersion", "policyVersion", "observedAt", "clear"); err != nil || !platform.DecodeStrictJSON(res.Body.Bytes(), &out) || out.Scope != scope || out.Nonce != nonce || !out.ObservedAt.Equal(now) {
				t.Fatal("projection binding or result shape invalid")
			}
		}
		return out
	}
	// Fixture-only policy mutations; no mandatory writer is introduced.
	minute := now.Hour()*60 + now.Minute()
	if _, e = db.Exec(ctx, `UPDATE phara_draft_notification_quiet_policy SET version=version+1,mandatory=true,enabled=true,zone='UTC',start_minute=$1,end_minute=$2 WHERE singleton`, minute, (minute+1)%1440); e != nil {
		t.Fatal(e)
	}
	denied := send(body(rt, recipient), service, draftQuietProjectionRoute, 200)
	if denied.Clear || denied.Recipient != recipient {
		t.Fatal("mandatory quiet policy was not effective for recipient")
	}
	if _, e = db.Exec(ctx, `UPDATE phara_draft_notification_quiet_policy SET version=version+1,mandatory=false,enabled=false,zone='UTC',start_minute=0,end_minute=0 WHERE singleton`); e != nil {
		t.Fatal(e)
	}
	if _, e = db.Exec(ctx, `UPDATE phara_draft_notification_quiet_preferences SET version=version+1,overridden=false,enabled=false,zone='UTC',start_minute=0,end_minute=0 WHERE account_id=$1`, recipient); e != nil {
		t.Fatal(e)
	}
	clear := send(body(rt, recipient), service, draftQuietProjectionRoute, 200)
	if !clear.Clear || clear.OwnVersion <= denied.OwnVersion || clear.PolicyVersion <= denied.PolicyVersion {
		t.Fatal("fresh projection did not observe preference and policy transition")
	}
	other := send(body(ft, foreign), service, draftQuietProjectionRoute, 200)
	if other.Recipient != foreign || other.OwnVersion != 0 || !other.Clear {
		t.Fatal("foreign preference leaked")
	}
	send(body(rt, recipient), "", draftQuietProjectionRoute, 401)
	send(body(rt, recipient), "Bearer "+base64.StdEncoding.EncodeToString(f.config.GatewayKey), draftQuietProjectionRoute, 401)
	send(body(rt, foreign), service, draftQuietProjectionRoute, 401)
	send(body(issue(recipientCookie, platform.RandomID()), recipient), service, draftQuietProjectionRoute, 401)
	send(body(rt, recipient), service, draftQuietProjectionRoute+"?account=2", 400)
	send([]byte(`{"recipientTicket":"x","recipient":1,"recipient":2,"nonce":"x"}`), service, draftQuietProjectionRoute, 400)
	if _, e = db.Exec(ctx, `UPDATE phara_web_sessions SET expires_at=expires_at+interval '1 minute' WHERE token_hash=$1`, hashToken(recipientCookie)); e != nil {
		t.Fatal(e)
	}
	send(body(rt, recipient), service, draftQuietProjectionRoute, 401)
	fresh := issue(recipientCookie, scope)
	send(body(fresh, recipient), service, draftQuietProjectionRoute, 200)
	reader.now = func() time.Time { return now.Add(platform.TicketLifetime) }
	send(body(fresh, recipient), service, draftQuietProjectionRoute, 401)
	reader.now = func() time.Time { return now }
	if _, e = db.Exec(ctx, `UPDATE phara_accounts SET activated_at=NULL WHERE id=$1`, recipient); e != nil {
		t.Fatal(e)
	}
	send(body(fresh, recipient), service, draftQuietProjectionRoute, 401)
	if _, e = db.Exec(ctx, `DELETE FROM phara_web_sessions WHERE token_hash=$1`, hashToken(foreignCookie)); e != nil {
		t.Fatal(e)
	}
	send(body(ft, foreign), service, draftQuietProjectionRoute, 401)
	t.Log("recipient projection: actual service auth, signed scoped current session, fresh locked policy versions, minimal decision, wrong scope/recipient/revoked denied")
}
