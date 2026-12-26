package platform

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestCapabilityAudienceScopeExpiryRoleAndRotation(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	scope, session := RandomID(), RandomID()
	public, private, _ := ed25519.GenerateKey(nil)
	signer := Signer{KeyID: "v1", Key: private}
	claims := Capability{Subject: 42, SessionID: session, SessionEpoch: 3, Permissions: []string{"messenger:access", "platform:admin"}}
	token, err := signer.Issue(claims, now, scope, now.Add(20*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	verifier := Verifier{Scope: scope, Audience: "messenger", Keys: map[string]ed25519.PublicKey{"v1": public}}
	verified, err := verifier.Verify(token, now)
	if err != nil || verified.Subject != 42 || verified.SessionID != session || verified.SessionEpoch != 3 || !verified.Has("platform:admin") || verified.ExpiresAt != now.Add(20*time.Second).Unix() {
		t.Fatalf("invalid capability %v", err)
	}
	for _, test := range []struct {
		name  string
		value string
		at    time.Time
		v     Verifier
	}{
		{"expiry", token, now.Add(20 * time.Second), verifier},
		{"other server", token, now, Verifier{Scope: RandomID(), Audience: "messenger", Keys: verifier.Keys}},
		{"other audience", token, now, Verifier{Scope: scope, Audience: "workspace", Keys: verifier.Keys}},
		{"tampered", token[:len(token)-3] + "AAA", now, verifier},
		{"unknown key", token, now, Verifier{Scope: scope, Audience: "messenger", Keys: map[string]ed25519.PublicKey{}}},
		{"rotation ended", token, now, Verifier{Scope: scope, Audience: "messenger", Keys: verifier.Keys, KeyNotAfter: map[string]time.Time{"v1": now}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := test.v.Verify(test.value, test.at); err == nil {
				t.Fatal("forged/expired ticket accepted")
			}
		})
	}
	// Even a signed capability with ambiguous duplicate fields is rejected.
	raw, _ := json.Marshal(verified)
	raw = append(raw[:len(raw)-1], []byte(`,"subject":99}`)...)
	prefix := "v1." + base64.RawURLEncoding.EncodeToString(raw)
	duplicate := prefix + "." + base64.RawURLEncoding.EncodeToString(ed25519.Sign(private, []byte(prefix)))
	if _, err = verifier.Verify(duplicate, now); err == nil {
		t.Fatal("ambiguous token accepted")
	}
	claims.Permissions = append(claims.Permissions, "workspace:admin")
	if _, err = signer.Issue(claims, now, scope, now.Add(time.Hour)); err == nil {
		t.Fatal("arbitrary permission minted")
	}
}

func TestWebhookExactBodyTypeAndReplayGuards(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	scope := RandomID()
	key := WebhookKey{ID: "current", Secret: bytes.Repeat([]byte{7}, 32)}
	verifier := WebhookVerifier{Scope: scope, Keys: map[string][]byte{key.ID: key.Secret}}
	event := Event{EventID: RandomID(), Version: 1, Source: "identity", Audience: "messenger", ServerScope: scope, Type: "identity.profile.updated", AggregateID: "account:42", AggregateVersion: 3, OccurredAt: now, Payload: json.RawMessage(`{"accountId":42}`)}
	body, _ := json.Marshal(event)
	headers, err := key.Sign(body, now)
	if err != nil {
		t.Fatal(err)
	}
	received, err := verifier.Verify(headers, body, now)
	if err != nil || received.Event.EventID != event.EventID || !ValidID(received.Nonce) || !bytes.Equal(received.Body, body) {
		t.Fatalf("valid webhook rejected: %v", err)
	}
	for _, test := range []struct {
		name    string
		headers http.Header
		body    []byte
		at      time.Time
		v       WebhookVerifier
	}{
		{"expired timestamp", headers, body, now.Add(6 * time.Minute), verifier},
		{"other scope", headers, body, now, WebhookVerifier{Scope: RandomID(), Keys: verifier.Keys}},
		{"body bytes changed", headers, append(append([]byte(nil), body...), byte(' ')), now, verifier},
		{"wrong key", headers, body, now, WebhookVerifier{Scope: scope, Keys: map[string][]byte{key.ID: bytes.Repeat([]byte{8}, 32)}}},
		{"old key deadline", headers, body, now, WebhookVerifier{Scope: scope, Keys: verifier.Keys, KeyNotAfter: map[string]time.Time{key.ID: now}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := test.v.Verify(test.headers, test.body, test.at); err == nil {
				t.Fatal("invalid webhook accepted")
			}
		})
	}
	duplicates := headers.Clone()
	duplicates.Add(HeaderNonce, RandomID())
	if _, err = verifier.Verify(duplicates, body, now); err == nil {
		t.Fatal("duplicate signature header accepted")
	}
	for _, payload := range []string{`{"accountId":42,"email":"secret@example.org"}`, `{"accountId":42,"accountId":43}`, `{"accountId":43}`, `{"accountId":-1}`} {
		event.Payload = json.RawMessage(payload)
		body, _ = json.Marshal(event)
		headers, _ = key.Sign(body, now)
		if _, err = verifier.Verify(headers, body, now); err == nil {
			t.Fatal("unauthorized or ambiguous payload accepted")
		}
	}
	event.Payload = json.RawMessage(`{"accountId":42}`)
	event.Audience = "workspace"
	body, _ = json.Marshal(event)
	headers, _ = key.Sign(body, now)
	if _, err = verifier.Verify(headers, body, now); err == nil {
		t.Fatal("wrong receiver accepted")
	}
}

func TestInternalEndpointsAndNoRedirect(t *testing.T) {
	for _, origin := range []string{"https://example.com:443", "http://169.254.169.254:80", "http://messenger:70000", "http://messenger:8080/a", "http://user@messenger:8080", "http://messenger:8080?x=1", "http://messenger:8080/#fragment", "file:///etc/passwd"} {
		if _, err := InternalEndpoint(origin, "messenger", "/internal/webhooks/v1/events"); err == nil {
			t.Fatalf("unsafe destination accepted: %s", origin)
		}
	}
	if _, err := InternalEndpoint("http://messenger:8080", "messenger", "/internal/../admin"); err == nil {
		t.Fatal("unapproved path accepted")
	}
	if _, err := InternalEndpoint("http://app:8080", "app", "/readyz"); err != nil {
		t.Fatal(err)
	}
	calls := 0
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++; w.WriteHeader(200) }))
	defer destination.Close()
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, destination.URL, http.StatusTemporaryRedirect)
	}))
	defer origin.Close()
	endpoint, err := InternalEndpoint(origin.URL, "messenger", "/internal/webhooks/v1/events")
	if err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest(http.MethodPost, endpoint, strings.NewReader("secret"))
	req.Header.Set("Authorization", "Bearer fixture")
	response, err := InternalClient(time.Second).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != 307 || calls != 0 {
		t.Fatal("internal client forwarded private request through redirect")
	}
}
