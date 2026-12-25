package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func verifyTaskDescriptionMentions(t *testing.T, ctx context.Context, db *pgxpool.Pool, mux http.Handler, request func(int, string, string, string) *httptest.ResponseRecorder) {
	t.Helper()
	var space, target int64
	if err := db.QueryRow(ctx, `INSERT INTO phara_spaces(name,owner_id) VALUES('Description source',1) RETURNING id`).Scan(&space); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `INSERT INTO phara_spaces(name,owner_id) VALUES('Description target',1) RETURNING id`).Scan(&target); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{space, target} {
		if _, err := db.Exec(ctx, `INSERT INTO phara_space_domains(space_id,domain) VALUES($1,'example.test');`, id); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, `INSERT INTO phara_space_teams(space_id,team_id,role) VALUES($1,1,'editor')`, id); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(ctx, `INSERT INTO phara_space_teams(space_id,team_id,role) VALUES($1,2,'reader')`, space); err != nil {
		t.Fatal(err)
	}
	base := fmt.Sprintf("/api/spaces/%d/tasks", space)
	dest := fmt.Sprintf("/api/spaces/%d/tasks", target)
	send := func(actor int, method, route, body string, status int, result any) {
		t.Helper()
		resp := request(actor, method, route, body)
		if resp.Code != status {
			t.Fatalf("%s %s got %d want %d %s", method, route, resp.Code, status, resp.Body)
		}
		if result != nil {
			if err := json.Unmarshal(resp.Body.Bytes(), result); err != nil {
				t.Fatal(err)
			}
		}
	}
	send(0, "PUT", base+"/settings", `{"code":"DM"}`, 200, nil)
	send(0, "PUT", dest+"/settings", `{"code":"DMT"}`, 200, nil)
	type anchor struct {
		Start, End     int
		AccountID      int64
		HandleSnapshot string
	}
	type person struct {
		ID                  int64
		Handle, DisplayName string
	}
	type detail struct {
		ID, Version         int64
		Number, Description string
		DescriptionMentions []anchor
		DescriptionBody     json.RawMessage
		DescriptionPeople   map[string]person
		History             []struct {
			DescriptionChange *struct {
				From, To                 string
				FromMentions, ToMentions []anchor
			}
		}
	}
	var readerHandle, readerName, outsiderHandle string
	var readerVersion int64
	if err := db.QueryRow(ctx, `SELECT handle,display_name,version FROM phara_account_profiles WHERE account_id=3`).Scan(&readerHandle, &readerName, &readerVersion); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `SELECT handle FROM phara_account_profiles WHERE account_id=4`).Scan(&outsiderHandle); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := db.Exec(ctx, `UPDATE phara_account_profiles SET handle=$1 WHERE account_id=4`, outsiderHandle); err != nil {
			t.Error(err)
		}
		if _, err := db.Exec(ctx, `UPDATE phara_account_profiles SET handle=$1,display_name=$2,version=$3 WHERE account_id=3`, readerHandle, readerName, readerVersion); err != nil {
			t.Error(err)
		}
	}()
	route := fmt.Sprintf("/api/spaces/%d/people/mention-targets?q=%s", space, readerHandle)
	var people []person
	send(1, "GET", route, "", 200, &people)
	if len(people) != 1 || people[0].ID != 3 {
		t.Fatalf("target lookup %+v", people)
	}
	send(2, "GET", route, "", 403, nil)
	send(3, "GET", route, "", 404, nil)
	text := "К🙂 @" + readerHandle
	end := 3 + 1 + len([]rune(readerHandle))
	a := fmt.Sprintf(`[{"start":3,"end":%d,"accountId":3,"handleSnapshot":%q}]`, end, readerHandle)
	body := func(title string, anchors string) string {
		return fmt.Sprintf(`{"title":%q,"description":%q,"descriptionMentions":%s}`, title, text, anchors)
	}
	issue := func(account int64) string {
		t.Helper()
		var bytes [32]byte
		if _, err := rand.Read(bytes[:]); err != nil {
			t.Fatal(err)
		}
		token := base64.RawURLEncoding.EncodeToString(bytes[:])
		hash := sha256.Sum256([]byte(token))
		if _, err := db.Exec(ctx, `INSERT INTO phara_cli_connections(account_id,token_hash,expires_at) VALUES($1,$2,now()+interval '1 hour')`, account, hash[:]); err != nil {
			t.Fatal(err)
		}
		return token
	}
	cliEditor, cliReader := issue(2), issue(3)
	cli := func(token, method, path, body string, status int, result any) {
		t.Helper()
		req := httptest.NewRequestWithContext(ctx, method, "http://127.0.0.1:8080"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != status {
			t.Fatalf("CLI %s %s got %d: %s", method, path, rec.Code, rec.Body)
		}
		if result != nil {
			if err := json.Unmarshal(rec.Body.Bytes(), result); err != nil {
				t.Fatal(err)
			}
		}
	}
	cliPeople := fmt.Sprintf("/api/v1/spaces/%d/people/mention-targets?q=%s", space, readerHandle)
	cli(cliEditor, "GET", cliPeople, "", 200, &people)
	if len(people) != 1 || people[0].ID != 3 {
		t.Fatal("CLI person resolver")
	}
	cli(cliReader, "GET", cliPeople, "", 403, nil)
	var cliCard detail
	cli(cliEditor, "POST", fmt.Sprintf("/api/v1/spaces/%d/tasks", space), body("CLI anchored", a), 201, &cliCard)
	cliPath := fmt.Sprintf("/api/v1/tasks/%d", cliCard.ID)
	cli(cliReader, "GET", cliPath, "", 200, &cliCard)
	if len(cliCard.DescriptionMentions) != 1 || cliCard.DescriptionMentions[0].AccountID != 3 {
		t.Fatal("CLI anchor missing")
	}
	cli(cliEditor, "PATCH", cliPath, fmt.Sprintf(`{"version":1,"description":%q}`, text+" suffix"), 409, nil)

	send(1, "POST", base, body("Bad offset", fmt.Sprintf(`[{"start":4,"end":%d,"accountId":3,"handleSnapshot":%q}]`, end+1, readerHandle)), 400, nil)
	send(1, "POST", base, body("Forged", fmt.Sprintf(`[{"start":3,"end":%d,"accountId":4,"handleSnapshot":%q}]`, end, readerHandle)), 400, nil)
	var card detail
	send(1, "POST", base, body("Anchored", a), 201, &card)
	path := fmt.Sprintf("%s/%d", base, card.ID)
	read := func(actor int, route string) detail { var d detail; send(actor, "GET", route, "", 200, &d); return d }
	d := read(2, path)
	if d.Description != text || len(d.DescriptionMentions) != 1 || d.DescriptionMentions[0].AccountID != 3 || d.DescriptionPeople["3"].ID != 3 || d.History[0].DescriptionChange == nil || len(d.History[0].DescriptionChange.ToMentions) != 1 {
		t.Fatalf("detail/history %+v", d)
	}
	send(3, "GET", path, "", 404, nil)
	send(0, "PUT", fmt.Sprintf("/api/spaces/%d/task-board-fields", space), `{"version":0,"fields":["description"]}`, 200, nil)
	var board struct{ Board struct{ Cards []detail } }
	send(2, "GET", base+"?board=1", "", 200, &board)
	found := false
	for _, item := range board.Board.Cards {
		if item.ID == card.ID && len(item.DescriptionMentions) == 1 && item.DescriptionPeople["3"].ID == 3 {
			found = true
		}
	}
	if !found {
		t.Fatalf("board anchors %+v", board)
	}

	var notification int64
	if err := db.QueryRow(ctx, `SELECT id FROM phara_visible_task_notifications WHERE task_id=$1 AND account_id=3 AND kind='description-mention'`, card.ID).Scan(&notification); err != nil {
		t.Fatal(err)
	}
	// A legacy edit cannot silently erase or rebind anchors. An unchanged legacy description is safe.
	send(1, "PUT", path, fmt.Sprintf(`{"version":1,"description":%q}`, text+" suffix"), 409, nil)
	send(1, "PUT", path, fmt.Sprintf(`{"version":1,"description":%q}`, text), 200, &card)
	if card.Version != 1 {
		t.Fatal("no-op bumped version")
	}
	// Rich body is checked against the plain text/anchors and survives a legacy
	// copy where the recipient is unavailable (only the literal is copied).
	var scope string
	if err := db.QueryRow(ctx, `SELECT scope::text FROM phara_document_person_scope`).Scan(&scope); err != nil {
		t.Fatal(err)
	}
	richText := "A @" + readerHandle + " #" + card.Number
	richAnchor := fmt.Sprintf(`[{"start":2,"end":%d,"accountId":3,"handleSnapshot":%q}]`, 2+1+len([]rune(readerHandle)), readerHandle)
	richBody := fmt.Sprintf(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"A ","marks":[{"type":"bold"}]},{"type":"userMention","attrs":{"accountId":3,"handleSnapshot":%q,"serverScope":%q}},{"type":"text","text":" "},{"type":"taskMention","attrs":{"taskId":%d,"spaceId":%d,"keySnapshot":%q,"serverScope":%q}}]}]}`, readerHandle, scope, card.ID, space, card.Number, scope)
	richInput := fmt.Sprintf(`{"title":"Rich source","description":%q,"descriptionMentions":%s,"descriptionBody":%s}`, richText, richAnchor, richBody)
	var rich detail
	send(1, "POST", base, richInput, 201, &rich)
	richPath := fmt.Sprintf("%s/%d", base, rich.ID)
	rd := read(2, richPath)
	if rd.Description != richText || len(rd.DescriptionBody) == 0 || !strings.Contains(string(rd.DescriptionBody), `"taskMention"`) {
		t.Fatalf("rich description %+v", rd)
	}
	send(1, "POST", base, strings.Replace(richInput, `"description":`+fmt.Sprintf("%q", richText), `"description":"wrong projection"`, 1), 400, nil)
	send(1, "PUT", richPath, `{"version":1,"description":"legacy replacement"}`, 409, nil)
	var richCopy detail
	send(1, "POST", richPath+"/copy", fmt.Sprintf(`{"targetSpaceId":%d,"sourceVersion":1,"title":"Rich copy","description":%q,"requestKey":"rich-copy-1"}`, target, richText), 201, &richCopy)
	rc := read(1, fmt.Sprintf("%s/%d", dest, richCopy.ID))
	if len(rc.DescriptionMentions) != 0 || rc.Description != richText || strings.Contains(string(rc.DescriptionBody), `"userMention"`) || !strings.Contains(string(rc.DescriptionBody), `"taskMention"`) {
		t.Fatalf("rich copy %+v", rc)
	}
	// In the same room, inline comment notification is still driven by the stable
	// person anchor, while rich task atoms are serialized without extra delivery.
	var comment struct {
		ID, Version  int64
		BodyRich     json.RawMessage
		BodyMentions []anchor
	}
	send(1, "POST", richPath+"/comments", fmt.Sprintf(`{"body":%q,"bodyMentions":%s,"bodyRich":%s,"requestId":"rich-comment-test"}`, richText, richAnchor, richBody), 200, &comment)
	if len(comment.BodyRich) == 0 || len(comment.BodyMentions) != 1 || comment.BodyMentions[0].AccountID != 3 {
		t.Fatalf("rich comment %+v", comment)
	}
	send(1, "PUT", fmt.Sprintf("%s/comments/%d", richPath, comment.ID), `{"version":1,"body":"legacy replacement"}`, 409, nil)
	send(2, "PUT", fmt.Sprintf("%s/comments/%d", richPath, comment.ID), fmt.Sprintf(`{"version":1,"body":%q,"bodyRich":%s}`, richText, richBody), 403, nil)
	// Rename and old tag reuse do not resolve the historical anchor to another account.
	if _, err := db.Exec(ctx, `UPDATE phara_account_profiles SET handle='description_renamed',display_name='Имя изменено',version=version+1 WHERE account_id=3`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE phara_account_profiles SET handle=$1 WHERE account_id=4`, readerHandle); err != nil {
		t.Fatal(err)
	}
	d = read(1, path)
	if d.Version != 1 || d.DescriptionPeople["3"].DisplayName != "Имя изменено" || d.DescriptionMentions[0].HandleSnapshot != readerHandle {
		t.Fatalf("rename %+v", d)
	}
	shifted := "X " + text
	b := fmt.Sprintf(`[{"start":5,"end":%d,"accountId":3,"handleSnapshot":%q}]`, end+2, readerHandle)
	send(1, "PUT", path, fmt.Sprintf(`{"version":1,"description":%q,"descriptionMentions":%s}`, shifted, b), 200, &card)
	if card.Version != 2 {
		t.Fatal("shift version")
	}
	// Cross-space copy retains plain text but drops inaccessible links.
	var copy detail
	send(1, "POST", path+"/copy", fmt.Sprintf(`{"targetSpaceId":%d,"sourceVersion":2,"title":"Copied","description":%q,"requestKey":"description-copy-1"}`, target, shifted), 201, &copy)
	cp := read(1, fmt.Sprintf("%s/%d", dest, copy.ID))
	if cp.Description != shifted || len(cp.DescriptionMentions) != 0 || len(cp.DescriptionPeople) != 0 {
		t.Fatalf("copy %+v", cp)
	}
	d = read(1, path)
	// Removing and re-adding the same ID never duplicates the notification event.
	send(1, "PUT", path, fmt.Sprintf(`{"version":%d,"description":%q,"descriptionMentions":[]}`, d.Version, shifted), 200, &card)
	var visible int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM phara_visible_task_notifications WHERE id=$1`, notification).Scan(&visible); err != nil || visible != 0 {
		t.Fatalf("removed mention visible %d %v", visible, err)
	}
	renamed := "@description_renamed"
	send(1, "PUT", path, fmt.Sprintf(`{"version":%d,"description":%q,"descriptionMentions":[{"start":0,"end":%d,"accountId":3,"handleSnapshot":"description_renamed"}]}`, card.Version, renamed, len([]rune(renamed))), 200, &card)
	var count int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM phara_task_notifications WHERE task_id=$1 AND account_id=3 AND kind='description-mention'`, card.ID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("duplicate notifications %d %v", count, err)
	}
	// Revoke target's space rights. Historical link remains but scoped profile disappears.
	if _, err := db.Exec(ctx, `DELETE FROM phara_space_teams WHERE space_id=$1 AND team_id=2`, space); err != nil {
		t.Fatal(err)
	}
	d = read(1, path)
	if len(d.DescriptionMentions) != 1 || len(d.DescriptionPeople) != 0 {
		t.Fatalf("revocation %+v", d)
	}
	send(2, "GET", path, "", 404, nil)
	if err := db.QueryRow(ctx, `SELECT count(*) FROM phara_visible_task_notifications WHERE id=$1`, notification).Scan(&visible); err != nil || visible != 0 {
		t.Fatalf("revoked notification visible %d %v", visible, err)
	}
	// Archived sources hide notifications even for a recipient who regained access.
	if _, err := db.Exec(ctx, `INSERT INTO phara_space_teams(space_id,team_id,role) VALUES($1,2,'reader')`, space); err != nil {
		t.Fatal(err)
	}
	send(1, "PUT", path, fmt.Sprintf(`{"version":%d,"archived":true}`, d.Version), 200, nil)
	if err := db.QueryRow(ctx, `SELECT count(*) FROM phara_visible_task_notifications WHERE id=$1`, notification).Scan(&visible); err != nil || visible != 0 {
		t.Fatalf("archived mention visible %d %v", visible, err)
	}
}
