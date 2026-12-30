package platform

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"time"
)

// Explicit protected deployment material only. No path, network or system
// trust mutation. The actual private owner server uses normal verification.
type PrivateMTLSServerConfigReview struct {
	ClientRootsPEM, ServerCertPEM, ServerKeyPEM []byte
}

func NewPrivateMTLSServerReview(c PrivateMTLSServerConfigReview, service string) (*tls.Config, error) {
	if service != "app" && service != "messenger" {
		return nil, errPrivateMTLSReview
	}
	now := time.Now()
	roots, ok := parseMentionReviewCertificates(c.ClientRootsPEM, 4)
	if !ok {
		return nil, errPrivateMTLSReview
	}
	pool := x509.NewCertPool()
	for _, root := range roots {
		if !mentionCertCurrent(root, now) || !root.IsCA || !root.BasicConstraintsValid || root.KeyUsage&x509.KeyUsageCertSign == 0 || root.CheckSignatureFrom(root) != nil {
			return nil, errPrivateMTLSReview
		}
		pool.AddCert(root)
	}
	chain, ok := parseMentionReviewCertificates(c.ServerCertPEM, 4)
	if !ok || len(chain) == 0 {
		return nil, errPrivateMTLSReview
	}
	leaf := chain[0]
	if !mentionCertCurrent(leaf, now) || leaf.IsCA || leaf.KeyUsage&x509.KeyUsageDigitalSignature == 0 || leaf.VerifyHostname(service) != nil || len(leaf.ExtKeyUsage) != 1 || leaf.ExtKeyUsage[0] != x509.ExtKeyUsageServerAuth || len(leaf.UnknownExtKeyUsage) != 0 {
		return nil, errPrivateMTLSReview
	}
	for i := 1; i < len(chain); i++ {
		if !mentionCertCurrent(chain[i], now) || !chain[i].IsCA || !chain[i].BasicConstraintsValid || chain[i-1].CheckSignatureFrom(chain[i]) != nil {
			return nil, errPrivateMTLSReview
		}
	}
	trimmed := bytes.TrimSpace(c.ServerKeyPEM)
	if len(trimmed) == 0 || len(trimmed) > 16384 {
		return nil, errPrivateMTLSReview
	}
	block, rest := pem.Decode(trimmed)
	if block == nil || block.Type != "PRIVATE KEY" || len(block.Headers) != 0 || len(bytes.TrimSpace(rest)) != 0 {
		return nil, errPrivateMTLSReview
	}
	cert, e := tls.X509KeyPair(c.ServerCertPEM, c.ServerKeyPEM)
	if e != nil {
		return nil, errPrivateMTLSReview
	}
	return &tls.Config{MinVersion: tls.VersionTLS13, MaxVersion: tls.VersionTLS13, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: pool, Certificates: []tls.Certificate{cert}, SessionTicketsDisabled: true, NextProtos: []string{"http/1.1"}}, nil
}
