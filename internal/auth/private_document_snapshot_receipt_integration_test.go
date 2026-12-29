package auth

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func TestPrivateDocumentSnapshotCanonicalFixture(t *testing.T) {
	k := privateDocumentSnapshotKey{fixtureSelection("documents", 11), 4}
	k.selection.documentID = 12
	body := []byte(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"First 🔒"}]},{"type":"paragraph"},{"type":"paragraph","content":[{"type":"text","text":"second \"quote\" \\ slash\tline"}]}]}`)
	text, e := privatePublishedDocumentText(body)
	if e != nil || text != "First 🔒\n\n\n\nsecond \"quote\" \\ slash\tline" {
		t.Fatal("published plain projection mismatch")
	}
	raw, e := encodePrivateDocumentSnapshot(k, "<Title & 🔒>", text)
	want := []byte(`{"schema":1,"target":{"kind":"document","spaceId":11,"documentId":12,"version":4},"title":"<Title & 🔒>","text":"First 🔒\n\n\n\nsecond \"quote\" \\ slash\tline"}`)
	if e != nil || !bytes.Equal(raw, want) {
		t.Fatal("canonical document snapshot mismatch")
	}
	clear(raw)
	for _, bad := range []string{`{"type":"doc","content":[]}`, `{"type":"doc","content":[{"type":"paragraph","attrs":{"textAlign":"left"}}]}`, `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"x","marks":[{"type":"bold"}]}]}]}`, `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"a"},{"type":"text","text":"b"}]}]}`, `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"hardBreak"}]}]}`, `{"type":"doc","content":[{"type":"heading","content":[{"type":"text","text":"x"}]}]}`, `{"type":"doc","content":[{"type":"image","attrs":{"src":"/private"}}]}`, `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"userMention","attrs":{"id":"other"}}]}]}`, `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"taskMention","attrs":{"taskId":1}}]}]}`, `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"x\ny"}]}]}`, `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"\u2028"}]}]}`, `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"\ud800"}]}]}`, `{"type":"doc","type":"doc","content":[{"type":"paragraph"}]}`, `{"type":"doc","content":[{"type":"paragraph"}]} {}`, `{"type":"doc","content":[{"type":"paragraph","content":null}]}`, `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":null}]}]}`} {
		if v, e := privatePublishedDocumentText([]byte(bad)); e == nil || v != "" {
			t.Fatal("unsupported document projection accepted")
		}
	}
	if _, e := privatePublishedDocumentText([]byte(strings.Repeat("a", 128*1024+1))); e == nil {
		t.Fatal("oversized raw document accepted")
	}
	for _, bad := range []privateDocumentSnapshotKey{{fixtureSelection("tasks", 11), 1}, {fixtureSelection("documents", 11), 1}, {k.selection, 0}} {
		if raw, e := encodePrivateDocumentSnapshot(bad, "title", "text"); e == nil || raw != nil {
			t.Fatal("invalid document selection accepted")
		}
	}
	if raw, e := json.Marshal(privateDocumentSnapshotReceipt{}); e != nil || string(raw) != "{}" {
		t.Fatal("document receipt accidentally serializable")
	}
}

func verifyPrivateDocumentNodeCodec(t *testing.T, raw []byte) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", "-e", `const fs=require('node:fs');const codec=require('../../web/src/client-cache-domain.ts');const draft=require('../../clients/desktop/client-cache-private-draft.cjs');const raw=fs.readFileSync(0);const v=draft.decodeSnapshot(codec,raw);if(!v||v.target.kind!=='document'||!raw.equals(draft.encodeSnapshot(codec,v)))process.exit(1);process.stdout.write('private-document-codec: PASS\n');`)
	for _, key := range []string{"PATH", "Path", "SystemRoot", "TEMP", "TMP", "HOME", "USERPROFILE"} {
		if value, ok := os.LookupEnv(key); ok {
			cmd.Env = append(cmd.Env, key+"="+value)
		}
	}
	cmd.Stdin = bytes.NewReader(raw)
	out, e := cmd.CombinedOutput()
	if e != nil || !bytes.Equal(out, []byte("private-document-codec: PASS\n")) {
		t.Fatal("actual document native codec mismatch (redacted)")
	}
}

