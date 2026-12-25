package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func verifyProfileIdentity(t *testing.T, ctx context.Context, mux *http.ServeMux, tokens []string) {
	t.Helper()
	type profile struct {
		ID, Version, AvatarRevision           int64
		Email, Handle, DisplayName, AvatarURL string
	}
	const route = "/api/auth/profile"
	call := func(actor int, method, path string, body []byte, origin string, status int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequestWithContext(ctx, method, "http://127.0.0.1:8080"+path, bytes.NewReader(body))
		if actor >= 0 {
			req.AddCookie(&http.Cookie{Name: "phara_session", Value: tokens[actor]})
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", origin)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != status {
			t.Fatalf("%s %s actor %d: %d want %d %s", method, path, actor, rec.Code, status, rec.Body.String())
		}
		return rec
	}
	origin := "http://127.0.0.1:8080"
	jsonCall := func(actor int, method, path, body string, status int) profile {
		rec := call(actor, method, path, []byte(body), origin, status)
		var result profile
		if status == 200 && path == route {
			if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
		}
		return result
	}
	original := jsonCall(1, "GET", route, "", 200)
	if original.Handle != "editor" || original.ID != 2 || original.Version != 1 {
		t.Fatalf("activation profile: %+v", original)
	}
	jsonCall(-1, "GET", route, "", 401)
	jsonCall(1, "PUT", route, `{"handle":"@Reader","displayName":"Forbidden","version":1}`, 409)
	jsonCall(1, "PUT", route, `{"handle":"all","displayName":"Forbidden","version":1}`, 400)
	jsonCall(1, "PUT", route, `{"handle":"valid","displayName":"Forbidden","version":1,"id":3}`, 400)
	call(1, "PUT", route, []byte(`{"handle":"mine","displayName":"Mine","version":1}`), "https://foreign.test", 403)
	updated := jsonCall(1, "PUT", route, `{"handle":"@My.Editor","displayName":"Роман","version":1}`, 200)
	if updated.Handle != "my.editor" || updated.DisplayName != "Роман" || updated.ID != original.ID || updated.Email != original.Email {
		t.Fatalf("updated identity: %+v", updated)
	}
	jsonCall(1, "PUT", route, `{"handle":"another","displayName":"Mine","version":1}`, 409)
	search := call(1, "GET", "/api/spaces/1/people/mention-targets?q=MY.ED", nil, origin, 200)
	if !strings.Contains(search.Body.String(), `"handle":"my.editor"`) || strings.Contains(search.Body.String(), "@example.test") {
		t.Fatalf("scoped search: %s", search.Body)
	}
	call(2, "GET", "/api/spaces/1/people/mention-targets?q=editor", nil, origin, 403)
	call(3, "GET", "/api/spaces/1/people/mention-targets?q=editor", nil, origin, 404)
	outside := call(1, "GET", "/api/spaces/1/people/mention-targets?q=outsider", nil, origin, 200)
	if outside.Body.String() != "[]\n" && strings.TrimSpace(outside.Body.String()) != "[]" {
		t.Fatal("outsider leaked", outside.Body)
	}
	var pngBytes bytes.Buffer
	src := image.NewNRGBA(image.Rect(0, 0, 9, 5))
	src.SetNRGBA(3, 2, color.NRGBA{255, 0, 0, 255})
	if err := png.Encode(&pngBytes, src); err != nil {
		t.Fatal(err)
	}
	upload := fmt.Sprintf("%s/avatar?version=%d", route, updated.Version)
	call(1, "POST", upload, []byte("<svg/>"), origin, 400)
	call(1, "POST", upload, pngBytes.Bytes(), origin, 200)
	avatar := jsonCall(1, "GET", route, "", 200)
	if avatar.AvatarURL == "" || avatar.AvatarRevision != 1 {
		t.Fatalf("avatar: %+v", avatar)
	}
	binary := call(2, "GET", "/api/spaces/1/people/2/avatar?rev=1", nil, origin, 200)
	cfg, err := png.DecodeConfig(binary.Body)
	if err != nil || cfg.Width != 256 || cfg.Height != 256 || binary.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatal(cfg, err, binary.Header())
	}
	call(3, "GET", "/api/spaces/1/people/2/avatar?rev=1", nil, origin, 404)
	call(2, "GET", "/api/spaces/1/people/4/avatar?rev=1", nil, origin, 404)
	call(1, "DELETE", upload, nil, origin, 409)
	call(1, "DELETE", fmt.Sprintf("%s/avatar?version=%d", route, avatar.Version), nil, origin, 200)
	call(2, "GET", "/api/spaces/1/people/2/avatar?rev=1", nil, origin, 404)
	removed := jsonCall(1, "GET", route, "", 200)
	if removed.AvatarURL != "" {
		t.Fatal("avatar not removed")
	}
	jsonCall(1, "PUT", route, fmt.Sprintf(`{"handle":%q,"displayName":%q,"version":%d}`, original.Handle, original.DisplayName, removed.Version), 200)
}

