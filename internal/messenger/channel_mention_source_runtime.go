package messenger

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"time"

	"phara/internal/platform"
	"phara/internal/quietdelivery"
)

const ordinaryMentionInboxCapability = "channel-mention-inbox-v1"

type OrdinaryMentionSourceConfig struct {
	Incarnation     string
	AudienceRequest []byte
	AudienceKeys    map[string]ed25519.PublicKey
	TLS             platform.PrivateMTLSConfigReview
}

// Only ordinary authenticated send -> durable M010 intent; independent of
// epoch enrollment, optional delivery policy, sender/receiver broker or ACK.
func (s *Server) PrepareOrdinaryMentionSource(parent context.Context, flag string, c OrdinaryMentionSourceConfig) (func(), error) {
	off := func() {}
	if flag == "" || flag == "0" {
		return off, nil
	}
	if flag != "1" || s == nil || s.Store.DB == nil || s.Identity == nil || s.PublicOrigin == "" || s.mentionRuntime != nil || s.mentionSource != nil || s.ordinaryDirectPresence == nil || !s.ordinaryDirectPresence.members || s.ordinaryDirectPresence.scope != s.Store.Scope || s.ordinaryDirectPresence.incarnation != c.Incarnation || !platform.ValidID(c.Incarnation) || s.Tickets.Scope != s.Store.Scope || s.Tickets.Audience != "messenger" || len(s.Tickets.Keys) < 1 || len(s.Tickets.Keys) > 2 || len(c.AudienceKeys) != 1 {
		return nil, errMentionReviewUnavailable
	}
	roles := [][]byte{c.AudienceRequest, s.ordinaryDirectPresence.keys.Request, s.ordinaryDirectPresence.keys.Response}
	tickets := platform.Verifier{Scope: s.Tickets.Scope, Audience: "messenger", Keys: map[string]ed25519.PublicKey{}, KeyNotAfter: map[string]time.Time{}}
	for id, k := range s.Tickets.Keys {
		if !platform.ValidKeyID(id) {
			return nil, errMentionReviewUnavailable
		}
		roles = append(roles, k)
		tickets.Keys[id] = bytes.Clone(k)
	}
	for id, t := range s.Tickets.KeyNotAfter {
		if _, ok := tickets.Keys[id]; !ok || t.IsZero() {
			return nil, errMentionReviewUnavailable
		}
		tickets.KeyNotAfter[id] = t
	}
	aud := map[string]ed25519.PublicKey{}
	for id, k := range c.AudienceKeys {
		if !platform.ValidKeyID(id) {
			return nil, errMentionReviewUnavailable
		}
		roles = append(roles, k)
		aud[id] = bytes.Clone(k)
	}
	for i, k := range roles {
		if len(k) != 32 || bytes.Equal(k, make([]byte, 32)) {
			return nil, errMentionReviewUnavailable
		}
		for _, other := range roles[:i] {
			if bytes.Equal(k, other) {
				return nil, errMentionReviewUnavailable
			}
		}
	}
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	if e := s.Store.Ready(ctx); e != nil {
		return nil, e
	}
	client, e := quietdelivery.NewMentionAudienceSourceClient(c.TLS)
	if e != nil {
		return nil, e
	}
	request := bytes.Clone(c.AudienceRequest)
	g := &mentionReviewSendComposition{incarnation: c.Incarnation, inboxOnly: true, audienceKeys: aud, audience: func(ctx context.Context, ticket string, binding mentionReviewAudienceBinding) (mentionReviewSignedOwner, error) {
		return client.Fetch(ctx, request, tickets, ticket, binding)
	}}
	if !g.valid() {
		client.Close()
		clear(request)
		return nil, errMentionReviewUnavailable
	}
	s.mentionSource = g
	return func() { client.Close(); clear(request) }, nil
}
func (s Server) ordinaryMentionSourceAvailable(parent context.Context, account int64) bool {
	if account <= 0 || s.mentionSource == nil || !s.mentionSource.valid() || s.Store.DB == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	return s.Store.Ready(ctx) == nil && ctx.Err() == nil
}
func (s Server) ordinaryMentionSendFor(ctx context.Context, account int64) *mentionReviewSendComposition {
	if s.ordinaryMentionSourceAvailable(ctx, account) {
		return s.mentionSource
	}
	if s.mentionRuntime != nil && len(s.ordinaryMentionCapabilities(ctx, account)) > 0 {
		return s.mentionRuntime.send
	}
	return nil
}
