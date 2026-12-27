package auth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"github.com/jackc/pgx/v5/pgxpool"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"testing"
	"time"
)

func TestOwnCurrentSessionMetadataContract(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	expiry := now.Add(42 * time.Minute)
	dto, ok := ownCurrentSessionSnapshot(7, now, expiry)
	if !ok || dto.AccountID != 7 || !dto.ExpiresAt.Equal(expiry) || !dto.AsOf.Equal(now) {
		t.Fatal("wrong current expiry projection")
	}
	raw, err := json.Marshal(dto)
	if err != nil {
		t.Fatal("cannot encode current metadata")
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || len(fields) != 3 || fields["accountId"] == nil || fields["asOf"] == nil || fields["expiresAt"] == nil {
		t.Fatal("unexpected metadata fields")
	}
	if _, ok := ownCurrentSessionSnapshot(7, now, now); ok {
		t.Fatal("expired metadata cannot display")
	}
	for _, values := range [][]string{nil, {"0"}, {"07"}, {"+7"}, {"7", "7"}, {"invalid"}} {
		if ownCurrentSessionActor(values) != 0 {
			t.Fatal("noncanonical actor binding")
		}
	}
	if ownCurrentSessionActor([]string{"7"}) != 7 {
		t.Fatal("canonical bound actor rejected")
	}
	// Check registered production routing without invoking an auth handler.
	mux := http.NewServeMux()
	(&Service{}).Register(mux)
	_, pattern := mux.Handler(httptest.NewRequest(http.MethodGet, ownCurrentSessionRoute, nil))
	if pattern != "GET "+ownCurrentSessionRoute {
		t.Fatal("current-session route not registered")
	}
}

// The opt-in fixture uses a freshly migrated synthetic database only. It
// creates ordinary fixture rows, not a login, recovery, revoke or role test.
func TestOwnCurrentSessionMetadataPostgres(t *testing.T) {
	dsn := os.Getenv("PHARA_TEST_OWN_CURRENT_SESSION_URL")
	if dsn == "" {
		t.Skip("requires fresh migrated disposable PostgreSQL fixture")
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil || cfg.ConnConfig.Host != "127.0.0.1" || cfg.ConnConfig.Database != "phara_current_session_fixture" || len(cfg.ConnConfig.Fallbacks) != 0 {
		t.Fatal("not exact isolated current session fixture")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	db, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal("synthetic database unavailable")
	}
	defer db.Close()
	var empty bool
	if err = db.QueryRow(ctx, `SELECT NOT EXISTS(SELECT 1 FROM phara_accounts)`).Scan(&empty); err != nil || !empty {
		t.Fatal("current session requires freshly migrated empty fixture")
	}
	var actor int64
	if err = db.QueryRow(ctx, `INSERT INTO phara_accounts(email,activated_at,totp_secret) VALUES('session-draft@example.test',now(),'') RETURNING id`).Scan(&actor); err != nil {
		t.Fatal("synthetic actor creation failed")
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	expiry := now.Add(42 * time.Minute)
	otherExpiry := now.Add(81 * time.Minute)
	token, digest := newToken()
	_, otherDigest := newToken()
	if _, err = db.Exec(ctx, `INSERT INTO phara_web_sessions(token_hash,account_id,expires_at) VALUES($1,$2,$3),($4,$2,$5)`, digest, actor, expiry, otherDigest, otherExpiry); err != nil {
		t.Fatal("synthetic current sessions creation failed")
	}
	service, err := New(db, "http://127.0.0.1:18080", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if err != nil {
		t.Fatal("synthetic service initialization failed")
	}
	service.now = func() time.Time { return now }
	mux := http.NewServeMux()
	service.Register(mux)
	_, pattern := mux.Handler(httptest.NewRequest(http.MethodGet, ownCurrentSessionRoute, nil))
	if pattern != "GET "+ownCurrentSessionRoute {
		t.Fatal("current session route not registered")
	}
	req := httptest.NewRequest(http.MethodGet, ownCurrentSessionRoute, nil)
	req.Header.Set("X-Phara-Account", strconv.FormatInt(actor, 10))
	req.AddCookie(&http.Cookie{Name: "phara_session", Value: token})
	result := httptest.NewRecorder()
	mux.ServeHTTP(result, req)
	if result.Code != http.StatusOK || result.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("unexpected current metadata HTTP %d", result.Code)
	}
	var got ownCurrentSessionMetadata
	var fields map[string]json.RawMessage
	if json.Unmarshal(result.Body.Bytes(), &got) != nil || json.Unmarshal(result.Body.Bytes(), &fields) != nil || len(fields) != 3 || got.AccountID != actor || !got.AsOf.Equal(now) || !got.ExpiresAt.Equal(expiry) || got.ExpiresAt.Equal(otherExpiry) {
		t.Fatal("not exact current session metadata")
	}
}