func runPrivateDocumentSnapshotFixture(t *testing.T, s *Service, cookies []string) {
	t.Helper()
	fixtureTimeout := 30 * time.Second
	if os.Getenv("PHARA_TEST_PRIVATE_LIVE_DPAPI") == "1" || os.Getenv("PHARA_TEST_PRIVATE_LIVE_ANDROID") == "1" {
		fixtureTimeout = 180 * time.Second
	}
	ctx, cancel := context.WithTimeout(t.Context(), fixtureTimeout)
	defer cancel()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, e := s.db.Exec(ctx, query, args...); e != nil {
			t.Fatal("private document synthetic SQL failed (redacted)")
		}
	}
	request := func(actor int) *http.Request { return restorationRequest(int64(actor), cookies[actor]) }
	k := privateDocumentSnapshotKey{fixtureSelection("documents", 1), 1}
	k.selection.documentID = 1
	// Existing metadata and private task receipt tables are not document proof.
	if r, raw, e := s.enrollPrivateDocumentSnapshotFixture(request(4), k); !errors.Is(e, errRestorationUnavailable) || raw != nil || r != (privateDocumentSnapshotReceipt{}) {
		t.Fatal("private document receipt worked without separate test SQL")
	}
	sql, e := os.ReadFile("testdata/private_document_snapshot_receipt_fixture.sql")
	if e != nil {
		t.Fatal("document fixture SQL unavailable")
	}
	exec(string(sql))
	// Actual ordinary document creation handler, then actual draft/publish path.
	create := httptest.NewRequest(http.MethodPost, restorationOrigin+"/fixture/create", strings.NewReader(`{"title":"Published fixture","mode":"manual"}`))
	create.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.createDocument(rec, create, 4, 1)
	var created documentDetail
	if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &created) != nil || created.ID <= 4 || created.Version != 0 || created.Draft == nil {
		t.Fatal("actual manual draft creation failed (redacted)")
	}
	id := created.ID
	defer exec(`DELETE FROM phara_documents WHERE id=$1`, id)
	k.selection.documentID = id
	denyEnroll := func(actor int, key privateDocumentSnapshotKey) {
		t.Helper()
		r, raw, e := s.enrollPrivateDocumentSnapshotFixture(request(actor), key)
		if !errors.Is(e, errRestorationDenied) || raw != nil || r != (privateDocumentSnapshotReceipt{}) {
			t.Fatal("unsupported or unauthorized published document released")
		}
	}
	deny := func(actor int, key privateDocumentSnapshotKey) {
		t.Helper()
		r, e := s.inspectPrivateDocumentSnapshotFixture(request(actor), key)
		if !errors.Is(e, errRestorationDenied) || r != (privateDocumentSnapshotReceipt{}) {
			t.Fatal("stale/foreign document receipt released")
		}
	}
	denyEnroll(4, k)
	denyEnroll(3, k)
	publish := func(tx pgx.Tx, base, revision int64, title string, body json.RawMessage) (documentDetail, error) {
		normalized, ok := normalizeDocumentBody(body)
		if !ok {
			return documentDetail{}, errRestorationDenied
		}
		refs, e := referencesInDocument(normalized)
		if e != nil {
			return documentDetail{}, e
		}
		next, e := writeDocumentDraft(ctx, tx, 4, 1, id, draftInput{documentContent: documentContent{Title: title, Body: normalized}, BaseVersion: &base, Revision: &revision, Generation: 1}, refs)
		if e != nil {
			return documentDetail{}, e
		}
		result, _, e := publishDraft(ctx, tx, 4, 1, id, documentPublishInput{Revision: next, BaseVersion: &base, Generation: 1})
		return result, e
	}
	title := "<Published fixture 🔒>"
	body := json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"First \"plain\""}]},{"type":"paragraph"},{"type":"paragraph","content":[{"type":"text","text":"Last 🔒"}]}]}`)
	var detail documentDetail
	e = s.withLibraryRole(ctx, 4, 1, true, func(tx pgx.Tx, _ string) error {
		var x error
		detail, x = publish(tx, 0, created.Draft.Revision, title, body)
		return x
	})
	if e != nil || detail.Version != 1 || detail.Draft != nil || detail.Published == nil {
		t.Fatal("actual document publication failed (redacted)")
	}
	k.version = detail.Version
	e = s.withLibraryRole(ctx, 3, 1, false, func(tx pgx.Tx, role string) error {
		var x error
		detail, x = documentState(ctx, tx, id, 1, 3, role)
		return x
	})
	if e != nil || detail.CanEdit || detail.Published == nil || detail.Published.Title != title || detail.Version != k.version || detail.Draft != nil {
		t.Fatal("actual current reader detail mismatch")
	}
	expectedText, e := privatePublishedDocumentText(detail.Published.Body)
	if e != nil || expectedText != "First \"plain\"\n\n\n\nLast 🔒" {
		t.Fatal("actual published text projection mismatch")
	}
	runLivePrivateDocumentProviderFixture(t, s, cookies[4], k)
	enroll := func(actor int, key privateDocumentSnapshotKey) privateDocumentSnapshotReceipt {
		t.Helper()
		r, raw, e := s.enrollPrivateDocumentSnapshotFixture(request(actor), key)
		if e != nil || raw == nil || r.digest != sha256.Sum256(raw) || r.purpose != privateDocumentSnapshotPurpose {
			t.Fatal("actual published receipt enrollment failed (redacted)")
		}
		defer clear(raw)
		verifyPrivateDocumentNodeCodec(t, raw)
		return r
	}
	first := enroll(4, k)
	if r, e := s.inspectPrivateDocumentSnapshotFixture(request(4), k); e != nil || !samePrivateDocumentReceipt(first, r) {
		t.Fatal("current published receipt mismatch")
	}
	deny(3, k)
	reader := enroll(3, k)
	if reader.admission.accountID != 3 || reader.admission.sessionBinding == first.admission.sessionBinding {
		t.Fatal("reader used foreign receipt")
	}
	for _, actor := range []int{1, 2, 5, 6} {
		denyEnroll(actor, k)
	}
	wrong := k
	wrong.selection.spaceID = 2
	denyEnroll(4, wrong)
	wrong = k
	wrong.selection.profileID = "00000000-0000-4000-8000-000000000033"
	deny(4, wrong)
	wrong = k
	wrong.selection.tabID = "00000000-0000-4000-8000-000000000034"
	deny(4, wrong)
	wrong = k
	wrong.version++
	denyEnroll(4, wrong)
	wrong = k
	wrong.selection.documentID = 2
	denyEnroll(4, wrong)
	if _, raw, e := s.enrollPrivateDocumentSnapshotFixture(restorationRequest(4, cookies[3]), k); !errors.Is(e, errRestorationDenied) || raw != nil {
		t.Fatal("wrong account cookie accepted")
	}
	req := request(4)
	req.Header.Set("Origin", restorationOrigin+"/bad")
	if _, raw, e := s.enrollPrivateDocumentSnapshotFixture(req, k); !errors.Is(e, errRestorationDenied) || raw != nil {
		t.Fatal("wrong origin accepted")
	}
	exec(`DELETE FROM phara_team_members WHERE team_id=2 AND account_id=4`)
	deny(4, k)
	denyEnroll(4, k)
	exec(`INSERT INTO phara_team_members(team_id,account_id) VALUES(2,4)`)
	deny(4, k)
	enroll(4, k)
	exec(`SELECT public.phara_rotate_workspace_acl_lineage_draft()`)
	deny(4, k)
	enroll(4, k)
	exec(`UPDATE phara_private_document_snapshot_receipt_fixture SET payload_digest=decode(repeat('00',32),'hex') WHERE account_id=4`)
	deny(4, k)
	enroll(4, k)
	exec(`UPDATE phara_document_versions SET title='synthetic same-version tamper' WHERE document_id=$1 AND version=$2`, id, k.version)
	deny(4, k)
	exec(`UPDATE phara_document_versions SET title=$3 WHERE document_id=$1 AND version=$2`, id, k.version, title)
	enroll(4, k)
	exec(`UPDATE phara_document_versions SET body='{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"plain changed without version"}]}]}'::jsonb WHERE document_id=$1 AND version=$2`, id, k.version)
	deny(4, k)
	exec(`UPDATE phara_document_versions SET body=$3 WHERE document_id=$1 AND version=$2`, id, k.version, body)
	enroll(4, k)
	exec(`UPDATE phara_document_versions SET body='{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"rich","marks":[{"type":"bold"}]}]}]}'::jsonb WHERE document_id=$1 AND version=$2`, id, k.version)
	deny(4, k)
	denyEnroll(4, k)
	exec(`UPDATE phara_document_versions SET body=$3 WHERE document_id=$1 AND version=$2`, id, k.version, body)
	enroll(4, k)
	exec(`INSERT INTO phara_document_person_mentions(document_id,version,position,account_id,handle_snapshot) VALUES($1,$2,0,3,'reader')`, id, k.version)
	deny(4, k)
	denyEnroll(4, k)
	exec(`DELETE FROM phara_document_person_mentions WHERE document_id=$1`, id)
	enroll(4, k)
	exec(`INSERT INTO phara_document_mentions(source_id,source_version,position,target_id,quote) VALUES($1,$2,0,1,'fixture')`, id, k.version)
	deny(4, k)
	denyEnroll(4, k)
	exec(`DELETE FROM phara_document_mentions WHERE source_id=$1`, id)
	enroll(4, k)
	image := strings.Repeat("a", 43)
	exec(`INSERT INTO phara_document_images(id,document_id,uploader_id,content_type,size) VALUES($1,$2,4,'image/png',1)`, image, id)
	exec(`INSERT INTO phara_document_version_images(document_id,version,image_id) VALUES($1,$2,$3)`, id, k.version, image)
	deny(4, k)
	denyEnroll(4, k)
	exec(`DELETE FROM phara_document_version_images WHERE document_id=$1`, id)
	exec(`DELETE FROM phara_document_images WHERE document_id=$1`, id)
	enroll(4, k)
	exec(`UPDATE phara_documents SET mode='collaborative',generation=2 WHERE id=$1`, id)
	deny(4, k)
	denyEnroll(4, k)
	exec(`UPDATE phara_documents SET mode='manual',generation=1 WHERE id=$1`, id)
	deny(4, k)
	enroll(4, k)
	// Own active draft is never read, reader may still enroll current published
	// proof despite someone else's private draft. Ordinary publication replaces it.
	var revision int64
	zero := int64(0)
	base := k.version
	e = s.withLibraryRole(ctx, 4, 1, true, func(tx pgx.Tx, _ string) error {
		var x error
		revision, x = writeDocumentDraft(ctx, tx, 4, 1, id, draftInput{documentContent: documentContent{Title: "Unpublished fixture secret", Body: json.RawMessage(`{"type":"doc","content":[{"type":"paragraph"}]}`)}, BaseVersion: &base, Revision: &zero, Generation: 1}, documentReferences{})
		return x
	})
	if e != nil || revision != 1 {
		t.Fatal("actual private draft creation failed")
	}
	deny(4, k)
	denyEnroll(4, k)
	if published := enroll(3, k); published.digest != first.digest {
		t.Fatal("another user own draft changed published snapshot")
	}
	replacement, hash := newToken()
	expiry := time.Now().UTC().Add(time.Hour).Truncate(time.Microsecond)
	exec(`INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,mfa_verified) VALUES($1,3,$2,true)`, hash, expiry)
	r, raw, x := s.enrollPrivateDocumentSnapshotFixture(restorationRequest(3, replacement), k)
	if x != nil || raw == nil || r.admission.sessionBinding == reader.admission.sessionBinding {
		t.Fatal("replacement session not independent")
	}
	clear(raw)
	deny(3, k)
	exec(`DELETE FROM phara_web_sessions WHERE token_hash=$1`, hash)
	if r, x := s.inspectPrivateDocumentSnapshotFixture(restorationRequest(3, replacement), k); !errors.Is(x, errRestorationDenied) || r != (privateDocumentSnapshotReceipt{}) {
		t.Fatal("revoked session still inspected document")
	}
	enroll(3, k)
	exec(`UPDATE phara_private_document_snapshot_receipt_fixture SET enrolled_at=now()-interval '2 minutes',expires_at=now()-interval '1 minute' WHERE account_id=3`)
	deny(3, k)
	enroll(3, k)
	// Actual publish race, writer locks document before changing version/ACL epoch.
	tx, x := s.db.Begin(ctx)
	if x != nil {
		t.Fatal("document race transaction unavailable")
	}
	defer tx.Rollback(ctx)
	var pid int
	if x = tx.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid); x != nil {
		t.Fatal("document race blocker identity failed")
	}
	newDetail, x := publish(tx, k.version, revision, "New published document", json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"New verified publication"}]}]}`))
	if x != nil || newDetail.Version <= k.version {
		t.Fatal("actual concurrent publication failed")
	}
	type raceResult struct {
		receipt privateDocumentSnapshotReceipt
		raw     []byte
		err     error
	}
	done := make(chan raceResult, 1)
	go func() {
		r, raw, x := s.enrollPrivateDocumentSnapshotFixture(request(3), k)
		done <- raceResult{r, raw, x}
	}()
	blocked := false
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if x = s.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE $1=ANY(pg_blocking_pids(pid)) AND query LIKE '%FOR SHARE OF d,p%')`, pid).Scan(&blocked); x != nil {
			t.Fatal("document race wait observation failed")
		}
		if blocked {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !blocked {
		t.Fatal("actual document snapshot did not wait for concurrent publication row")
	}
	if x = tx.Commit(ctx); x != nil {
		t.Fatal("document race publication commit failed")
	}
	select {
	case result := <-done:
		if result.err == nil || result.raw != nil || result.receipt != (privateDocumentSnapshotReceipt{}) {
			t.Fatal("stale concurrent publication released content")
		}
	case <-time.After(4 * time.Second):
		t.Fatal("document race enrollment did not finish")
	}
	deny(3, k)
	denyEnroll(3, k)
	k.version = newDetail.Version
	deny(3, k)
	enroll(3, k)
	enroll(4, k)
	exec(`DELETE FROM phara_documents WHERE id=$1`, id)
	deny(3, k)
	denyEnroll(4, k)
	var count int
	if x = s.db.QueryRow(ctx, `SELECT count(*) FROM public.phara_private_document_snapshot_receipt_fixture WHERE document_id=$1`, id).Scan(&count); x != nil || count != 0 {
		t.Fatal("deleted document receipt not removed")
	}
	t.Log("actual private published document receipt: manual gen1 plain current publication, exact native codec, draft/rich/anchor/session/revoke/lineage/version/digest/expiry denial and observed publication row-lock race PASS")
}
