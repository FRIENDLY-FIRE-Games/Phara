package auth

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func TestPrivateTaskSnapshotCanonicalFixture(t *testing.T) {
	k := privateTaskSnapshotKey{fixtureSelection("tasks", 11), 4}
	k.selection.taskID = 12
	actual, e := encodePrivateTaskSnapshot(k, "<Title & 🔒>", "text \"quote\" \\ slash\nnext\tline")
	expected := []byte(`{"schema":1,"target":{"kind":"task","spaceId":11,"taskId":12,"version":4},"title":"<Title & 🔒>","text":"text \"quote\" \\ slash\nnext\tline"}`)
	if e != nil || !bytes.Equal(actual, expected) {
		t.Fatal("canonical task snapshot mismatch")
	}
	clear(actual)
	for _, value := range []string{"\x00", "\r", "\x7f", "\u0080", "\u2028", "\u2029", string([]byte{0xff}), strings.Repeat("a", 65*1024), strings.Repeat("\n", 64*1024)} {
		if raw, e := encodePrivateTaskSnapshot(k, "title", value); e == nil || raw != nil {
			t.Fatal("unsupported or oversized private text accepted")
		}
	}
	wrong := k
	wrong.version = 0
	if raw, e := encodePrivateTaskSnapshot(wrong, "title", "text"); e == nil || raw != nil {
		t.Fatal("nonpositive version accepted")
	}
	if raw, e := encodePrivateTaskSnapshot(k, strings.Repeat("a", 513), "text"); e == nil || raw != nil {
		t.Fatal("oversized title accepted")
	}
	if raw, e := json.Marshal(privateTaskSnapshotReceipt{}); e != nil || string(raw) != "{}" {
		t.Fatal("receipt accidentally serializable")
	}
}

func verifyPrivateTaskNodeCodec(t *testing.T, raw []byte) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	// Actual same native private snapshot codec, synthetic text passed only on stdin.
	cmd := exec.CommandContext(ctx, "node", "-e", `const fs=require('node:fs');const codec=require('../../web/src/client-cache-domain.ts');const draft=require('../../clients/desktop/client-cache-private-draft.cjs');const raw=fs.readFileSync(0);const v=draft.decodeSnapshot(codec,raw);if(!v||!raw.equals(draft.encodeSnapshot(codec,v)))process.exit(1);process.stdout.write('private-task-codec: PASS\n');`)
	for _, key := range []string{"PATH", "Path", "SystemRoot", "TEMP", "TMP", "HOME", "USERPROFILE"} {
		if val, ok := os.LookupEnv(key); ok {
			cmd.Env = append(cmd.Env, key+"="+val)
		}
	}
	cmd.Stdin = bytes.NewReader(raw)
	out, e := cmd.CombinedOutput()
	if e != nil || !bytes.Equal(out, []byte("private-task-codec: PASS\n")) {
		t.Fatal("actual private task cross-language codec failed (redacted)")
	}
}

