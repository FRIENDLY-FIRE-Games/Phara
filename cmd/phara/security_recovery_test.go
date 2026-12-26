package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/auth"
)

func verifyAccountRecoverySecurity(t *testing.T, ctx context.Context, db *pgxpool.Pool, app *auth.Service, mux *http.ServeMux) {
	t.Helper()
	const origin = "http://127.0.0.1:8080"
	app.RegisterAccountMail(ctx, mux, auth.SMTP{})
	token := func(n byte) string { b := make([]byte, 32); b[0] = n; return base64.RawURLEncoding.EncodeToString(b) }
	hash := func(s string) []byte { b := sha256.Sum256([]byte(s)); return b[:] }
	var id int64
	if err := db.QueryRow(ctx, `INSERT INTO phara_accounts(email,activated_at) VALUES ('recovery-security@example.test',now()) RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	session := token(201)
	if _, err := db.Exec(ctx, `INSERT INTO phara_web_sessions(token_hash,account_id,expires_at) VALUES ($1,$2,now()+interval '1 hour')`, hash(session), id); err != nil {
		t.Fatal(err)
	}
	request := func(method, path, body, cookie, bearer string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequestWithContext(ctx, method, origin+path, strings.NewReader(body))
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/json")
		if cookie != "" {
			r.AddCookie(&http.Cookie{Name: "phara_session", Value: cookie})
		}
		if bearer != "" {
			r.Header.Set("Authorization", "Bearer "+bearer)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: HTTP %d want %d: %s", method, path, w.Code, want, w.Body)
		}
		return w
	}
	request("GET", "/api/auth/session", "", session, "", 200)
	if _, err := db.Exec(ctx, `UPDATE phara_accounts SET activated_at=NULL WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	request("GET", "/api/auth/session", "", session, "", 401)
	if _, err := db.Exec(ctx, `UPDATE phara_accounts SET activated_at=now() WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	verifier := token(202)
	challenge := base64.RawURLEncoding.EncodeToString(hash(verifier))
	redirect := "http://127.0.0.1:54321/callback"
	authorize := func() string {
		t.Helper()
		body := fmt.Sprintf(`{"redirectURI":%q,"challenge":%q,"state":%q}`, redirect, challenge, token(203))
		w := request("POST", "/api/auth/cli/authorize", body, session, "", 200)
		var v struct{ Redirect string }
		if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		u, err := url.Parse(v.Redirect)
		if err != nil {
			t.Fatal(err)
		}
		return u.Query().Get("code")
	}
	exchange := func(code string, want int) *httptest.ResponseRecorder {
		t.Helper()
		body := fmt.Sprintf(`{"redirectURI":%q,"code":%q,"verifier":%q}`, redirect, code, verifier)
		return request("POST", "/api/v1/auth/token", body, "", "", want)
	}
	var credential struct{ Token string }
	if err := json.Unmarshal(exchange(authorize(), 200).Body.Bytes(), &credential); err != nil || credential.Token == "" {
		t.Fatal("credential issuance failed", err)
	}
	pending := authorize()
	recovery := token(204)
	if _, err := db.Exec(ctx, `INSERT INTO phara_account_recovery(account_id,kind,token_hash,issued_at,expires_at) VALUES ($1,'password',$2,now(),now()+interval '1 hour')`, id, hash(recovery)); err != nil {
		t.Fatal(err)
	}
	request("POST", "/api/auth/password-reset/complete", fmt.Sprintf(`{"token":%q,"password":"new synthetic password 1234","confirmation":"new synthetic password 1234"}`, recovery), "", "", 200)
	request("GET", "/api/auth/session", "", session, "", 401)
	exchange(pending, 401)
	request("GET", "/api/v1/spaces/1/tasks", "", "", credential.Token, 401)
	var count int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM phara_cli_connections WHERE account_id=$1`, id).Scan(&count); err != nil || count != 0 {
		t.Fatal("recovery must revoke CLI connections", count, err)
	}
}