func verifyInlineCommentIdentity(t *testing.T, request func(int, string, string, string) *httptest.ResponseRecorder) {
	t.Helper()
	send := func(actor int, method, path, body string, status int, out any) {
		t.Helper()
		rec := request(actor, method, path, body)
		if rec.Code != status {
			t.Fatalf("%s %s: %d want %d %s", method, path, rec.Code, status, rec.Body)
		}
		if out != nil {
			if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
	}
	var card struct{ ID int64 }
	send(1, "POST", "/api/spaces/2/tasks", `{"title":"Inline person fixture"}`, 201, &card)
	route := fmt.Sprintf("/api/spaces/2/tasks/%d/comments", card.ID)
	var profile struct {
		Version             int64
		Handle, DisplayName string
	}
	send(2, "GET", "/api/auth/profile", "", 200, &profile)
	original := profile
	var comment struct {
		ID, Version  int64
		BodyMentions []struct{ AccountID int64 }
		Mentions     []struct {
			ID                  int64
			Handle, DisplayName string
		}
	}
	body := `{"requestId":"identity-inline","body":"😀 @reader привет","bodyMentions":[{"start":2,"end":9,"accountId":3,"handleSnapshot":"reader"}]}`
	send(1, "POST", route, body, 200, &comment)
	if len(comment.BodyMentions) != 1 || comment.BodyMentions[0].AccountID != 3 || len(comment.Mentions) != 1 || comment.Mentions[0].ID != 3 {
		t.Fatalf("anchor lost: %+v", comment)
	}
	commentPath := fmt.Sprintf("%s/%d", route, comment.ID)
	send(1, "PUT", commentPath, `{"body":"Legacy change","version":1}`, 409, nil)
	send(2, "PUT", "/api/auth/profile", fmt.Sprintf(`{"handle":"renamed-reader","displayName":"Новое имя","version":%d}`, profile.Version), 200, &profile)
	send(1, "POST", route, `{"requestId":"forged","body":"@reader","bodyMentions":[{"start":0,"end":7,"accountId":3,"handleSnapshot":"reader"}]}`, 400, nil)
	send(1, "PUT", commentPath, `{"body":"😀 @reader изменён","version":1,"bodyMentions":[{"start":2,"end":9,"accountId":3,"handleSnapshot":"reader"}]}`, 200, &comment)
	if len(comment.Mentions) != 1 || comment.Mentions[0].ID != 3 || comment.Mentions[0].Handle != "renamed-reader" || comment.Mentions[0].DisplayName != "Новое имя" {
		t.Fatalf("rename retargeted: %+v", comment)
	}
	send(2, "PUT", "/api/auth/profile", fmt.Sprintf(`{"handle":%q,"displayName":%q,"version":%d}`, original.Handle, original.DisplayName, profile.Version), 200, nil)
}

func TestProfileIdentityBackfill(t *testing.T) {
	dsn := os.Getenv("PHARA_TEST_TASKS_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires isolated PostgreSQL fixture")
	}
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	if config.ConnConfig.Host != "127.0.0.1" || config.ConnConfig.Database != "phara_tasks_fixture" {
		t.Fatal("not isolated fixture")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	admin, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	schema := fmt.Sprintf("profile_identity_%d", time.Now().UnixNano())
	if _, err = admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		_, _ = admin.Exec(cleanup, "DROP SCHEMA "+schema+" CASCADE")
	}()
	fixture := config.Copy()
	fixture.ConnConfig.RuntimeParams["search_path"] = schema
	db, err := pgxpool.NewWithConfig(ctx, fixture)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// Build the exact previous schema before adding the profile migration.
	for _, migration := range []string{migration001, migration002, migration003, migration004, migration005, migration006, migration007, migration008, migration009, migration010, migration011, migration012, migration013, migration014, migration015, migration016, migration017, migration018, migration019, migration020, migration021, migration022, migration023, migration024, migration025, migration026, migration027, migration028, migration029, migration030, migration031, migration032, migration033, migration034, migration035, migration036, migration037, migration038, migration039, migration040, migration041, migration042, migration043, migration044, migration045, migration046, migration047, migration048, migration049, migration050, migration051, migration052, migration053, migration054, migration055, migration056, migration057, migration058} {
		if _, err = db.Exec(ctx, migration); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = db.Exec(ctx, `INSERT INTO phara_accounts(email,activated_at,totp_secret) VALUES('ivan@a.test',now(),''),('ivan@b.test',now(),''),('ivan_2@c.test',now(),''),('everyone@d.test',now(),''),('pending@d.test',NULL,'')`); err != nil {
		t.Fatal(err)
	}
	if err = migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	var tags string
	if err = db.QueryRow(ctx, `SELECT string_agg(handle,',' ORDER BY account_id) FROM phara_account_profiles`).Scan(&tags); err != nil {
		t.Fatal(err)
	}
	if tags != "ivan,ivan_3,ivan_2,user" {
		t.Fatal("backfill collision:", tags)
	}
	if _, err = db.Exec(ctx, `UPDATE phara_accounts SET activated_at=now() WHERE email='pending@d.test'`); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRow(ctx, `SELECT handle FROM phara_account_profiles WHERE account_id=5`).Scan(&tags); err != nil || tags != "pending" {
		t.Fatal(tags, err)
	}
}
