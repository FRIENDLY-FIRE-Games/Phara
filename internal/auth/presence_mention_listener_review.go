package auth

// Review-only bounded server construction. Does not listen, register a public
// route, load a key/certificate or alter system TLS trust. A future caller must
// separately be authorized and supply protected real certificates and CA.
import (
	"crypto/tls"
	"net/http"
	"time"
)

func ownerMentionPrivateListenerLimitsReview(handler http.Handler) *http.Server {
	return &http.Server{Handler: handler, ReadHeaderTimeout: 2 * time.Second, ReadTimeout: 2 * time.Second, WriteTimeout: 3 * time.Second, IdleTimeout: 15 * time.Second, MaxHeaderBytes: 16 << 10}
}
func (o *ownerPresenceProductionReview) privateMentionServerReview(tlsConfig *tls.Config) (*http.Server, error) {
	// No listener can be prepared before explicit reviewed lifecycle pins. The
	// real certificate/CA deployment and actual provider readiness remain absent.
	if o == nil || o.service == nil || o.service.effectiveFenceReview == nil || !reviewedPresenceOwnerLifecycle || reviewedPresenceOwnerSchema <= 71 || reviewedPresenceOwnerManifest == "" || o.config.SchemaVersion != reviewedPresenceOwnerSchema || o.config.Manifest != reviewedPresenceOwnerManifest || !ownerPresenceProductionConfigValid(o.config) || tlsConfig == nil || tlsConfig.ClientCAs == nil || len(tlsConfig.Certificates) != 1 || len(tlsConfig.Certificates[0].Certificate) == 0 || tlsConfig.Certificates[0].PrivateKey == nil || tlsConfig.NameToCertificate != nil || tlsConfig.GetCertificate != nil || tlsConfig.GetConfigForClient != nil || tlsConfig.VerifyPeerCertificate != nil || tlsConfig.VerifyConnection != nil || tlsConfig.InsecureSkipVerify {
		return nil, errPresenceOwnerProductionReview
	}
	// Clone roots and exact one credential input; force standard verifying
	// client auth and TLS1.3. Handler independently verifies exact leaf SPKI.
	cfg := tlsConfig.Clone()
	cfg.ClientCAs = tlsConfig.ClientCAs.Clone()
	cfg.MinVersion = tls.VersionTLS13
	cfg.MaxVersion = tls.VersionTLS13
	cfg.ClientAuth = tls.RequireAndVerifyClientCert
	cfg.SessionTicketsDisabled = true
	cfg.NextProtos = []string{"http/1.1"}
	cfg.Certificates = append([]tls.Certificate(nil), tlsConfig.Certificates...)
	for i := range cfg.Certificates {
		cert := &cfg.Certificates[i]
		cert.Certificate = append([][]byte(nil), cert.Certificate...)
		for n := range cert.Certificate {
			cert.Certificate[n] = append([]byte(nil), cert.Certificate[n]...)
		}
		cert.OCSPStaple = append([]byte(nil), cert.OCSPStaple...)
		cert.SignedCertificateTimestamps = append([][]byte(nil), cert.SignedCertificateTimestamps...)
		for n := range cert.SignedCertificateTimestamps {
			cert.SignedCertificateTimestamps[n] = append([]byte(nil), cert.SignedCertificateTimestamps[n]...)
		}
	}
	srv := ownerMentionPrivateListenerLimitsReview(o.mentionPrivateProviderReview())
	srv.TLSConfig = cfg
	return srv, nil
}
