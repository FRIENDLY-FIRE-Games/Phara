package auth

// Review-only finite private owner route factory. No ordinary mux/listener,
// credential/config provisioning or positive seven-purpose readiness. Existing
// tagged PG proves the underlying owner transactions; this adapter binds actual
// authenticated protocol traffic to those methods once separately approved.
import (
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"encoding/base64"
	"io"
	"net/http"
	"phara/internal/platform"
	"phara/internal/presence"
	"time"
)

const (
	ownerMentionReadinessPath       = "/internal/presence-review/v1/readiness"
	ownerMentionAudiencePath        = "/internal/presence-review/v1/audience"
	ownerMentionPermitPath          = "/internal/presence-review/v1/notification-permit"
	ownerMentionSocketPath          = "/internal/presence-review/v1/socket-current"
	ownerMentionAppPath             = "/internal/presence-review/v1/app-current"
	ownerMentionProviderConcurrency = 8
)

type ownerMentionEnvelope struct {
	body, mac      []byte
	ticket, handle string
}

func readOwnerMentionEnvelope(o *ownerPresenceProductionReview, r *http.Request, path, macHeader string, bodyLimit int, wantTicket bool) (ownerMentionEnvelope, bool) {
	var out ownerMentionEnvelope
	if o == nil || !ownerPresenceProductionConfigValid(o.config) || r == nil || r.URL == nil || r.TLS == nil || r.TLS.Version != tls.VersionTLS13 || !ownerPresencePrivatePeer(r, o.config.PeerSPKI) || r.Host != o.config.PrivateHost || r.Method != http.MethodPost || r.URL.Path != path || r.URL.RawPath != "" || r.URL.RawQuery != "" || r.URL.ForceQuery || r.URL.Fragment != "" || r.Body == nil || r.ContentLength <= 0 || r.ContentLength > int64(bodyLimit) || len(r.TransferEncoding) != 0 {
		return out, false
	}
	ct := r.Header.Values("Content-Type")
	if len(ct) != 1 || ct[0] != "application/json" {
		return out, false
	}
	// This is private service-to-service traffic, not a browser or forwarded
	// credential. Audience and the current socket/app purposes carry one signed platform ticket.
	for _, name := range []string{"Origin", "Cookie", "Authorization", "Content-Encoding", "X-Phara-Account", "X-Forwarded-Client-Cert", "X-Client-Cert"} {
		if len(r.Header.Values(name)) != 0 {
			return out, false
		}
	}
	tickets := r.Header.Values("X-Phara-Capability")
	if wantTicket {
		if len(tickets) != 1 || len(tickets[0]) == 0 || len(tickets[0]) > 2048 {
			return out, false
		}
		out.ticket = tickets[0]
	} else if len(tickets) != 0 {
		return out, false
	}
	handles := r.Header.Values("X-Phara-Presence-Handle")
	if path == ownerMentionSocketPath {
		if len(handles) != 1 || !validToken(handles[0]) {
			return out, false
		}
		out.handle = handles[0]
	} else if len(handles) != 0 {
		return out, false
	}
	for _, other := range []string{"X-Phara-Review-Readiness-MAC", "X-Phara-Audience-MAC", "X-Phara-Notification-Worker-MAC", "X-Phara-Projection-MAC", "X-Phara-Socket-Current-MAC", "X-Phara-App-Current-MAC"} {
		if other != macHeader && len(r.Header.Values(other)) != 0 {
			return out, false
		}
	}
	macs := r.Header.Values(macHeader)
	if len(macs) != 1 || len(macs[0]) != 43 {
		return out, false
	}
	var e error
	out.mac, e = base64.RawURLEncoding.Strict().DecodeString(macs[0])
	if e != nil || len(out.mac) != 32 || base64.RawURLEncoding.EncodeToString(out.mac) != macs[0] {
		return ownerMentionEnvelope{}, false
	}
	out.body, e = io.ReadAll(io.LimitReader(r.Body, int64(bodyLimit)+1))
	if e != nil || len(out.body) == 0 || int64(len(out.body)) != r.ContentLength || len(out.body) > bodyLimit {
		return ownerMentionEnvelope{}, false
	}
	return out, true
}

