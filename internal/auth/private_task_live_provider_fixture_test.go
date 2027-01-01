package auth

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"phara/internal/platform"
)

// Test-only HTTPS route on an explicitly owned synthetic loopback server.
// This file is never compiled into production. No persistent credential or proof
// transfer between CI jobs; one fresh actual server/session throughout the run.
const livePrivateTaskFixturePath = "/fixture/private-task-snapshot-proof-v1"
const livePrivateDocumentFixturePath = "/fixture/private-document-snapshot-proof-v1"

type livePrivateTaskFixtureRequest struct {
	Nonce      string `json:"nonce"`
	Operation  string `json:"operation"`
	ProfileID  string `json:"profileId"`
	TabID      string `json:"tabId"`
	SpaceID    int64  `json:"spaceId"`
	TaskID     int64  `json:"taskId,omitempty"`
	DocumentID int64  `json:"documentId,omitempty"`
	Version    int64  `json:"version"`
}

// Only fixed phase names emitted by the test harness may enter CI logs. Never
// print exception text, process output, paths, request bodies or credentials.
func privateLiveFixturePhases(raw []byte) []string {
	const prefix = "private-live-phase="
	allowed := []string{"runner-module-entry", "child-module-entry", "pipe-ready", "pipe-input", "pipe-peer", "pipe-complete", "pipe-refused", "runner-pipe-error", "runner-pipe-input-ended", "runner-entry", "runner-input", "runner-hosted-check", "runner-config", "runner-owned-base", "runner-codec-bundled", "runner-electron-found", "runner-spawn", "runner-child-pid", "runner-stdin-ended", "runner-stdin-error", "runner-spawn-error", "runner-child-timeout", "runner-child-zero-exit", "runner-child-nonzero-exit", "child-entry", "child-arguments", "child-owned-base", "child-input", "child-profile", "child-ready", "child-codec", "child-storage", "child-provider", "child-wire-first", "child-wire-next", "child-mode-complete", "child-refused"}
	var phases []string
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSuffix(line, "\r")
		if name, ok := strings.CutPrefix(line, prefix); ok && slices.Contains(allowed, name) && len(phases) < 160 {
			phases = append(phases, name)
		}
	}
	return phases
}

func TestPrivateLiveFixtureDiagnosticsRedacted(t *testing.T) {
	raw := []byte("private-live-phase=runner-entry\r\nprivate-live-phase=child-ready\nprivate-live-phase=credential\nprivate-live-phase=child-ready secret\nraw error secret\nprivate-live-phase=runner-child-nonzero-exit\n")
	if got := privateLiveFixturePhases(raw); !slices.Equal(got, []string{"runner-entry", "child-ready", "runner-child-nonzero-exit"}) {
		t.Fatal("fixture diagnostics must allow only exact fixed markers")
	}
}

// Common test-only wire/transport boundary. The object kind is chosen by the
// trusted fixture, never a request parameter. Each callback re-admits the exact
// current task or published document through its own receipt table.
type livePrivateFixtureReceipt privateTaskSnapshotReceipt
type livePrivateFixtureBinding struct {
	selection workspaceRestorationSelection
	version   int64
	document  bool
	observe   func(*Service, *http.Request, bool) (livePrivateFixtureReceipt, []byte, error)
}

