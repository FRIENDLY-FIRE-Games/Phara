package auth

import (
	"context"
	"crypto/ed25519"
	"crypto/hmac"
	"net/http"
	"time"

	"phara/internal/platform"
)

// One dedicated app-only private control server descriptor. No listener,
// credentials, ordinary public mount, or general worker provider here. Each
// path still verifies its own exact mTLS peer SPKI and purpose-specific key.
type OrdinaryPresencePrivateConfig struct {
	Direct   *OrdinaryDirectPresenceConfig
	Audience *OrdinaryMentionAudienceConfig
	TLS      platform.PrivateMTLSServerConfigReview
	// Private future-only constructor; no ordinary config/startup sets this.
	effective *ownerPresenceProductionReview
}

func (s *Service) PrepareOrdinaryPresencePrivateServer(ctx context.Context, c OrdinaryPresencePrivateConfig) (*http.Server, error) {
	if c.Direct == nil && c.Audience == nil && c.effective == nil {
		return nil, errOrdinaryPresenceStartup
	}
	mux := http.NewServeMux()
	host := ""
	if c.Direct != nil {
		direct, e := s.OrdinaryDirectPresenceHandler(ctx, *c.Direct)
		if e != nil {
			return nil, e
		}
		host = c.Direct.Host
		mux.Handle("POST "+ordinaryDirectPresencePath, direct)
		mux.Handle("POST "+ordinaryDirectReadyPath, direct)
	}
	if c.Audience != nil {
		if host != "" && host != c.Audience.Host {
			return nil, errOrdinaryPresenceStartup
		}
		host = c.Audience.Host
		if c.Direct != nil {
			d, a := c.Direct, c.Audience
			if d.Incarnation != a.Incarnation || d.Verifier.Scope != a.Scope || d.PeerSPKI == a.PeerSPKI || len(a.Signer.Key) != ed25519.PrivateKeySize {
				return nil, errOrdinaryPresenceStartup
			}
			for _, k := range [][]byte{d.Keys.Request, d.Keys.Response} {
				if hmac.Equal(k, a.Request) || hmac.Equal(k, a.Signer.Key.Seed()) || hmac.Equal(k, a.Signer.Key.Public().(ed25519.PublicKey)) {
					return nil, errOrdinaryPresenceStartup
				}
			}
		}
		audience, e := s.OrdinaryMentionAudienceHandler(ctx, *c.Audience)
		if e != nil {
			return nil, e
		}
		mux.Handle("POST "+ordinaryMentionAudiencePath, audience)
	}
	if c.effective != nil {
		// One fixed listener; the effective provider owns its audience path, never
		// mount two competing audience authorities. Existing direct is independent.
		o := c.effective
		if c.Audience != nil || o.service != s || o.config.PrivateHost != "app:8443" || !ownerPresenceProductionConfigValid(o.config) || !o.mentionProviderReady(ctx) {
			return nil, errOrdinaryPresenceStartup
		}
		if c.Direct != nil {
			d := c.Direct
			if d.Host != o.config.PrivateHost || d.Incarnation != o.config.Incarnation || d.Verifier.Scope != o.config.Scope || d.PeerSPKI == o.config.PeerSPKI {
				return nil, errOrdinaryPresenceStartup
			}
			for _, dk := range [][]byte{d.Keys.Request, d.Keys.Response} {
				for _, ek := range [][]byte{o.config.Direct.Request, o.config.Direct.Response, o.config.Worker.Request, o.config.Worker.Response, o.config.QuietForward.Secret, o.config.QuietReceipt.Secret, o.config.RingRequest.Secret, o.config.RingReceipt.Secret, o.config.ReadinessRequest, o.config.AudienceRequest, o.config.PlatformServiceKey, o.config.IdentityWebhookKey, o.config.ReadinessSigner.Seed(), o.config.AudienceSigner.Seed(), o.config.ReadinessSigner.Public().(ed25519.PublicKey), o.config.AudienceSigner.Public().(ed25519.PublicKey)} {
					if hmac.Equal(dk, ek) {
						return nil, errOrdinaryPresenceStartup
					}
				}
			}
		}
		host = o.config.PrivateHost
		handler := o.mentionPrivateProviderReview()
		for _, path := range []string{ownerEffectiveRingPath, ownerMentionReadinessPath, ownerMentionAudiencePath, ownerMentionPermitPath, ownerMentionSocketPath, ownerMentionAppPath} {
			mux.Handle("POST "+path, handler)
		}
	}
	// Future Compose private network uses fixed app:8443 with zero host ports;
	// no caller-supplied bind address, arbitrary path or shared public listener.
	if host != "app:8443" {
		return nil, errOrdinaryPresenceStartup
	}
	tls, e := platform.NewPrivateMTLSServerReview(c.TLS, "app")
	if e != nil {
		return nil, e
	}
	return &http.Server{Addr: ":8443", Handler: mux, TLSConfig: tls, ReadHeaderTimeout: 2 * time.Second, ReadTimeout: 2 * time.Second, WriteTimeout: 3 * time.Second, IdleTimeout: 15 * time.Second, MaxHeaderBytes: 16 << 10}, nil
}
