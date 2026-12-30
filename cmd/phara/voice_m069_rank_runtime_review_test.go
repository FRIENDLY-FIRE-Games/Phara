//go:build !phara_voice_m069_review

package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"github.com/jackc/pgx/v5/pgxpool"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Actual ordinary main run: startup/readiness and real ranked route auth, with
// synthetic restored PG only. Static files are placeholders, not UI proof.
func TestVoiceM069RestoredRankRuntimeReview(t *testing.T) {
	if os.Getenv("PHARA_VOICE_M069_SYNTHETIC_RESTORE") != "1" {
		t.Skip("explicit isolated review only")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	dsn := os.Getenv("DATABASE_URL")
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil || cfg.ConnConfig.Host != "restore-postgres" || cfg.ConnConfig.Database != "phara" || cfg.ConnConfig.User != "phara" {
		t.Fatal("wrong synthetic restore target")
	}
	db, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = checkSchema(ctx, db); err != nil {
		t.Fatal(err)
	}
	var account int64
	if err = db.QueryRow(ctx, `SELECT id FROM phara_accounts WHERE email='voice-review@example.test'`).Scan(&account); err != nil {
		t.Fatal(err)
	}
	var raw [32]byte
	if _, err = rand.Read(raw[:]); err != nil {
		t.Fatal(err)
	}
	token := base64.RawURLEncoding.EncodeToString(raw[:])
	digest := sha256.Sum256([]byte(token))
	if _, err = db.Exec(ctx, `INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,mfa_verified) VALUES($1,$2,now()+interval '1 hour',true)`, digest[:], account); err != nil {
		t.Fatal(err)
	}
	defer db.Exec(context.Background(), `DELETE FROM phara_web_sessions WHERE token_hash=$1`, digest[:])
	dir := t.TempDir()
	web := filepath.Join(dir, "web")
	if err = os.MkdirAll(filepath.Join(web, "messenger"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"index.html", "messenger/index.html", "messenger/app.js", "messenger/voice-shell.js", "messenger/voice-panel.css", "messenger/voice-social.css", "messenger/messenger.css", "messenger/message-actions.css", "app.css", "app.js", "emoji-catalog.json", "phara-icon.svg", "workspace-shell-worker.js"} {
		if err = os.WriteFile(filepath.Join(web, filepath.FromSlash(p)), []byte("synthetic fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	origin := "http://" + addr
	for k, v := range map[string]string{"PHARA_ADDR": addr, "PHARA_BASE_URL": origin, "PHARA_WEB_DIR": web, "PHARA_DATA_DIR": filepath.Join(dir, "data"), "PHARA_RANKED_ORDER_ENABLED": "1", "PHARA_AUTH_KEY": base64.StdEncoding.EncodeToString(raw[:]), "PHARA_OPENAI_API_KEY": "", "PHARA_AGENT_PREVIEW": "0", "PHARA_SMTP_ADDRESS": ""} {
		t.Setenv(k, v)
	}
	done := make(chan error, 1)
	go func() { done <- run(ctx, []string{"serve"}) }()
	defer func() {
		cancel()
		select {
		case e := <-done:
			if e != nil {
				t.Error("actual startup shutdown", e)
			}
		case <-time.After(5 * time.Second):
			t.Error("actual startup did not shut down")
		}
	}()
	c := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{Proxy: nil}}
	defer c.CloseIdleConnections()
	request := func(path, bound string, withCookie bool) (int, string, error) {
		r, e := http.NewRequestWithContext(ctx, "GET", origin+path, nil)
		if e != nil {
			return 0, "", e
		}
		if withCookie {
			r.AddCookie(&http.Cookie{Name: "phara_session", Value: token})
		}
		r.Header.Set("X-Phara-Account", bound)
		resp, e := c.Do(r)
		if e != nil {
			return 0, "", e
		}
		defer resp.Body.Close()
		b, e := io.ReadAll(io.LimitReader(resp.Body, 8192))
		return resp.StatusCode, string(b), e
	}
	deadline := time.Now().Add(20 * time.Second)
	for {
		code, _, e := request("/readyz", "", false)
		if e == nil && code == 200 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("M069 main readiness not achieved")
		}
		time.Sleep(100 * time.Millisecond)
	}
	bound := strconv.FormatInt(account, 10)
	code, body, err := request("/api/auth/rank-capabilities", bound, true)
	if err != nil || code != 200 || !strings.Contains(body, `"personalRail":true`) {
		t.Fatal("actual ranked capabilities not admitted", code, err)
	}
	code, _, err = request("/api/auth/navigation/tabs-order", bound, true)
	if err != nil || code != 200 {
		t.Fatal("actual ranked rail not admitted", code, err)
	}
	code, _, err = request("/api/auth/rank-capabilities", strconv.FormatInt(account+1, 10), true)
	if err != nil || code != 401 {
		t.Fatal("wrong account rank request not denied", code, err)
	}
	code, _, err = request("/api/auth/rank-capabilities", bound, false)
	if err != nil || code != 401 {
		t.Fatal("missing current session rank request not denied", code, err)
	}
	if _, err = db.Exec(ctx, `ALTER TABLE phara_draft_voice_runtime_bindings ADD COLUMN startup_drift_review boolean`); err != nil {
		t.Fatal(err)
	}
	defer db.Exec(context.Background(), `ALTER TABLE phara_draft_voice_runtime_bindings DROP COLUMN IF EXISTS startup_drift_review`)
	code, _, err = request("/readyz", "", false)
	if err != nil || code != 503 {
		t.Fatal("drifted schema readiness not denied", code, err)
	}
	code, _, err = request("/api/auth/rank-capabilities", bound, true)
	if err != nil || code != 503 {
		t.Fatal("drifted schema rank route not denied", code, err)
	}
	if _,err=db.Exec(ctx,"ALTER TABLE phara_draft_voice_runtime_bindings DROP COLUMN startup_drift_review");err!=nil{t.Fatal(err)}
	if _,err=db.Exec(ctx,"GRANT SELECT ON phara_draft_voice_runtime_bindings TO PUBLIC");err!=nil{t.Fatal(err)}
	defer db.Exec(context.Background(),"REVOKE SELECT ON phara_draft_voice_runtime_bindings FROM PUBLIC")
	code,_,err=request("/readyz","",false);if err!=nil||code!=503{t.Fatal("owner ACL drift readiness not denied",code,err)}
	code,_,err=request("/api/auth/rank-capabilities",bound,true);if err!=nil||code!=503{t.Fatal("owner ACL drift ranked route not denied",code,err)}
	if _,err=db.Exec(ctx,"REVOKE SELECT ON phara_draft_voice_runtime_bindings FROM PUBLIC");err!=nil{t.Fatal(err)}
	code,_,err=request("/readyz","",false);if err!=nil||code!=200{t.Fatal("exact restored ACL readiness unavailable",code,err)}
	t.Log("PASS actual restored main rank startup/readiness, authenticated routes, current schema and owner ACL drift denial")
}