func runLivePrivateTaskProviderFixture(t *testing.T, s *Service, cookie string, k privateTaskSnapshotKey) {
	t.Helper()
	if !k.valid() {
		t.Fatal("bad task fixture selection")
	}
	runLivePrivateProviderFixture(t, s, cookie, livePrivateFixtureBinding{selection: k.selection, version: k.version, observe: func(live *Service, r *http.Request, enroll bool) (livePrivateFixtureReceipt, []byte, error) {
		if enroll {
			proof, raw, e := live.enrollPrivateTaskSnapshotFixture(r, k)
			return livePrivateFixtureReceipt(proof), raw, e
		}
		proof, e := live.inspectPrivateTaskSnapshotFixture(r, k)
		return livePrivateFixtureReceipt(proof), nil, e
	}})
}
func runLivePrivateDocumentProviderFixture(t *testing.T, s *Service, cookie string, k privateDocumentSnapshotKey) {
	t.Helper()
	if !k.valid() {
		t.Fatal("bad document fixture selection")
	}
	runLivePrivateProviderFixture(t, s, cookie, livePrivateFixtureBinding{selection: k.selection, version: k.version, document: true, observe: func(live *Service, r *http.Request, enroll bool) (livePrivateFixtureReceipt, []byte, error) {
		if enroll {
			proof, raw, e := live.enrollPrivateDocumentSnapshotFixture(r, k)
			return livePrivateFixtureReceipt(proof), raw, e
		}
		proof, e := live.inspectPrivateDocumentSnapshotFixture(r, k)
		return livePrivateFixtureReceipt(proof), nil, e
	}})
}
func runLivePrivateProviderFixture(t *testing.T, s *Service, cookie string, binding livePrivateFixtureBinding) {
	t.Helper()
	selection, version := binding.selection, binding.version
	path, idKey, objectID, markerPrefix := livePrivateTaskFixturePath, "taskId", selection.taskID, "private-live-boundary"
	expirySQL := `UPDATE phara_private_task_snapshot_receipt_fixture SET enrolled_at=now()-interval '2 minutes',expires_at=now()-interval '1 minute' WHERE account_id=4`
	if binding.document {
		path, idKey, objectID, markerPrefix = livePrivateDocumentFixturePath, "documentId", selection.documentID, "private-live-document-boundary"
		expirySQL = `UPDATE phara_private_document_snapshot_receipt_fixture SET enrolled_at=now()-interval '2 minutes',expires_at=now()-interval '1 minute' WHERE account_id=4`
	}
	native := os.Getenv("PHARA_TEST_PRIVATE_LIVE_DPAPI") == "1"
	android := os.Getenv("PHARA_TEST_PRIVATE_LIVE_ANDROID") == "1"
	if android && (native || runtime.GOOS != "linux" || os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" || os.Getenv("RUNNER_OS") != "Linux" || os.Getenv("CI") != "true" || !slices.Contains([]string{"28", "33"}, os.Getenv("PHARA_CACHE_FIXTURE_API"))) {
		t.Fatal("actual hosted Android cache fixture required")
	}
	if native && (runtime.GOOS != "windows" || os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" || os.Getenv("RUNNER_OS") != "Windows") {
		t.Fatal("live provider fixture requires actual hosted Windows")
	}
	timeout := 20 * time.Second
	mode := "synthetic"
	if native || android {
		timeout = 150 * time.Second
		mode = "hosted-dpapi"
	}
	ctx, cancel := context.WithTimeout(t.Context(), timeout)
	defer cancel()
	live := &Service{db: s.db, secure: true, now: time.Now}
	var calls atomic.Int32
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !strings.HasPrefix(live.origin, "https://127.0.0.1:") || r.TLS == nil || r.Host != strings.TrimPrefix(live.origin, "https://") || r.URL.Path != path || r.URL.RawQuery != "" || r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" {
			w.WriteHeader(403)
			return
		}
		var in livePrivateTaskFixtureRequest
		raw, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 2048))
		if e != nil || json.Unmarshal(raw, &in) != nil || !platform.ValidID(in.Nonce) {
			w.WriteHeader(403)
			return
		}
		exact, e := json.Marshal(in)
		if e != nil || !bytes.Equal(raw, exact) {
			w.WriteHeader(403)
			return
		}
		if in.ProfileID != selection.profileID || in.TabID != selection.tabID || in.SpaceID != selection.spaceID || in.Version != version || (binding.document && (in.DocumentID != objectID || in.TaskID != 0)) || (!binding.document && (in.TaskID != objectID || in.DocumentID != 0)) {
			w.WriteHeader(403)
			return
		}
		n := calls.Add(1)
		want := "inspect"
		if n == 1 || n == 7 {
			want = "enroll"
		}
		if n > 9 || in.Operation != want {
			t.Error("unexpected private fixture proof sequence")
			w.WriteHeader(503)
			return
		}
		if n == 9 { // Actual stored receipt expiry, not a local clock or client claim.
			if changed, err := live.db.Exec(ctx, expirySQL); err != nil || changed.RowsAffected() != 1 {
				t.Error("fixture expiry mutation failed")
				w.WriteHeader(503)
				return
			}
		}
		receipt, payload, e := binding.observe(live, r, want == "enroll")
		defer clear(payload)
		if n == 6 || n == 9 {
			if !errors.Is(e, errRestorationDenied) || payload != nil {
				t.Error("real revoked/expired private receipt not denied")
				w.WriteHeader(503)
				return
			}
			w.WriteHeader(403)
			return
		}
		if e != nil {
			t.Error("live private receipt unavailable (redacted)")
			w.WriteHeader(503)
			return
		}
		if n == 5 { // Proof was valid at first observation; actual ACL changes before
			// the child sees it, then independently rechecks after provider decrypt.
			if changed, err := live.db.Exec(ctx, `DELETE FROM phara_team_members WHERE team_id=2 AND account_id=4`); err != nil || changed.RowsAffected() != 1 {
				t.Error("fixture revoke failed")
				w.WriteHeader(503)
				return
			}
			if changed, err := live.db.Exec(ctx, `INSERT INTO phara_team_members(team_id,account_id) VALUES(2,4)`); err != nil || changed.RowsAffected() != 1 {
				t.Error("fixture rejoin failed")
				w.WriteHeader(503)
				return
			}
			if _, e = live.db.Exec(ctx, `SELECT public.phara_rotate_workspace_acl_lineage_draft()`); e != nil {
				t.Error("fixture lineage rotation failed")
				w.WriteHeader(503)
				return
			}
		}
		a := receipt.admission
		observedObjectID := a.selection.taskID
		if binding.document {
			observedObjectID = a.selection.documentID
		}
		if a.selection != selection || observedObjectID != objectID || receipt.version != version || receipt.purpose != privateTaskSnapshotPurpose || a.accountID != 4 {
			t.Error("fixture receipt target mismatch")
			w.WriteHeader(503)
			return
		}
		response := map[string]any{"nonce": in.Nonce, "purpose": receipt.purpose, "origin": live.origin, "serverScope": a.serverScope, "profileId": a.selection.profileID, "tabId": a.selection.tabID, "accountId": a.accountID, "spaceId": a.selection.spaceID, idKey: observedObjectID, "version": receipt.version, "sessionBinding": a.sessionBinding, "sessionEpoch": a.sessionEpoch, "authorityLineage": receipt.epoch.lineage, "authorityEpoch": receipt.epoch.value, "sessionExpiresAt": a.sessionExpiresAt.UnixMilli(), "receiptExpiresAt": receipt.expiresAt.UnixMilli(), "payloadDigest": hex.EncodeToString(receipt.digest[:])}
		if want == "enroll" {
			response["payload"] = base64.StdEncoding.EncodeToString(payload)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(response)
	}))
	if android || binding.document { // Fresh per-job private key, never the public httptest default key.
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal("fixture TLS key generation failed")
		}
		now := time.Now()
		template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Phara isolated fixture"}, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour), IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, IsCA: true, BasicConstraintsValid: true}
		der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
		if err != nil {
			t.Fatal("fixture TLS certificate generation failed")
		}
		server.TLS = &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}
	}
	server.StartTLS()
	defer server.Close()
	live.origin = server.URL
	if !strings.HasPrefix(server.URL, "https://127.0.0.1:") {
		t.Fatal("literal loopback TLS fixture required")
	}
	var scope string
	if e := live.db.QueryRow(ctx, `SELECT server_scope::text FROM phara_platform_config WHERE singleton`).Scan(&scope); e != nil || !platform.ValidID(scope) {
		t.Fatal("actual fixture server scope unavailable")
	}
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	input, e := json.Marshal(map[string]any{"origin": server.URL, "ca": string(ca), "cookie": cookie, "serverScope": scope, "accountId": 4, "profileId": selection.profileID, "tabId": selection.tabID, "spaceId": selection.spaceID, idKey: objectID, "version": version})
	if e != nil {
		t.Fatal("fixture input failed")
	}
	defer clear(input)
	script := "client-cache-private-live-fixture-run.cjs"
	if android {
		script = "client-cache-private-live-android-run.cjs"
	}
	cmd := exec.CommandContext(ctx, "node", filepath.Join("..", "..", "clients", "desktop", script), mode)
	// No real credentials/deployment env passed to child, synthetic cookie only
	// over stdin. Hosted provider needs its own disposable profile/runner temp.
	for _, key := range []string{"PATH", "Path", "SystemRoot", "WINDIR", "TEMP", "TMP", "HOME", "USERPROFILE", "LOCALAPPDATA", "APPDATA", "RUNNER_TEMP", "GITHUB_ACTIONS", "RUNNER_ENVIRONMENT", "RUNNER_OS", "COMSPEC", "ProgramFiles", "ProgramFiles(x86)", "CI", "PHARA_CACHE_FIXTURE_API", "ANDROID_HOME", "ANDROID_SDK_ROOT", "ANDROID_AVD_HOME", "JAVA_HOME"} {
		if val, ok := os.LookupEnv(key); ok {
			cmd.Env = append(cmd.Env, key+"="+val)
		}
	}
	cmd.Stdin = bytes.NewReader(input)
	out, e := cmd.CombinedOutput()
	if native {
		var exit *exec.ExitError
		switch {
		case ctx.Err() != nil:
			t.Log("private-live-runner-status=deadline")
		case e == nil:
			t.Log("private-live-runner-status=zero-exit")
		case errors.As(e, &exit):
			t.Log("private-live-runner-status=nonzero-exit")
		default:
			t.Log("private-live-runner-status=launch-error")
		}
		for _, phase := range privateLiveFixturePhases(out) {
			t.Log("private-live-phase=" + phase)
		}
		if len(privateLiveFixturePhases(out)) == 0 {
			t.Log("private-live-phase=no-allowlisted-runner-output")
		}
	}
	if android {
		for _, line := range strings.Split(string(out), "\n") {
			if phase, ok := strings.CutPrefix(strings.TrimSuffix(line, "\r"), "android-live-phase="); ok && slices.Contains([]string{"live-write", "live-read", "live-revoke", "live-expired"}, phase) {
				t.Log("android-live-phase=" + phase)
			}
			if stage, ok := strings.CutPrefix(strings.TrimSuffix(line, "\r"), "android-live-stage="); ok && slices.Contains([]string{"device-guarded", "reverse-owned", "fifo-ready", "fifo-sent", "input", "fifo", "config", "first-proof", "encrypt-write", "decrypt-read", "second-proof", "revoke-purge", "expiry-purge", "complete"}, stage) {
				t.Log("android-live-stage=" + stage)
			}
		}
	}
	marker := markerPrefix + ": PASS (synthetic protector)"
	if android {
		marker = markerPrefix + ": PASS (actual hosted Android Keystore, distinct processes)"
	}
	if native {
		marker = markerPrefix + ": PASS (actual hosted DPAPI, distinct processes)"
	}
	if e != nil || !strings.Contains(string(out), marker) || calls.Load() != 9 {
		t.Fatalf("live private provider boundary failed (redacted; calls=%d)", calls.Load())
	}
	t.Log(marker + "; actual same-server PG/TLS receipt before/after, revoke/rejoin/lineage and expiry denial")
}