// Future independently approved numbered manifest plus real effective owner
// binding is required even for nonpublic data routes. No caller-supplied
// ready boolean and no synthetic digest override. The actual seven-purpose
// startup composition still has no positive path; readiness always 503.
func (o *ownerPresenceProductionReview) mentionProviderReady(ctx context.Context) bool {
	if o == nil || !reviewedPresenceOwnerLifecycle || reviewedPresenceOwnerSchema <= 71 || reviewedPresenceOwnerManifest == "" || o.config.SchemaVersion != reviewedPresenceOwnerSchema || o.config.Manifest != reviewedPresenceOwnerManifest || o.service == nil || o.service.effectiveFenceReview == nil {
		return false
	}
	bound := o.service.effectiveFenceReview
	return bound.scope == o.config.Scope && bound.incarnation == o.config.Incarnation && o.ready(ctx) == nil
}

func (o *ownerPresenceProductionReview) mentionPrivateProviderReview() http.Handler {
	slots := make(chan struct{}, ownerMentionProviderConcurrency)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if o == nil || r == nil || r.URL == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		// Bounded concurrent private work. Future dedicated TLS listener must also
		// have finite read-header/body/write deadlines and header size limits.
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		notFound := func() { http.NotFound(w, r) }
		respond := func(header string, body, mac []byte) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set(header, base64.RawURLEncoding.EncodeToString(mac))
			_, _ = w.Write(body)
		}
		switch r.URL.Path {
		case ownerEffectiveRingPath:
			o.effectiveRingPermitHandler(ctx, w, r)
		case ownerMentionReadinessPath:
			x, ok := readOwnerMentionEnvelope(o, r, ownerMentionReadinessPath, "X-Phara-Review-Readiness-MAC", 4096, false)
			if !ok {
				notFound()
				return
			}
			q, e := presence.VerifyMentionRuntimeReadinessRequest(o.config.ReadinessRequest, time.Now(), x.body, x.mac)
			if e != nil || q.Scope != o.config.Scope || q.Incarnation != o.config.Incarnation || q.OwnerSchema != o.config.SchemaVersion || q.OwnerManifest != o.config.Manifest {
				notFound()
				return
			}
			// Authenticated exact challenge but current actual RuntimeLease, durable
			// worker/receiver, SocketNegotiation and AppAcceptance ordinary composition
			// is still absent. Never sign a placeholder or infer from self capability.
			w.WriteHeader(http.StatusServiceUnavailable)
		case ownerMentionAudiencePath:
			x, ok := readOwnerMentionEnvelope(o, r, ownerMentionAudiencePath, "X-Phara-Audience-MAC", presence.ChannelMentionAudienceMaxBytes, true)
			if !ok {
				notFound()
				return
			}
			now := time.Now()
			q, e := presence.VerifyChannelMentionAudienceRequest(o.config.AudienceRequest, now, x.ticket, x.body, x.mac)
			if e != nil || q.Binding.Scope != o.config.Scope || q.Binding.Incarnation != o.config.Incarnation {
				notFound()
				return
			}
			cap, e := o.config.Verifier.Verify(x.ticket, now)
			if e != nil || !q.Matches(cap) {
				notFound()
				return
			}
			if !o.mentionProviderReady(ctx) {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			// Actual current DB rechecks sender/role/session and entries against the
			// authenticated exact Messenger-owned prospective membership snapshot;
			// never a global presence endpoint or client-supplied recipient list.
			proof, e := o.service.channelMentionAudienceReview(ctx, o.config.AudienceRequest, platform.Signer{KeyID: o.config.AudienceKeyID, Key: o.config.AudienceSigner}, o.config.Verifier, x.ticket, x.body, x.mac)
			if e != nil || len(proof.Body) == 0 || len(proof.Body) > presence.ChannelMentionAudienceMaxBytes || len(proof.Signature) != ed25519.SignatureSize {
				notFound()
				return
			}
			respond("X-Phara-Audience-Signature", proof.Body, proof.Signature)
		case ownerMentionPermitPath:
			x, ok := readOwnerMentionEnvelope(o, r, ownerMentionPermitPath, "X-Phara-Notification-Worker-MAC", 4096, false)
			if !ok {
				notFound()
				return
			}
			q, e := presence.VerifyNotificationWorkerRequest(o.config.Worker, time.Now(), x.body, x.mac)
			if e != nil || q.Intent.Scope != o.config.Scope || q.Intent.Incarnation != o.config.Incarnation || q.Intent.Surface != "in-app" {
				notFound()
				return
			}
			if !o.mentionProviderReady(ctx) {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			// The trusted pinned Messenger worker attests its current ACL/membership
			// interval and optional preference; owner independently locks current
			// human recipient, persisted policy/DND/quiet/effective tuple and one-use
			// reserve/consume. This never grants an app acceptance or native delivery.
			body, mac, e := o.service.notificationOwnerReview(ctx, o.config.Worker, x.body, x.mac)
			if e != nil || len(body) == 0 || len(body) > 4096 || len(mac) != 32 {
				notFound()
				return
			}
			receipt, e := presence.VerifyNotificationWorkerReceipt(o.config.Worker, time.Now(), q, x.body, body, mac)
			if e != nil || receipt.Permit.Revision.EffectiveGlobal <= 0 || receipt.Permit.Revision.EffectiveRecipient <= 0 {
				notFound()
				return
			}
			respond("X-Phara-Notification-Owner-MAC", body, mac)
		case ownerMentionSocketPath:
			x, ok := readOwnerMentionEnvelope(o, r, ownerMentionSocketPath, "X-Phara-Socket-Current-MAC", 8192, true)
			if !ok {
				notFound()
				return
			}
			now := time.Now()
			q, e := presence.VerifyMentionCurrentSocketRequest(o.config.Worker, now, x.ticket, x.handle, x.body, x.mac)
			if e != nil || q.Intent.Scope != o.config.Scope || q.Intent.Incarnation != o.config.Incarnation {
				notFound()
				return
			}
			cap, e := o.config.Verifier.Verify(x.ticket, now)
			if e != nil || !q.Matches(cap) {
				notFound()
				return
			}
			if !o.mentionProviderReady(ctx) {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			body, mac, e := o.negotiateCurrentMentionSocketReview(ctx, x.ticket, x.handle, x.body, x.mac)
			if e != nil || len(body) == 0 || len(body) > 8192 || len(mac) != 32 {
				notFound()
				return
			}
			if _, e = presence.VerifyMentionCurrentSocketProof(o.config.Worker, time.Now(), q, x.body, body, mac); e != nil {
				notFound()
				return
			}
			respond("X-Phara-Socket-Owner-MAC", body, mac)
		case ownerMentionAppPath:
			x, ok := readOwnerMentionEnvelope(o, r, ownerMentionAppPath, "X-Phara-App-Current-MAC", 8192, true)
			if !ok {
				notFound()
				return
			}
			now := time.Now()
			q, _, e := presence.VerifyMentionCurrentAppRequest(o.config.Worker, now, x.ticket, x.body, x.mac)
			if e != nil || q.Binding.Socket.Intent.Scope != o.config.Scope || q.Binding.Socket.Intent.Incarnation != o.config.Incarnation {
				notFound()
				return
			}
			cap, e := o.config.Verifier.Verify(x.ticket, now)
			if e != nil || !q.Binding.Socket.Matches(cap) {
				notFound()
				return
			}
			if !o.mentionProviderReady(ctx) {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			body, mac, e := o.currentMentionAppReview(ctx, x.ticket, x.body, x.mac)
			if e != nil || len(body) == 0 || len(body) > 4096 || len(mac) != 32 {
				notFound()
				return
			}
			if _, e = presence.VerifyMentionCurrentAppReceipt(o.config.Worker, time.Now(), x.ticket, q, x.body, body, mac); e != nil {
				notFound()
				return
			}
			respond("X-Phara-App-Owner-MAC", body, mac)
		default:
			notFound()
		}
	})
}
