package platform

// Review-only private mTLS client. No file paths, environment loading, trust
// installation, credentials or runtime registration. Callers must supply the
// exact independently reviewed private service material through the future
// protected deployment boundary. Standard verification is never disabled.
import (
	"bytes"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"net/http"
"context"
"net"
"net/netip"
	"time"
)

var errPrivateMTLSReview = errors.New("private mTLS review unavailable")

type PrivateMTLSConfigReview struct {
	OwnerRootPEM, ClientCertPEM, ClientKeyPEM []byte
	OwnerSPKI                                 [32]byte
    QuietPeerIP string // optional only for fixed ordinary quiet runtime endpoints; legacy fixtures omit it
}

func parseMentionReviewCertificates(raw []byte, limit int) ([]*x509.Certificate, bool) {
	if len(raw) == 0 || len(raw) > 65536 {
		return nil, false
	}
	var certs []*x509.Certificate
	rest := bytes.TrimSpace(raw)
	for len(rest) > 0 {
		if !bytes.HasPrefix(rest, []byte("-----BEGIN CERTIFICATE-----")) || len(certs) >= limit {
			return nil, false
		}
		block, next := pem.Decode(rest)
		if block == nil || block.Type != "CERTIFICATE" || len(block.Headers) != 0 {
			return nil, false
		}
		cert, e := x509.ParseCertificate(block.Bytes)
		if e != nil {
			return nil, false
		}
		certs = append(certs, cert)
		rest = bytes.TrimSpace(next)
	}
	return certs, len(certs) > 0
}
func mentionCertCurrent(c *x509.Certificate, now time.Time) bool {
	return c != nil && !now.Before(c.NotBefore) && now.Before(c.NotAfter)
}

// PrivateMTLSClientIdentityReview returns only the configured leaf SPKI hash
// for cross-purpose credential separation. The actual client constructor
// independently validates chain/key/usage and normal hostname trust.
func PrivateMTLSClientIdentityReview(c PrivateMTLSConfigReview) ([32]byte, error) {
	chain, ok := parseMentionReviewCertificates(c.ClientCertPEM, 4)
	if !ok || len(chain) == 0 || !mentionCertCurrent(chain[0], time.Now()) {
		return [32]byte{}, errPrivateMTLSReview
	}
	return sha256.Sum256(chain[0].RawSubjectPublicKeyInfo), nil
}
func NewPrivateMTLSClientReview(c PrivateMTLSConfigReview, service string, timeout time.Duration) (*http.Client, error) {
	if service != "app" && service != "messenger" || timeout <= 0 || timeout > 2*time.Second {
		return nil, errPrivateMTLSReview
	}
	var zero [32]byte
	if c.OwnerSPKI == zero || len(c.ClientKeyPEM) == 0 || len(c.ClientKeyPEM) > 16384 {
		return nil, errPrivateMTLSReview
	}
	now := time.Now()
	roots, ok := parseMentionReviewCertificates(c.OwnerRootPEM, 4)
	if !ok {
		return nil, errPrivateMTLSReview
	}
	pool := x509.NewCertPool()
	for _, r := range roots {
		if !mentionCertCurrent(r, now) || !r.IsCA || !r.BasicConstraintsValid || r.KeyUsage&x509.KeyUsageCertSign == 0 || r.CheckSignatureFrom(r) != nil {
			return nil, errPrivateMTLSReview
		}
		pool.AddCert(r)
	}
	chain, ok := parseMentionReviewCertificates(c.ClientCertPEM, 4)
	if !ok {
		return nil, errPrivateMTLSReview
	}
	leaf := chain[0]
	if !mentionCertCurrent(leaf, now) || leaf.IsCA || leaf.KeyUsage&x509.KeyUsageDigitalSignature == 0 || sha256.Sum256(leaf.RawSubjectPublicKeyInfo) == c.OwnerSPKI {
		return nil, errPrivateMTLSReview
	}
	// Dedicated client key must have explicit client-auth usage; an any/server
	// certificate is not a substitute. Keep certificate and app signing apart.
	if len(leaf.ExtKeyUsage) != 1 || leaf.ExtKeyUsage[0] != x509.ExtKeyUsageClientAuth || len(leaf.UnknownExtKeyUsage) != 0 {
		return nil, errPrivateMTLSReview
	}
	for i := 1; i < len(chain); i++ {
		if !mentionCertCurrent(chain[i], now) || !chain[i].IsCA || !chain[i].BasicConstraintsValid || chain[i-1].CheckSignatureFrom(chain[i]) != nil {
			return nil, errPrivateMTLSReview
		}
	}
	trimmed := bytes.TrimSpace(c.ClientKeyPEM)
	if !bytes.HasPrefix(trimmed, []byte("-----BEGIN PRIVATE KEY-----")) {
		return nil, errPrivateMTLSReview
	}
	block, rest := pem.Decode(trimmed)
	if block == nil || block.Type != "PRIVATE KEY" || len(block.Headers) != 0 || len(bytes.TrimSpace(rest)) != 0 {
		return nil, errPrivateMTLSReview
	}
	pair, e := tls.X509KeyPair(c.ClientCertPEM, c.ClientKeyPEM)
	if e != nil {
		return nil, errPrivateMTLSReview
	}
	pin := c.OwnerSPKI
	client := InternalClient(timeout)
	transport, ok := client.Transport.(*http.Transport)
	if !ok {
		return nil, errPrivateMTLSReview
	}
	if c.QuietPeerIP != "" {
        ip, e := netip.ParseAddr(c.QuietPeerIP)
        if e != nil || !ip.Is4() || !ip.IsPrivate() || ip.String() != c.QuietPeerIP { return nil, errPrivateMTLSReview }
        port := "8445"
        if service == "messenger" { port = "8444" }
        expected := net.JoinHostPort(service, port)
        pinned := net.JoinHostPort(ip.String(), port)
        dialer := &net.Dialer{Timeout: timeout}
        transport.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
            if network != "tcp" || addr != expected { return nil, errPrivateMTLSReview }
            return dialer.DialContext(ctx, "tcp4", pinned)
        }
    }
    transport.TLSHandshakeTimeout = timeout
	transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS13, MaxVersion: tls.VersionTLS13, ServerName: service, RootCAs: pool, Certificates: []tls.Certificate{pair}, VerifyConnection: func(cs tls.ConnectionState) error {
		if cs.Version != tls.VersionTLS13 || len(cs.VerifiedChains) == 0 || len(cs.PeerCertificates) == 0 || cs.PeerCertificates[0] == nil {
			return errPrivateMTLSReview
		}
		peer := cs.PeerCertificates[0]
		if peer.VerifyHostname(service) != nil || sha256.Sum256(peer.RawSubjectPublicKeyInfo) != pin {
			return errPrivateMTLSReview
		}
		for _, chain := range cs.VerifiedChains {
			if len(chain) > 0 && chain[0] != nil && chain[0].Equal(peer) {
				return nil
			}
		}
		return errPrivateMTLSReview
	}}
	return client, nil
}
