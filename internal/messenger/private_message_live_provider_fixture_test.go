package messenger

// Test-only HTTPS bridge for an actual one-message receipt, separate from the
// workspace task/document adapter. Real gateway/TLS deployment is not used.
import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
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
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/auth"
	"phara/internal/platform"
)

const messageLivePath = "/fixture/private-message-snapshot-proof-v1"

type messageLiveRequest struct {
	Nonce     string `json:"nonce"`
	Operation string `json:"operation"`
	ProfileID string `json:"profileId"`
	TabID     string `json:"tabId"`
	ChannelID string `json:"channelId"`
	MessageID string `json:"messageId"`
	Version   int64  `json:"version"`
}

func derivedMessageFixtureUUID(label string, values ...string) string {
	digest := sha256.Sum256([]byte(label + "\x00" + strings.Join(values, "\x00")))
	digest[6] = (digest[6] & 0x0f) | 0x80
	digest[8] = (digest[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", digest[:4], digest[4:6], digest[6:8], digest[8:10], digest[10:16])
}

// Cookie -> actual signed short-lived ticket -> actual RemoteIdentity and
// Store checks. Every provider request obtains a new actual ticket, not a
// renderer-supplied capability. No durable provider/session proof is issued.
func runMessageLiveProvider(t *testing.T, idDB, identityAdmin *pgxpool.Pool, store Store, issuer platform.Signer, verifier platform.Verifier, gateway, service []byte, reader int64, cookie string, owner platform.Capability, ownerTicket string, previousIdentity Introspector) {
	t.Helper()
	native := os.Getenv("PHARA_TEST_PRIVATE_LIVE_DPAPI") == "1"
	android := os.Getenv("PHARA_TEST_PRIVATE_LIVE_ANDROID") == "1"
	if native && (android || runtime.GOOS != "windows" || os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" || os.Getenv("RUNNER_OS") != "Windows") {
		t.Fatal("actual hosted Windows required")
	}
	if android && (runtime.GOOS != "linux" || os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" || os.Getenv("RUNNER_OS") != "Linux" || os.Getenv("CI") != "true" || !slices.Contains([]string{"28", "33"}, os.Getenv("PHARA_CACHE_FIXTURE_API"))) {
		t.Fatal("actual hosted Android required")
	}
	timeout := 20 * time.Second
	if native || android {
		timeout = 210 * time.Second
	}
	ctx, cancel := context.WithTimeout(t.Context(), timeout)
	defer cancel()
	// Fresh private message after a real current membership, not old history.
	ch, e := store.CreateChannel(ctx, owner.Subject, channelInput{Kind: "text", Visibility: "private", Name: "native fixture"})
	if e != nil {
		t.Fatal("message fixture channel failed")
	}
	if e = store.ChangeMember(ctx, owner.Subject, ch.ID, reader, true); e != nil {
		t.Fatal("message fixture membership failed")
	}
	sent, e := store.SendMessage(ctx, owner, ownerTicket, ch.ID, MessageInput{ClientMessageID: platform.RandomID(), SchemaVersion: 1, Body: json.RawMessage(fixtureBody)}, nil, previousIdentity)
	if e != nil || sent.Message.Seq != 1 {
		t.Fatal("message fixture actual send failed")
	}
	target := messageFixtureTarget{"message", ch.ID, sent.Message.ID, sent.Message.Version}
	profile, tab := platform.RandomID(), platform.RandomID()
	cookieHash := sha256.Sum256([]byte(cookie))
	f := messageReceiptFixture{lineage: platform.RandomID()}
	var origin, authorityURL string
	var boundExpiry int64
	var calls atomic.Int32
	var inFlight atomic.Bool
	var revokedEpoch, hiddenEpoch int64
	client := platform.InternalClient(3 * time.Second)
	// The exact single process fixture owns the only proof, bounded by the
	// original signed capability expiration; each fresh ticket must cover it.
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		deny := func() { w.WriteHeader(http.StatusForbidden) }
		fail := func() {
			t.Error("private message provider fixture failed (redacted)")
			w.WriteHeader(http.StatusServiceUnavailable)
		}
		if r.TLS == nil || r.Host != strings.TrimPrefix(origin, "https://") || r.Method != "POST" || r.URL.Path != messageLivePath || r.URL.RawQuery != "" || r.Header.Get("Content-Type") != "application/json" || len(r.Header.Values("Origin")) != 1 || r.Header.Get("Origin") != origin || len(r.Header.Values("X-Phara-Account")) != 1 || r.Header.Get("X-Phara-Account") != strconv.FormatInt(reader, 10) || len(r.Header.Values("Cookie")) != 1 {
			deny()
			return
		}
		cookies := r.Cookies()
		if len(cookies) != 1 || cookies[0].Name != "__Host-phara_session" || cookies[0].Value != cookie || len(r.Header.Values("X-Phara-Capability")) != 0 || len(r.Header.Values("Authorization")) != 0 {
			deny()
			return
		}
		raw, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 2048))
		var in messageLiveRequest
		if e != nil || json.Unmarshal(raw, &in) != nil || !platform.ValidID(in.Nonce) {
			deny()
			return
		}
		exact, e := json.Marshal(in)
		if e != nil || !bytes.Equal(raw, exact) || in.ProfileID != profile || in.TabID != tab || in.ChannelID != target.ChannelID || in.MessageID != target.MessageID || in.Version != target.Version {
			deny()
			return
		}
		if !inFlight.CompareAndSwap(false, true) {
			deny()
			return
		}
		defer inFlight.Store(false)
		n := calls.Add(1)
		want := "inspect"
		if n == 1 || n == 7 || n == 10 {
			want = "enroll"
		}
		if n > 13 || in.Operation != want {
			fail()
			return
		}
		ticketReq, e := http.NewRequestWithContext(r.Context(), "GET", authorityURL+"/internal/platform/ticket", nil)
		if e != nil {
			fail()
			return
		}
		ticketReq.Header.Set("X-Phara-Gateway-Key", base64.StdEncoding.EncodeToString(gateway))
		ticketReq.Header.Set("X-Phara-Account", strconv.FormatInt(reader, 10))
		ticketReq.AddCookie(cookies[0])
		reply, e := client.Do(ticketReq)
		if e != nil {
			fail()
			return
		}
		reply.Body.Close()
		ticket := reply.Header.Get("X-Phara-Capability")
		if reply.StatusCode != 204 || ticket == "" {
			fail()
			return
		}
		cap, e := verifier.Verify(ticket, time.Now())
		if e != nil || cap.Subject != reader {
			fail()
			return
		}
		// Keep the existing receipt gate exact. Only credential injection by this
		// trusted test gateway is new; the provider never sends a capability.
		scoped := r.Clone(r.Context())
		u := *r.URL
		u.Path = "/fixture/private-message-receipt"
		scoped.URL = &u
		scoped.Header.Set("X-Phara-Capability", ticket)
		var p messageFixtureReceipt
		var payload []byte
		if want == "enroll" {
			boundExpiry = cap.ExpiresAt
			expiry := min(time.Now().Add(50*time.Second).Unix(), boundExpiry)
			f.receipt = nil
			p, e = f.current(scoped, target, expiry)
			if e == nil {
				f.receipt = &p
			}
			// Fetch the actual current selected message via the ordinary ACL path,
			// recompute canonical bytes, then independently recheck the receipt.
			if e == nil {
				var m Message
				m, e = store.MessageByID(r.Context(), reader, target.ChannelID, target.MessageID)
				if e == nil {
					payload, e = canonicalMessageFixture(m)
				}
			}
			if e == nil {
				digest := sha256.Sum256(payload)
				if hex.EncodeToString(digest[:]) != p.Digest {
					e = errMessageSnapshot
				}
			}
			if e == nil {
				var last messageFixtureReceipt
				last, e = f.inspect(scoped, target)
				if last != p {
					e = errMessageSnapshot
				}
			}
		} else {
			if n == 9 {
				if f.receipt == nil {
					fail()
					return
				}
				f.receipt.ExpiresAt = time.Now().Unix() - 1
			}
			p, e = f.inspect(scoped, target)
			if e == nil && cap.ExpiresAt < boundExpiry {
				e = errMessageSnapshot
			}
		}
		defer clear(payload)
		if n == 6 || n == 9 || n == 13 {
			if e == nil || payload != nil || f.receipt != nil || n == 6 && cap.SessionEpoch <= revokedEpoch || n == 13 && cap.SessionEpoch != hiddenEpoch {
				fail()
				return
			}
			deny()
			return
		}
		if e != nil || p.Purpose != messageFixturePurpose || p.Scope != store.Scope || p.Account != reader || p.Target != target || p.SessionEpoch != cap.SessionEpoch || p.Origin != origin || p.Membership < 1 || p.JoinedAt.IsZero() {
			fail()
			return
		}
		if n == 5 {
			// Legitimate private channel membership remains current. Actual identity
			// credential epoch rotation revokes the first proof after its successful
			// pre-decrypt observation; the next request must independently deny it.
			result, e := identityAdmin.Exec(r.Context(), `UPDATE phara_web_sessions SET expires_at=expires_at+interval '1 minute' WHERE token_hash=$1`, cookieHash[:])
			if e != nil || result.RowsAffected() != 1 {
				fail()
				return
			}
			revokedEpoch = p.SessionEpoch
			f.lineage = platform.RandomID()
		}
		if n == 12 {
			// Independently revoke just this message while preserving the live session,
			// membership and lineage. The second post-unwrap inspect must deny.
			if e = store.HideMessage(r.Context(), cap, target.ChannelID, target.MessageID); e != nil {
				fail()
				return
			}
			if _, e = store.MessageByID(r.Context(), reader, target.ChannelID, target.MessageID); e != errChannelNotFound {
				fail()
				return
			}
			if _, e = store.MessageByID(r.Context(), owner.Subject, target.ChannelID, target.MessageID); e != nil {
				fail()
				return
			}
			hiddenEpoch = p.SessionEpoch
		}
		// Derived nonsecret UUID aliases, never raw session IDs. Bind current exact
		// channel/member ID/join instant into the fixture-specific lineage alias.
		session := derivedMessageFixtureUUID("message-fixture-session", p.SessionBinding)
		lineage := derivedMessageFixtureUUID("message-fixture-lineage", p.Scope, p.Lineage, strconv.FormatInt(p.Account, 10), target.ChannelID, strconv.FormatInt(p.Membership, 10), p.JoinedAt.UTC().Format(time.RFC3339Nano))
		response := map[string]any{"nonce": in.Nonce, "purpose": "private-snapshot-draft-v1", "origin": p.Origin, "serverScope": p.Scope, "profileId": profile, "tabId": tab, "accountId": p.Account, "channelId": target.ChannelID, "messageId": target.MessageID, "version": target.Version, "sessionBinding": session, "sessionEpoch": p.SessionEpoch, "authorityLineage": lineage, "authorityEpoch": p.ContextRevision, "sessionExpiresAt": boundExpiry * 1000, "receiptExpiresAt": p.ExpiresAt * 1000, "payloadDigest": p.Digest}
		if want == "enroll" {
			response["payload"] = base64.StdEncoding.EncodeToString(payload)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(response)
	})
	https := httptest.NewUnstartedServer(handler)
	key, e := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if e != nil {
		t.Fatal("TLS fixture key failed")
	}
	now := time.Now()
	cert := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Phara isolated message fixture"}, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour), IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, IsCA: true, BasicConstraintsValid: true}
	der, e := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	if e != nil {
		t.Fatal("TLS fixture certificate failed")
	}
	https.TLS = &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}
	https.StartTLS()
	defer https.Close()
	origin = https.URL
	if !strings.HasPrefix(origin, "https://127.0.0.1:") {
		t.Fatal("literal loopback TLS required")
	}
	readerService, e := auth.NewPlatformReader(idDB, origin)
	if e != nil {
		t.Fatal("message identity reader failed")
	}
	// The readiness URLs are never called in this proof. Existing internal
	// ticket/introspection API only, with actual scoped DB-backed reader.
	facade, e := auth.NewPlatformFacade(readerService, auth.PlatformConfig{Scope: store.Scope, Signer: issuer, Keys: verifier.Keys, GatewayKey: gateway, ServiceKey: service, WorkspaceOrigin: origin, MessengerOrigin: origin})
	if e != nil {
		t.Fatal("message identity facade failed")
	}
	mux := http.NewServeMux()
	facade.Register(mux)
	authority := httptest.NewServer(mux)
	defer authority.Close()
	authorityURL = authority.URL
	identity, e := NewRemoteIdentity(authorityURL, service)
	if e != nil {
		t.Fatal("message live identity unavailable")
	}
	f.server = Server{Store: store, Identity: identity, PublicOrigin: origin, Tickets: verifier}
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: https.Certificate().Raw})
	input, e := json.Marshal(map[string]any{"origin": origin, "ca": string(ca), "cookie": cookie, "serverScope": store.Scope, "accountId": reader, "profileId": profile, "tabId": tab, "channelId": target.ChannelID, "messageId": target.MessageID, "version": target.Version})
	if e != nil {
		t.Fatal("message fixture input failed")
	}
	defer clear(input)
	mode, script := "synthetic", "client-cache-private-live-fixture-run.cjs"
	marker := "private-live-message-boundary: PASS (synthetic protector)"
	if native {
		mode = "hosted-dpapi"
		marker = "private-live-message-boundary: PASS (actual hosted DPAPI, distinct processes)"
	}
	if android {
		mode = "hosted-dpapi"
		script = "client-cache-private-live-android-run.cjs"
		marker = "private-live-message-boundary: PASS (actual hosted Android Keystore, distinct processes)"
	}
	cmd := exec.CommandContext(ctx, "node", filepath.Join("..", "..", "clients", "desktop", script), mode)
	for _, key := range []string{"PATH", "Path", "SystemRoot", "WINDIR", "TEMP", "TMP", "HOME", "USERPROFILE", "LOCALAPPDATA", "APPDATA", "RUNNER_TEMP", "GITHUB_ACTIONS", "RUNNER_ENVIRONMENT", "RUNNER_OS", "COMSPEC", "ProgramFiles", "ProgramFiles(x86)", "CI", "PHARA_CACHE_FIXTURE_API", "ANDROID_HOME", "ANDROID_SDK_ROOT", "ANDROID_AVD_HOME", "JAVA_HOME"} {
		if value, ok := os.LookupEnv(key); ok {
			cmd.Env = append(cmd.Env, key+"="+value)
		}
	}
	cmd.Stdin = bytes.NewReader(input)
	out, e := cmd.CombinedOutput()
	// Only exact allowlisted phase counts and fixed marker enter logs.
	pipe, phases := 0, 0
	var diagnostics []string
	allowed := []string{"runner-entry", "runner-input", "runner-hosted-check", "runner-config", "runner-owned-base", "runner-codec-bundled", "runner-electron-found", "runner-spawn", "runner-child-pid", "runner-child-timeout", "runner-child-zero-exit", "runner-child-nonzero-exit", "runner-pipe-error", "pipe-ready", "pipe-input", "pipe-peer", "pipe-complete", "pipe-refused", "child-entry", "child-arguments", "child-owned-base", "child-profile", "child-input", "child-ready", "child-codec", "child-storage", "child-provider", "child-wire-first", "child-wire-next", "child-mode-complete", "child-refused"}
	for _, line := range strings.Split(strings.ReplaceAll(string(out), "\r\n", "\n"), "\n") {
		if phase, ok := strings.CutPrefix(line, "private-live-phase="); ok && slices.Contains(allowed, phase) && len(diagnostics) < 160 {
			diagnostics = append(diagnostics, line)
		}
		if phase, ok := strings.CutPrefix(line, "android-live-stage="); ok && slices.Contains([]string{"device-guarded", "reverse-owned", "fifo-ready", "fifo-sent", "input", "fifo", "config", "first-proof", "encrypt-write", "decrypt-read", "second-proof", "revoke-purge", "expiry-purge", "complete"}, phase) && len(diagnostics) < 160 {
			diagnostics = append(diagnostics, line)
		}
		if line == "private-live-phase=pipe-complete" {
			pipe++
		}
		if slices.Contains([]string{"android-live-phase=live-write", "android-live-phase=live-read", "android-live-phase=live-revoke", "android-live-phase=live-expired"}, line) {
			phases++
		}
	}
	if e != nil || calls.Load() != 13 || !slices.Contains(strings.Split(strings.ReplaceAll(string(out), "\r\n", "\n"), "\n"), marker) || native && pipe != 7 || android && phases != 7 {
		for _, phase := range diagnostics {
			t.Log(phase)
		}
		t.Fatalf("message live provider refused (redacted), calls=%d, pipe=%d, phases=%d", calls.Load(), pipe, phases)
	}
	t.Log(marker + "; actual same-server PG/TLS receipt before/after, identity epoch revoke, expiry denial and actual message hide without session rotation")
}
