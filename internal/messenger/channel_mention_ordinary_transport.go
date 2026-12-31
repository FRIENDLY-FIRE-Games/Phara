package messenger

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/hmac"
	"encoding/base64"
	"io"
	"net/http"
	"net/url"
	"time"

	"phara/internal/platform"
	"phara/internal/presence"
)

const ordinaryMentionAudiencePath = "/internal/presence-review/v1/audience"

// Exact fixed private peer and independently signed complete audience. This
// constructor does not start a worker, register a feature, or authorize alerts.
func newOrdinaryMentionAudienceComposition(origin, scope, inc string, tls platform.PrivateMTLSConfigReview, request []byte, verifier platform.Verifier, proofKeys map[string]ed25519.PublicKey) (*mentionReviewSendComposition, error) {
	zero := make([]byte, 32)
	if !platform.ValidID(scope) || !platform.ValidID(inc) || verifier.Scope != scope || verifier.Audience != "messenger" || len(verifier.Keys) == 0 || len(verifier.Keys) > 8 || len(request) != 32 || hmac.Equal(request, zero) || len(proofKeys) == 0 || len(proofKeys) > 8 {
		return nil, errMentionReviewUnavailable
	}
	request = append([]byte(nil), request...)
	current := verifier
	current.Keys = map[string]ed25519.PublicKey{}
	current.KeyNotAfter = map[string]time.Time{}
	for id, k := range verifier.Keys {
		if !platform.ValidKeyID(id) || len(k) != 32 || hmac.Equal(k, zero) || hmac.Equal(k, request) {
			return nil, errMentionReviewUnavailable
		}
		current.Keys[id] = append([]byte(nil), k...)
	}
	for id, t := range verifier.KeyNotAfter {
		current.KeyNotAfter[id] = t
	}
	keys := map[string]ed25519.PublicKey{}
	for id, k := range proofKeys {
		if !platform.ValidKeyID(id) || len(k) != 32 || hmac.Equal(k, zero) || hmac.Equal(k, request) {
			return nil, errMentionReviewUnavailable
		}
		for _, other := range current.Keys {
			if hmac.Equal(k, other) {
				return nil, errMentionReviewUnavailable
			}
		}
		for _, prior := range keys {
			if hmac.Equal(k, prior) {
				return nil, errMentionReviewUnavailable
			}
		}
		keys[id] = append([]byte(nil), k...)
	}
	endpoint, e := platform.InternalEndpoint(origin, "app", "/readyz")
	if e != nil {
		return nil, errMentionReviewUnavailable
	}
	parsed, e := url.Parse(endpoint)
	if e != nil || parsed.Hostname() != "app" || parsed.Scheme != "https" {
		return nil, errMentionReviewUnavailable
	}
	parsed.Path = ordinaryMentionAudiencePath
	client, e := platform.NewPrivateMTLSClientReview(tls, "app", presence.ChannelMentionAudienceTTL)
	if e != nil {
		return nil, e
	}
	comp := &mentionReviewSendComposition{incarnation: inc, audienceKeys: keys, audience: func(ctx context.Context, ticket string, b mentionReviewAudienceBinding) (mentionReviewSignedOwner, error) {
		if b.Scope != scope || b.Incarnation != inc {
			return mentionReviewSignedOwner{}, errMentionReviewUnavailable
		}
		cap, e := current.Verify(ticket, time.Now())
		if e != nil {
			return mentionReviewSignedOwner{}, errMentionReviewUnavailable
		}
		_, raw, mac, e := presence.SignChannelMentionAudienceRequest(request, time.Now(), cap, ticket, b)
		if e != nil {
			return mentionReviewSignedOwner{}, e
		}
		r, e := http.NewRequestWithContext(ctx, "POST", parsed.String(), bytes.NewReader(raw))
		if e != nil {
			return mentionReviewSignedOwner{}, e
		}
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Cache-Control", "no-store")
		r.Header.Set("X-Phara-Capability", ticket)
		r.Header.Set("X-Phara-Audience-MAC", base64.RawURLEncoding.EncodeToString(mac))
		res, e := client.Do(r)
		if e != nil {
			return mentionReviewSignedOwner{}, errMentionReviewUnavailable
		}
		defer res.Body.Close()
		if res.StatusCode != 200 || res.Header.Get("Cache-Control") != "no-store" || res.Header.Get("Content-Type") != "application/json" || res.Header.Get("Content-Encoding") != "" {
			return mentionReviewSignedOwner{}, errMentionReviewUnavailable
		}
		values := res.Header.Values("X-Phara-Audience-Signature")
		if len(values) != 1 {
			return mentionReviewSignedOwner{}, errMentionReviewUnavailable
		}
		sig, e := base64.RawURLEncoding.Strict().DecodeString(values[0])
		if e != nil || len(sig) != ed25519.SignatureSize || base64.RawURLEncoding.EncodeToString(sig) != values[0] {
			return mentionReviewSignedOwner{}, errMentionReviewUnavailable
		}
		body, e := io.ReadAll(io.LimitReader(res.Body, presence.ChannelMentionAudienceMaxBytes+1))
		if e != nil || len(body) == 0 || len(body) > presence.ChannelMentionAudienceMaxBytes {
			return mentionReviewSignedOwner{}, errMentionReviewUnavailable
		}
		proof := mentionReviewSignedOwner{Body: body, Signature: sig}
		if _, e = verifyMentionReviewOwner(b, proof, keys, time.Now(), b.Kinds&mentionReviewHere != 0); e != nil {
			return mentionReviewSignedOwner{}, e
		}
		return proof, nil
	}}
	return comp, nil
}
