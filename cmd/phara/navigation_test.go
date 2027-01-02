package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func verifyNavigationPreferences(t *testing.T, ctx context.Context, db *pgxpool.Pool, mux *http.ServeMux, tokens []string) {
	t.Helper()
	type prefs struct {
		VisibleTabs  []string
		RecentSpaces []int64
	}
	req := func(actor int, method, path, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequestWithContext(ctx, method, "http://127.0.0.1:8080"+path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", "http://127.0.0.1:8080")
		if actor >= 0 {
			r.AddCookie(&http.Cookie{Name: "phara_session", Value: tokens[actor]})
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("navigation %s %s: got %d want %d %s", method, path, w.Code, status, w.Body.String())
		}
		return w
	}
	get := func(actor int) prefs {
		var p prefs
		if err := json.Unmarshal(req(actor, "GET", "/api/auth/navigation", "", 200).Body.Bytes(), &p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	conditional := func(actor int, tag string, status int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:8080/api/auth/navigation", nil)
		r.Header.Set("X-Phara-Personal-Page-Cache", "1")
		r.Header.Set("If-None-Match", tag)
		if actor >= 0 { r.AddCookie(&http.Cookie{Name:"phara_session",Value:tokens[actor]}) }
		w := httptest.NewRecorder()
		mux.ServeHTTP(w,r)
		if w.Code!=status {t.Fatalf("conditional navigation: got %d want %d",w.Code,status)}
		return w
	}
	initialTag:=conditional(1,"",200).Header().Get("ETag")
	if initialTag==""||conditional(1,initialTag,304).Body.Len()!=0||conditional(2,initialTag,200).Header().Get("ETag")==initialTag||conditional(-1,initialTag,401).Header().Get("ETag")!="" {t.Fatal("navigation conditional ACL/account mismatch")}
	req(-1, "GET", "/api/auth/navigation", "", 401)
	req(-1, "PUT", "/api/auth/navigation/tabs", `{"visibleTabs":[]}`, 401)
	if p := get(1); !reflect.DeepEqual(p.VisibleTabs, []string{"overview", "documents", "tasks"}) || len(p.RecentSpaces) != 0 {
		t.Fatalf("default navigation: %+v", p)
	}
	// Legacy persisted preferences can have enabled or disabled top-bar duplicates.
	// Keep exactly the remaining choices, never re-enable a hidden workspace tab.
	if _, err := db.Exec(ctx, `INSERT INTO phara_navigation_preferences (account_id,visible_tabs)
		VALUES (2,ARRAY['documents','notifications','settings']::text[])`); err != nil {
		t.Fatal(err)
	}
	if p := get(1); !reflect.DeepEqual(p.VisibleTabs, []string{"documents"}) {
		t.Fatalf("legacy tabs were not normalized: %+v", p)
	}
	req(1, "PUT", "/api/auth/navigation/tabs", `{"visibleTabs":["overview","search","tasks"]}`, 200)
	if p := get(1); !reflect.DeepEqual(p.VisibleTabs, []string{"overview", "tasks"}) {
		t.Fatalf("saved tabs: %+v", p)
	}
	var persisted []string
	if err := db.QueryRow(ctx, `SELECT visible_tabs FROM phara_navigation_preferences WHERE account_id=2`).Scan(&persisted); err != nil || !reflect.DeepEqual(persisted, []string{"overview", "tasks"}) {
		t.Fatalf("obsolete duplicates were persisted: %v, %v", persisted, err)
	}
	req(1, "PUT", "/api/auth/navigation/tabs", `{"visibleTabs":["notifications","search","settings"]}`, 200)
	if p := get(1); len(p.VisibleTabs) != 0 || p.VisibleTabs == nil {
		t.Fatalf("legacy-only choices should remain empty: %+v", p)
	}
	if p := get(2); !reflect.DeepEqual(p.VisibleTabs, []string{"overview", "documents", "tasks"}) {
		t.Fatalf("account isolation: %+v", p)
	}
	req(1, "PUT", "/api/auth/navigation/tabs", `{"visibleTabs":["overview","overview"]}`, 400)
	req(1, "PUT", "/api/auth/navigation/tabs", `{"visibleTabs":["invalid"]}`, 400)
	req(1, "PUT", "/api/auth/navigation/tabs", `{"visibleTabs":[]}`, 200)
	if p := get(1); len(p.VisibleTabs) != 0 || p.VisibleTabs == nil {
		t.Fatalf("empty tabs not retained: %+v", p)
	}
	// Space emoji belong to the space, are readable by its members, and are writable only by managers.
	req(-1, "PUT", "/api/spaces/1/emoji", `{"emoji":"🚀"}`, 401)
	req(1, "PUT", "/api/spaces/1/emoji", `{"emoji":"🚀"}`, 404)
	req(2, "PUT", "/api/spaces/1/emoji", `{"emoji":"🚀"}`, 404)
	req(0, "PUT", "/api/spaces/1/emoji", `{"emoji":"<img>"}`, 400)
	req(0, "PUT", "/api/spaces/1/emoji", `{}`, 400)
	req(0, "PUT", "/api/spaces/1/emoji", `{"emoji":"👩🏽‍💻"}`, 200)
	for _, route := range []string{"/api/spaces", "/api/spaces/1"} {
		if contents := req(2, "GET", route, "", 200).Body.String(); !strings.Contains(contents, `"emoji":"👩🏽‍💻"`) {
			t.Fatalf("space emoji missing in %s: %s", route, contents)
		}
	}
	req(0, "PUT", "/api/spaces/1/emoji", `{"emoji":""}`, 200)
	req(2, "POST", "/api/spaces/2/visit", `{}`, 404)
	req(3, "POST", "/api/spaces/1/visit", `{}`, 404)
	req(1, "POST", "/api/spaces/1/visit", `{}`, 200)
	req(1, "POST", "/api/spaces/2/visit", `{}`, 200)
	req(1, "POST", "/api/spaces/1/visit", `{}`, 200)
	if p := get(1); !reflect.DeepEqual(p.RecentSpaces, []int64{1, 2}) {
		t.Fatalf("recent order: %+v", p)
	}
	if p := get(2); len(p.RecentSpaces) != 0 {
		t.Fatalf("recent leak: %+v", p)
	}
	// Seed temporary manage-only spaces using explicit IDs, leaving the fixture identity sequence untouched.
	if _, err := db.Exec(ctx, `INSERT INTO phara_spaces(id,name,owner_id) OVERRIDING SYSTEM VALUE
        SELECT n,'Navigation fixture '||n,1 FROM generate_series(10001,10006) n`); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := db.Exec(ctx, `DELETE FROM phara_spaces WHERE id BETWEEN 10001 AND 10006;
        DELETE FROM phara_navigation_preferences WHERE account_id IN (1,2)`); err != nil {
			t.Error(err)
		}
	}()
	for id := 10001; id <= 10006; id++ {
		req(0, "POST", fmt.Sprintf("/api/spaces/%d/visit", id), `{}`, 200)
	}
	if p := get(0); !reflect.DeepEqual(p.RecentSpaces, []int64{10006, 10005, 10004, 10003, 10002}) {
		t.Fatalf("recent limit: %+v", p)
	}
	spaceTag:=conditional(0,"",200).Header().Get("ETag")
	if spaceTag==""||conditional(0,spaceTag,304).Body.Len()!=0 {t.Fatal("current recent spaces not conditionally reusable")}
	if _, err := db.Exec(ctx, `DELETE FROM phara_spaces WHERE id=10006`); err != nil {
		t.Fatal(err)
	}
	if conditional(0,spaceTag,200).Header().Get("ETag")==spaceTag {t.Fatal("deleted recent space retained old validator")}
	if p := get(0); !reflect.DeepEqual(p.RecentSpaces, []int64{10005, 10004, 10003, 10002}) {
		t.Fatalf("deleted space leaked: %+v", p)
	}
}
