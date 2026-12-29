package auth

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"phara/internal/platform"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Compiled only in Go tests. No production mux registration, response route,
// authority proof, migration, or host feature is enabled by this fixture.
const workspaceProofFixturePath = "/fixture/workspace-restoration-proof-v1"

type workspaceProofFixtureRequest struct {
	Nonce      string `json:"nonce"`
	Operation  string `json:"operation"`
	ProfileID  string `json:"profileId"`
	TabID      string `json:"tabId"`
	View       string `json:"view"`
	SpaceID    int64  `json:"spaceId"`
	DocumentID int64  `json:"documentId,omitempty"`
	FolderID   int64  `json:"folderId,omitempty"`
	TaskID     int64  `json:"taskId,omitempty"`
	Layout     string `json:"layout,omitempty"`
}

func (s *Service) workspaceProofFixture(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !strings.HasPrefix(s.origin, "https://") || r.TLS == nil || r.URL.Path != workspaceProofFixturePath || r.URL.RawQuery != "" || r.Host != s.origin[len("https://"):] || r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" {
		w.WriteHeader(403)
		return
	}
	raw, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 2048))
	var in workspaceProofFixtureRequest
	if e != nil || json.Unmarshal(raw, &in) != nil || !platform.ValidID(in.Nonce) {
		w.WriteHeader(403)
		return
	}
	// Canonical encoding also rejects duplicate fields, nulls and unknown keys.
	exact, e := json.Marshal(in)
	if e != nil || !bytes.Equal(raw, exact) {
		w.WriteHeader(403)
		return
	}
	v := workspaceRestorationSelection{profileID: in.ProfileID, tabID: in.TabID, view: in.View, spaceID: in.SpaceID, documentID: in.DocumentID, folderID: in.FolderID, taskID: in.TaskID}
	var receipt workspaceRestorationReceipt
	switch in.Operation {
	case "enroll":
		receipt, e = s.enrollWorkspaceRestorationReceipt(r, v, in.Layout)
	case "inspect":
		if in.Layout != "" {
			w.WriteHeader(403)
			return
		}
		receipt, e = s.inspectWorkspaceRestorationReceipt(r, v)
	default:
		w.WriteHeader(403)
		return
	}
	if e != nil {
		if errors.Is(e, errRestorationDenied) {
			w.WriteHeader(403)
		} else {
			w.WriteHeader(503)
		}
		return
	}
	a := receipt.admission
	w.Header().Set("Content-Type", "application/json")
	// Only non-secret scoped evidence and server-owned digest, no raw session UUID,
	// credential, selected object ID, content, or signed offline grant.
	_ = json.NewEncoder(w).Encode(map[string]any{"nonce": in.Nonce, "origin": s.origin, "serverScope": a.serverScope, "profileId": a.selection.profileID, "tabId": a.selection.tabID, "accountId": a.accountID, "view": a.selection.view, "spaceId": a.selection.spaceID, "sessionBinding": a.sessionBinding, "sessionEpoch": a.sessionEpoch, "permissionLineage": receipt.epoch.lineage, "permissionEpoch": receipt.epoch.value, "sessionExpiresAt": a.sessionExpiresAt.UnixMilli(), "receiptExpiresAt": receipt.expiresAt.UnixMilli(), "metadataDigest": hex.EncodeToString(receipt.metadataDigest[:])})
}

func runWorkspaceProofBridgeFixture(t *testing.T, s *Service, cookie string, v workspaceRestorationSelection) {
	t.Helper()
	var calls atomic.Int32
	fixture := &Service{db: s.db, secure: true, now: time.Now}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fixture.workspaceProofFixture(w, r)
		if calls.Add(1) == 5 {
			// Current receipt was read, then real membership revoke/rejoin commits
			// before the independent post-vault check. No test-only ACL shortcut.
			if _, e := fixture.db.Exec(r.Context(), `DELETE FROM phara_team_members WHERE team_id=2 AND account_id=4; INSERT INTO phara_team_members(team_id,account_id) VALUES(2,4)`); e != nil {
				t.Error("fixture membership transition failed")
			}
		}
	}))
	defer server.Close()
	fixture.origin = server.URL
	// Exact synthetic HTTPS cert trust, not a bypass or system trust change.
	ca := filepath.Join(t.TempDir(), "fixture-ca.pem")
	if e := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0600); e != nil {
		t.Fatal(e)
	}
	input, e := json.Marshal(map[string]string{"origin": server.URL, "cookie": cookie, "profileId": v.profileID, "tabId": v.tabID})
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", filepath.Join("..", "..", "clients", "desktop", "client-cache-workspace-fixture-run.cjs"))
	// Keep actual user credentials out of the child process. Node needs its own
	// executable path and OS temp, no repo/deployment tokens or DB settings.
	for _, key := range []string{"PATH", "Path", "SystemRoot", "TEMP", "TMP", "HOME", "USERPROFILE"} {
		if val, ok := os.LookupEnv(key); ok {
			cmd.Env = append(cmd.Env, key+"="+val)
		}
	}
	cmd.Env = append(cmd.Env, "NODE_EXTRA_CA_CERTS="+ca)
	cmd.Stdin = bytes.NewReader(input)
	out, e := cmd.CombinedOutput()
	clear(input)
	if e != nil || !bytes.Equal(out, []byte("proof-bridge-fixture: PASS\n")) || calls.Load() != 6 {
		t.Fatalf("actual fixture bridge failed (redacted; calls=%d)", calls.Load())
	}
	t.Log("actual PG + TLS + host adapter + encrypted vault with revoke/rejoin PASS")
}
