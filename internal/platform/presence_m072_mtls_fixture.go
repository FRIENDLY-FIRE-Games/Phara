//go:build phara_presence_m072_fixture

package platform

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"testing"
	"time"
)

// Synthetic in-memory CA/client/server. Actual production TLS constructors
// consume this material; no trust store, files or external CA/network.
func NewPresenceM072MTLSMaterials(t *testing.T) (PrivateMTLSServerConfigReview, PrivateMTLSConfigReview, [32]byte) {
	t.Helper()
	if os.Getenv("PHARA_LOCAL_SYNTHETIC") != "1" || os.Getenv("PHARA_PRESENCE_M072_FIXTURE") != "1" {
		t.Fatal("not disposable fixture")
	}
	now := time.Now()
	pub, priv, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	rootT := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Disposable M072 presence CA"}, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature}
	der, e := x509.CreateCertificate(rand.Reader, rootT, rootT, pub, priv)
	if e != nil {
		t.Fatal(e)
	}
	root, e := x509.ParseCertificate(der)
	if e != nil {
		t.Fatal(e)
	}
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	leaf := func(n int64, usage x509.ExtKeyUsage) ([]byte, []byte, [32]byte) {
		t.Helper()
		p, k, e := ed25519.GenerateKey(rand.Reader)
		if e != nil {
			t.Fatal(e)
		}
		v := &x509.Certificate{SerialNumber: big.NewInt(n), Subject: pkix.Name{CommonName: "Disposable M072 presence leaf"}, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour), BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{usage}}
		if usage == x509.ExtKeyUsageServerAuth {
			v.DNSNames = []string{"app"}
		}
		der, e := x509.CreateCertificate(rand.Reader, v, root, p, priv)
		if e != nil {
			t.Fatal(e)
		}
		crt, e := x509.ParseCertificate(der)
		if e != nil {
			t.Fatal(e)
		}
		key, e := x509.MarshalPKCS8PrivateKey(k)
		if e != nil {
			t.Fatal(e)
		}
		return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key}), sha256.Sum256(crt.RawSubjectPublicKeyInfo)
	}
	serverCert, serverKey, serverPin := leaf(2, x509.ExtKeyUsageServerAuth)
	clientCert, clientKey, clientPin := leaf(3, x509.ExtKeyUsageClientAuth)
	return PrivateMTLSServerConfigReview{ClientRootsPEM: ca, ServerCertPEM: serverCert, ServerKeyPEM: serverKey}, PrivateMTLSConfigReview{OwnerRootPEM: ca, ClientCertPEM: clientCert, ClientKeyPEM: clientKey, OwnerSPKI: serverPin}, clientPin
}