func runPrivateTaskSnapshotFixture(t *testing.T, s *Service, cookies []string) {
	t.Helper()
	fixtureTimeout := 30 * time.Second
	if os.Getenv("PHARA_TEST_PRIVATE_LIVE_DPAPI") == "1" || os.Getenv("PHARA_TEST_PRIVATE_LIVE_ANDROID") == "1" {
		fixtureTimeout = 180 * time.Second
	}
	ctx, cancel := context.WithTimeout(t.Context(), fixtureTimeout)
	defer cancel()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, e := s.db.Exec(ctx, sql, args...); e != nil {
			t.Fatal("private task fixture SQL failed (redacted)")
		}
	}
	k := privateTaskSnapshotKey{fixtureSelection("tasks", 1), 1}
	k.selection.taskID = 1
	request := func(account int) *http.Request { return restorationRequest(int64(account), cookies[account]) }
	// The existing UI receipt table/epoch alone never authorize content.
	if r, raw, e := s.enrollPrivateTaskSnapshotFixture(request(4), k); !errors.Is(e, errRestorationUnavailable) || raw != nil || r != (privateTaskSnapshotReceipt{}) {
		t.Fatal("private receipt worked without private fixture SQL")
	}
	sql, e := os.ReadFile("testdata/private_task_snapshot_receipt_fixture.sql")
	if e != nil {
		t.Fatal(e)
	}
	exec(string(sql))
	// Actual task creation path (fixture-only account/data). No historical or
	// synthetic response projection; compare to the genuine task detail query.
	exec(`UPDATE phara_task_spaces SET last_number=GREATEST(last_number,1) WHERE space_id=1`)
	var card taskCard
	title, text := "<Fixture & Task 🔒>", "Plain fixture description \"exact\"\nsecond\tline"
	e = s.withLibraryRole(ctx, 4, 1, true, func(tx pgx.Tx, role string) error {
		var x error
		card, x = s.createTaskRecord(ctx, tx, 4, 1, taskCreateInput{Title: title, Description: text})
		return x
	})
	if e != nil || card.ID <= 2 || card.Version != 1 {
		t.Fatal("actual synthetic task create failed (redacted)")
	}
	k.selection.taskID = card.ID
	k.version = card.Version
	defer exec(`DELETE FROM phara_tasks WHERE id=$1`, card.ID)
	var detail taskDetail
	e = s.withLibraryRole(ctx, 4, 1, false, func(tx pgx.Tx, role string) error {
		var x error
		detail, x = loadTaskDetail(ctx, tx, 4, 1, card.ID, role)
		return x
	})
	if e != nil || detail.Title != title || detail.Description != text || detail.Version != k.version || len(detail.DescriptionBody) != 0 || len(detail.DescriptionMentions) != 0 {
		t.Fatal("current task projection did not match actual scoped read")
	}
	runLivePrivateTaskProviderFixture(t, s, cookies[4], k)
	enroll := func(account int, key privateTaskSnapshotKey) privateTaskSnapshotReceipt {
		t.Helper()
		r, raw, x := s.enrollPrivateTaskSnapshotFixture(request(account), key)
		if x != nil || len(raw) == 0 || r.digest != sha256.Sum256(raw) || r.purpose != privateTaskSnapshotPurpose {
			t.Fatal("actual task receipt enrollment failed (redacted)")
		}
		defer clear(raw)
		verifyPrivateTaskNodeCodec(t, raw)
		return r
	}
	deny := func(account int, key privateTaskSnapshotKey) {
		t.Helper()
		r, x := s.inspectPrivateTaskSnapshotFixture(request(account), key)
		if !errors.Is(x, errRestorationDenied) || r != (privateTaskSnapshotReceipt{}) {
			t.Fatal("stale/foreign current private task receipt released")
		}
	}
	denyEnroll := func(account int, key privateTaskSnapshotKey) {
		t.Helper()
		r, raw, x := s.enrollPrivateTaskSnapshotFixture(request(account), key)
		if !errors.Is(x, errRestorationDenied) || raw != nil || r != (privateTaskSnapshotReceipt{}) {
			t.Fatal("unauthorized task snapshot released")
		}
	}
	first := enroll(4, k)
	restored, x := s.inspectPrivateTaskSnapshotFixture(request(4), k)
	if x != nil || !samePrivateTaskReceipt(first, restored) {
		t.Fatal("actual prior private receipt not restored")
	}
	if first.digest == ([32]byte{}) || first.admission.accountID != 4 || first.admission.selection != k.selection || first.version != k.version {
		t.Fatal("private receipt scope mismatch")
	}
	// Exact separate receipt; reader current membership can enroll their own
	// receipt but cannot reuse editor's previous receipt.
	deny(3, k)
	reader := enroll(3, k)
	if reader.admission.accountID != 3 || reader.admission.sessionBinding == first.admission.sessionBinding {
		t.Fatal("reader used foreign receipt binding")
	}
	for _, actor := range []int{1, 2, 5, 6} {
		denyEnroll(actor, k)
	}
	wrong := k
	wrong.selection.profileID = "00000000-0000-4000-8000-000000000033"
	deny(4, wrong)
	wrong = k
	wrong.selection.tabID = "00000000-0000-4000-8000-000000000034"
	deny(4, wrong)
	wrong = k
	wrong.selection.spaceID = 2
	denyEnroll(4, wrong)
	wrong = k
	wrong.selection.taskID = 2
	denyEnroll(4, wrong)
	wrong = k
	wrong.version++
	denyEnroll(4, wrong)
	if _, raw, x := s.enrollPrivateTaskSnapshotFixture(restorationRequest(4, cookies[3]), k); !errors.Is(x, errRestorationDenied) || raw != nil {
		t.Fatal("wrong account cookie accepted")
	}
	req := request(4)
	req.Header.Set("Origin", restorationOrigin+"/bad")
	if _, raw, x := s.enrollPrivateTaskSnapshotFixture(req, k); !errors.Is(x, errRestorationDenied) || raw != nil {
		t.Fatal("wrong exact origin accepted")
	}
	// Same numeric epoch after revoke/rejoin still cannot revive old receipt.
	exec(`DELETE FROM phara_team_members WHERE team_id=2 AND account_id=4`)
	deny(4, k)
	denyEnroll(4, k)
	exec(`INSERT INTO phara_team_members(team_id,account_id) VALUES(2,4)`)
	deny(4, k)
	enroll(4, k)
	exec(`SELECT public.phara_rotate_workspace_acl_lineage_draft()`)
	deny(4, k)
	enroll(4, k)
	// Same-version corrupt content/digest fails closed even when ACL epoch unchanged.
	exec(`UPDATE phara_private_task_snapshot_receipt_fixture SET payload_digest=decode(repeat('00',32),'hex') WHERE account_id=4`)
	deny(4, k)
	enroll(4, k)
	exec(`UPDATE phara_tasks SET description='synthetic same-version tamper' WHERE id=$1`, card.ID)
	deny(4, k)
	// Actual ordinary edit advances version; old historical version is not accepted.
	nextText := "New verified plain content"
	e = s.withLibraryRole(ctx, 4, 1, true, func(tx pgx.Tx, role string) error {
		var y error
		card, y = s.updateTaskRecord(ctx, tx, 4, 1, card.ID, taskUpdateInput{Version: k.version, Description: &nextText})
		return y
	})
	if e != nil || card.Version <= k.version {
		t.Fatal("actual task edit did not advance version")
	}
	denyEnroll(4, k)
	k.version = card.Version
	deny(4, k)
	enroll(4, k)
	exec(`UPDATE phara_tasks SET description_body='{"type":"doc","content":[{"type":"paragraph"}]}'::jsonb WHERE id=$1`, card.ID)
	deny(4, k)
	denyEnroll(4, k)
	exec(`UPDATE phara_tasks SET description_body=NULL WHERE id=$1`, card.ID)
	exec(`INSERT INTO phara_task_description_mentions(task_id,version,start_pos,end_pos,account_id,handle_snapshot) VALUES($1,$2,0,1,3,'reader')`, card.ID, k.version)
	deny(4, k)
	denyEnroll(4, k)
	exec(`DELETE FROM phara_task_description_mentions WHERE task_id=$1`, card.ID)
	enroll(4, k)
	// Actual session rotation/revocation on a separate synthetic session; original
	// fixture cookie stays available for independent tests.
	replacement, hash := newToken()
	expiry := time.Now().UTC().Add(time.Hour).Truncate(time.Microsecond)
	exec(`INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,mfa_verified) VALUES($1,4,$2,true)`, hash, expiry)
	r, raw, x := s.enrollPrivateTaskSnapshotFixture(restorationRequest(4, replacement), k)
	if x != nil || raw == nil || r.admission.sessionBinding == first.admission.sessionBinding {
		t.Fatal("new session did not bind independently")
	}
	clear(raw)
	deny(4, k)
	exec(`DELETE FROM phara_web_sessions WHERE token_hash=$1`, hash)
	if r, x := s.inspectPrivateTaskSnapshotFixture(restorationRequest(4, replacement), k); !errors.Is(x, errRestorationDenied) || r != (privateTaskSnapshotReceipt{}) {
		t.Fatal("revoked session still inspected private receipt")
	}
	enroll(4, k)
	// Receipt expiry independent from still-live session.
	exec(`UPDATE phara_private_task_snapshot_receipt_fixture SET enrolled_at=now()-interval '1 minute',expires_at=now()+interval '1 second' WHERE account_id=4`)
	future := &Service{db: s.db, origin: s.origin, secure: true, now: func() time.Time { return time.Now().Add(2 * time.Second) }}
	if r, x := future.inspectPrivateTaskSnapshotFixture(request(4), k); !errors.Is(x, errRestorationDenied) || r != (privateTaskSnapshotReceipt{}) {
		t.Fatal("expired receipt accepted under current session")
	}
	enroll(4, k)
	// Deterministic real row-lock race: update holds task row, enrollment reads
	// old snapshot and waits for shared row lock. After committed version change,
	// repeatable-read refuses stale proof; inspect also rejects previous version.
	tx, x := s.db.Begin(ctx)
	if x != nil {
		t.Fatal("race transaction unavailable")
	}
	defer tx.Rollback(ctx)
	var pid int
	if x = tx.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid); x != nil {
		t.Fatal("race blocker identity failed")
	}
	raceText := "Concurrent actual task edit"
	newCard, x := s.updateTaskRecord(ctx, tx, 4, 1, card.ID, taskUpdateInput{Version: k.version, Description: &raceText})
	if x != nil || newCard.Version <= k.version {
		t.Fatal("actual race edit failed")
	}
	type raceResult struct {
		receipt privateTaskSnapshotReceipt
		raw     []byte
		err     error
	}
	done := make(chan raceResult, 1)
	go func() { r, raw, x := s.enrollPrivateTaskSnapshotFixture(request(4), k); done <- raceResult{r, raw, x} }()
	blocked := false
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if x = s.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE $1=ANY(pg_blocking_pids(pid)) AND query LIKE '%FOR SHARE OF t%')`, pid).Scan(&blocked); x != nil {
			t.Fatal("race wait observation failed")
		}
		if blocked {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !blocked {
		t.Fatal("actual snapshot enrollment did not wait for concurrent task row")
	}
	if x = tx.Commit(ctx); x != nil {
		t.Fatal("race edit commit failed")
	}
	select {
	case result := <-done:
		if result.err == nil || result.raw != nil || result.receipt != (privateTaskSnapshotReceipt{}) {
			t.Fatal("stale concurrent enrollment released payload")
		}
	case <-time.After(4 * time.Second):
		t.Fatal("race enrollment did not finish")
	}
	deny(4, k)
	k.version = newCard.Version
	enroll(4, k)
	exec(`DELETE FROM phara_tasks WHERE id=$1`, card.ID)
	deny(4, k)
	denyEnroll(4, k)
	var count int
	if x = s.db.QueryRow(ctx, `SELECT count(*) FROM public.phara_private_task_snapshot_receipt_fixture WHERE task_id=$1`, card.ID).Scan(&count); x != nil || count != 0 {
		t.Fatal("deleted task receipt not removed")
	}
	t.Log("actual private task snapshot receipt: scoped current read, canonical Node codec, revoke/rejoin, version/digest/rich/expiry/session denial and observed row-lock race PASS")
}
