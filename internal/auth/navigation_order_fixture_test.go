package auth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Actual M068 domain fixture; normal mounting/admission is tested separately.
func TestWorkspaceRailOrderFixture(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	db, cleanup := newRankDomainFixture(t, ctx, "rail")
	defer cleanup()
	query := func(sql string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	query(`INSERT INTO phara_accounts(email,activated_at,totp_secret) VALUES('a@example.test',now(),''),('b@example.test',now(),''),('service@example.test',now(),''); INSERT INTO phara_service_accounts(account_id,name) VALUES(3,'service')`)
	query(`INSERT INTO phara_navigation_preferences(account_id,visible_tabs,recent_spaces) VALUES(1,ARRAY['tasks','overview','search'],ARRAY[7]::bigint[])`)
	applyRankM068Fixture(t, ctx, db)
	tokens := make([]string, 4)
	for id := 1; id <= 3; id++ {
		token, digest := newToken()
		tokens[id] = token
		query(`INSERT INTO phara_web_sessions(token_hash,account_id,expires_at) VALUES($1,$2,now()+interval '1 hour')`, digest, id)
	}
	const origin = "http://127.0.0.1:18095"
	app, err := New(db, origin, base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	app.registerNavigation(mux)
	mux.HandleFunc("GET /fixture/rail", app.readRailOrder)
	mux.HandleFunc("PUT /fixture/rail", app.sameOrigin(app.setRailOrder))
	req := func(id int, method, route, body, from, bound string, want int) railOrderState {
		t.Helper()
		r := httptest.NewRequestWithContext(ctx, method, origin+route, strings.NewReader(body))
		r.Header.Set("Origin", from)
		r.Header.Set("Content-Type", "application/json")
		if id > 0 {
			r.AddCookie(&http.Cookie{Name: "phara_session", Value: tokens[id]})
		}
		if bound == "" && id > 0 {
			bound = strconv.Itoa(id)
		}
		if bound != "missing" && bound != "" {
			r.Header.Set("X-Phara-Account", bound)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s got %d want %d %s", method, route, w.Code, want, w.Body.String())
		}
		var p railOrderState
		_ = json.Unmarshal(w.Body.Bytes(), &p)
		return p
	}
	route := "/fixture/rail"
	cmd := `{"expectedVersion":1,"source":"tasks","anchor":{"key":"overview","side":"before"}}`
	req(0, "GET", route, "", origin, "", 401)
	req(1, "GET", route, "", origin, "missing", 401)
	req(3, "GET", route, "", origin, "", 401)
	req(1, "PUT", route, cmd, "https://foreign.invalid", "", 403)
	req(2, "PUT", route, cmd, origin, "1", 401)
	req(1, "PUT", route, `{"expectedVersion":1,"source":"tasks","anchor":{"key":"overview","side":"before"},"accountId":2}`, origin, "", 400)
	app.DisableTasks()
	req(1, "PUT", route, cmd, origin, "", 400)
	app.tasksDisabled = false
	if p := req(1, "PUT", route, cmd, origin, "", 200); p.TabsVersion != 2 || !slices.Equal(p.TabOrder, []string{"tasks", "documents", "overview"}) {
		t.Fatalf("wrong ACK %+v", p)
	}
	req(1, "PUT", route, cmd, origin, "", 409)
	if p := req(2, "GET", route, "", origin, "", 200); p.TabsVersion != 1 || !slices.Equal(p.TabOrder, defaultSidebarTabs) {
		t.Fatalf("cross-account state %+v", p)
	}
	req(1, "PUT", "/api/auth/navigation/tabs", `{"visibleTabs":["overview","documents","tasks"]}`, origin, "", 200)
	if p := req(1, "GET", route, "", origin, "", 200); p.TabsVersion != 3 || !slices.Equal(p.TabOrder, []string{"tasks", "documents", "overview"}) {
		t.Fatalf("legacy overwrite %+v", p)
	}

	t.Log("PASS actual M068 rail domain regression assertions")
}

// The current schema and production route table must remain OFF by default.
func TestWorkspaceRailOrderNotRegistered(t *testing.T) {
	app := &Service{}
	mux := http.NewServeMux()
	app.registerNavigation(mux)
	for _, method := range []string{"GET", "PUT"} {
		r := httptest.NewRequest(method, "http://localhost/api/auth/navigation/tabs-order", nil)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != 404 {
			t.Fatalf("dormant route mounted: %s %d", method, w.Code)
		}
	}
}
