//go:build phara_presence_m071_fixture

package auth

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"phara/internal/platform"
	"phara/internal/presence"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Tagged bridge only. Actual ordinary owner handlers, current session and
// existing PlatformFacade.people; never fabricates current identity/status.
type PresenceM071Fixture struct {
	db                                        *pgxpool.Pool
	service                                   *Service
	facade                                    *PlatformFacade
	signer                                    platform.Signer
	Verifier                                  platform.Verifier
	Keys                                      presence.DirectKeys
	Viewer, Target, Unknown, Outsider         int64
	Incarnation, ViewerTicket, OutsiderTicket string
	tokens                                    map[int64]string
	hashes                                    map[int64][]byte
	TLS                                       platform.PrivateMTLSConfigReview
}

func NewPresenceM071Fixture(t *testing.T, ctx context.Context, db *pgxpool.Pool, scope string) *PresenceM071Fixture {
	t.Helper()
	var name, inc string
	if os.Getenv("PHARA_LOCAL_SYNTHETIC") != "1" || os.Getenv("PHARA_PRESENCE_M071_FIXTURE") != "1" || db.QueryRow(ctx, `SELECT current_database(),incarnation::text FROM phara_presence_review_epoch WHERE singleton AND phase='open'`).Scan(&name, &inc) != nil || name != "phara_presence_owner_fixture" {
		t.Fatal("not exact fixture")
	}
	svc, e := New(db, "http://127.0.0.1:8080", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if e != nil {
		t.Fatal(e)
	}
	if e = svc.ConfigureOrdinaryPresence(ctx, "1"); e != nil {
		t.Fatal("actual owner startup", e)
	}
	pub, priv, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	f := &PresenceM071Fixture{db: db, service: svc, signer: platform.Signer{KeyID: "presence-fixture", Key: priv}, Verifier: platform.Verifier{Scope: scope, Audience: "messenger", Keys: map[string]ed25519.PublicKey{"presence-fixture": pub}}, Keys: presence.DirectKeys{Request: bytes.Repeat([]byte{7}, 32), Response: bytes.Repeat([]byte{8}, 32)}, Incarnation: inc, tokens: map[int64]string{}, hashes: map[int64][]byte{}}
	account := func(n string) int64 {
		t.Helper()
		var id int64
		if e := db.QueryRow(ctx, `INSERT INTO phara_accounts(email,activated_at) VALUES($1,clock_timestamp()) RETURNING id`, n+"@m071-presence.invalid").Scan(&id); e != nil {
			t.Fatal(e)
		}
		raw, hash := newToken()
		if e := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error { return createSession(ctx, tx, id, hash, time.Now(), false, sessionLifetime) }); e != nil {
			t.Fatal(e)
		}
		f.tokens[id], f.hashes[id] = raw, hash
		return id
	}
	f.Viewer, f.Target, f.Unknown, f.Outsider = account("viewer"), account("target"), account("unknown"), account("outsider")
	f.ViewerTicket = f.issue(t, ctx, f.Viewer)
	f.OutsiderTicket = f.issue(t, ctx, f.Outsider)
	reader, e := NewPlatformReader(db, "http://127.0.0.1:8080")
	if e != nil {
		t.Fatal(e)
	}
	f.facade, e = NewPlatformFacade(reader, PlatformConfig{Scope: scope, Signer: f.signer, Keys: f.Verifier.Keys, GatewayKey: bytes.Repeat([]byte{9}, 32), ServiceKey: bytes.Repeat([]byte{10}, 32), WorkspaceOrigin: "http://app:8080", MessengerOrigin: "http://messenger:8080"})
	if e != nil {
		t.Fatal(e)
	}
	serverTLS, clientTLS, pin := platform.NewPresenceM071MTLSMaterials(t)
	f.TLS = clientTLS
	// Exact fixed service hostname must resolve only loopback in the disposable
	// runner. Production constructor/client used unchanged; no dial override.
	ips, e := net.LookupIP("app")
	if e != nil || len(ips) == 0 {
		t.Fatal("fixture app alias", e)
	}
	for _, ip := range ips {
		if !ip.IsLoopback() {
			t.Fatal("nonloopback fixture app alias")
		}
	}
	server, e := svc.PrepareOrdinaryPresencePrivateServer(ctx, OrdinaryPresencePrivateConfig{TLS: serverTLS, Direct: &OrdinaryDirectPresenceConfig{Host: "app:8443", Incarnation: inc, PeerSPKI: pin, Keys: f.Keys, Verifier: f.Verifier, Members: true}})
	if e != nil {
		t.Fatal("actual private constructor", e)
	}
	listener, e := net.Listen("tcp4", "127.0.0.1:8443")
	if e != nil {
		t.Fatal(e)
	}
	go server.ServeTLS(listener, "", "")
	t.Cleanup(func() {
		c, stop := context.WithTimeout(context.Background(), 3*time.Second)
		defer stop()
		_ = server.Shutdown(c)
		_ = listener.Close()
	})
	return f
}
func (f *PresenceM071Fixture) issue(t *testing.T, ctx context.Context, id int64) string {
	t.Helper()
	var cap platform.Capability
	var expiry time.Time
	if e := f.db.QueryRow(ctx, `SELECT platform_session_id::text,platform_session_epoch,expires_at FROM phara_web_sessions WHERE account_id=$1 AND token_hash=$2`, id, f.hashes[id]).Scan(&cap.SessionID, &cap.SessionEpoch, &expiry); e != nil {
		t.Fatal(e)
	}
	cap.Subject = id
	cap.Permissions = []string{"messenger:access"}
	ticket, e := f.signer.Issue(cap, time.Now(), f.Verifier.Scope, expiry)
	if e != nil {
		t.Fatal(e)
	}
	return ticket
}
func (f *PresenceM071Fixture) Check(ctx context.Context, ticket string) (bool, error) {
	cap, e := f.Verifier.Verify(ticket, time.Now())
	if e != nil {
		return false, nil
	}
	return f.facade.reader.current(ctx, cap)
}
func (f *PresenceM071Fixture) PeopleJSON(ctx context.Context, ticket string, ids []int64) ([]byte, int) {
	body, _ := json.Marshal(map[string]any{"ticket": ticket, "query": "", "accountIds": ids})
	r := httptest.NewRequest("POST", "http://127.0.0.1/internal/platform/people", bytes.NewReader(body)).WithContext(ctx)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", "Bearer "+base64.StdEncoding.EncodeToString(f.facade.config.ServiceKey))
	w := httptest.NewRecorder()
	f.facade.people(w, r)
	return w.Body.Bytes(), w.Code
}
func (f *PresenceM071Fixture) Self(t *testing.T, ctx context.Context, account int64, method, path, body string, want int) []byte {
	t.Helper()
	mux := http.NewServeMux()
	f.service.Register(mux)
	r := httptest.NewRequest(method, f.service.origin+path, strings.NewReader(body)).WithContext(ctx)
	r.AddCookie(&http.Cookie{Name: f.service.cookieName("phara_session"), Value: f.tokens[account]})
	r.Header.Set("X-Phara-Account", strconv.FormatInt(account, 10))
	r.Header.Set("X-Phara-Presence-Scope", f.Verifier.Scope)
	r.Header.Set("Origin", f.service.origin)
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != want {
		t.Fatalf("actual self %s got %d want %d", path, w.Code, want)
	}
	return w.Body.Bytes()
}
func (f *PresenceM071Fixture) RevokeViewer(t *testing.T, ctx context.Context) {
	t.Helper()
	if tag, e := f.db.Exec(ctx, `DELETE FROM phara_web_sessions WHERE account_id=$1 AND token_hash=$2`, f.Viewer, f.hashes[f.Viewer]); e != nil || tag.RowsAffected() != 1 {
		t.Fatal("fixture revoke", e)
	}
}

// Synthetic clock-age one actual bound lease, not an invented status.
func (f *PresenceM071Fixture) ExpireTargetLease(t *testing.T, ctx context.Context) {
	t.Helper()
	tag, e := f.db.Exec(ctx, `UPDATE phara_presence_review_leases SET confirmed_at=clock_timestamp()-interval '2 minutes',expires_at=clock_timestamp()-interval '1 second' WHERE account_id=$1 AND incarnation=$2::uuid`, f.Target, f.Incarnation)
	if e != nil || tag.RowsAffected() != 1 {
		t.Fatal("fixture expire lease", e)
	}
}
