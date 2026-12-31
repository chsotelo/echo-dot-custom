package alexa

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"math/big"
	"net/http"
	"testing"
	"time"
)

func TestValidCertURL(t *testing.T) {
	// Cases from Amazon's documentation.
	good := []string{
		"https://s3.amazonaws.com/echo.api/echo-api-cert.pem",
		"https://s3.amazonaws.com:443/echo.api/echo-api-cert.pem",
		"https://s3.amazonaws.com/echo.api/../echo.api/echo-api-cert.pem",
		"HTTPS://S3.AMAZONAWS.COM/echo.api/echo-api-cert.pem",
	}
	bad := []string{
		"http://s3.amazonaws.com/echo.api/echo-api-cert.pem",
		"https://notamazon.com/echo.api/echo-api-cert.pem",
		"https://s3.amazonaws.com/EcHo.aPi/echo-api-cert.pem",
		"https://s3.amazonaws.com/invalid.path/echo-api-cert.pem",
		"https://s3.amazonaws.com:563/echo.api/echo-api-cert.pem",
		"https://s3.amazonaws.com/echo.api/../evil/cert.pem",
	}
	for _, u := range good {
		if err := ValidCertURL(u); err != nil {
			t.Errorf("%s: %v", u, err)
		}
	}
	for _, u := range bad {
		if err := ValidCertURL(u); err == nil {
			t.Errorf("%s: accepted", u)
		}
	}
}

func TestCheckTimestamp(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	if err := CheckTimestamp("2026-12-17T11:59:00Z", now); err != nil {
		t.Error(err)
	}
	if err := CheckTimestamp("2026-12-17T11:57:00Z", now); err == nil {
		t.Error("3 min old accepted")
	}
	if err := CheckTimestamp("garbage", now); err == nil {
		t.Error("garbage accepted")
	}
}

type pki struct {
	roots *x509.CertPool
	chain []byte
	key   *rsa.PrivateKey
}

func newPKI(t *testing.T, san string) pki {
	t.Helper()
	now := time.Now()
	caKey, _ := rsa.GenerateKey(rand.Reader, 2048)
	caTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test root"},
		NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	caDER, _ := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	ca, _ := x509.ParseCertificate(caDER)

	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	leafTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: san},
		NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour),
		DNSNames: []string{san}, KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	leafDER, _ := x509.CreateCertificate(rand.Reader, leafTmpl, ca, &key.PublicKey, caKey)

	roots := x509.NewCertPool()
	roots.AddCert(ca)
	chain := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leafDER})
	chain = append(chain, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})...)
	return pki{roots: roots, chain: chain, key: key}
}

func (p pki) sign(body []byte) string {
	sum := sha256.Sum256(body)
	sig, _ := rsa.SignPKCS1v15(rand.Reader, p.key, crypto.SHA256, sum[:])
	return base64.StdEncoding.EncodeToString(sig)
}

const certURL = "https://s3.amazonaws.com/echo.api/echo-api-cert.pem"

func TestVerify(t *testing.T) {
	p := newPKI(t, certSAN)
	v := &Verifier{Roots: p.roots, Fetch: func(string) ([]byte, error) { return p.chain, nil }}
	body := []byte(`{"request":{"type":"LaunchRequest"}}`)
	h := http.Header{}
	h.Set("SignatureCertChainUrl", certURL)
	h.Set("Signature-256", p.sign(body))

	if err := v.Verify(h, body); err != nil {
		t.Fatalf("valid request rejected: %v", err)
	}
	if err := v.Verify(h, []byte(`{"request":{"type":"IntentRequest"}}`)); err == nil {
		t.Error("tampered body accepted")
	}
	h2 := h.Clone()
	h2.Set("SignatureCertChainUrl", "https://evil.example/echo.api/cert.pem")
	if err := v.Verify(h2, body); err == nil {
		t.Error("bad cert url accepted")
	}
	h3 := h.Clone()
	h3.Del("Signature-256")
	if err := v.Verify(h3, body); err == nil {
		t.Error("missing signature accepted")
	}
}

func TestVerifyWrongSAN(t *testing.T) {
	p := newPKI(t, "attacker.example.com")
	v := &Verifier{Roots: p.roots, Fetch: func(string) ([]byte, error) { return p.chain, nil }}
	body := []byte(`{}`)
	h := http.Header{}
	h.Set("SignatureCertChainUrl", certURL)
	h.Set("Signature-256", p.sign(body))
	if err := v.Verify(h, body); err == nil {
		t.Error("cert without echo-api.amazon.com accepted")
	}
}

func TestVerifyUntrustedRoot(t *testing.T) {
	p := newPKI(t, certSAN)
	other := newPKI(t, certSAN)
	v := &Verifier{Roots: other.roots, Fetch: func(string) ([]byte, error) { return p.chain, nil }}
	body := []byte(`{}`)
	h := http.Header{}
	h.Set("SignatureCertChainUrl", certURL)
	h.Set("Signature-256", p.sign(body))
	if err := v.Verify(h, body); err == nil {
		t.Error("chain from an untrusted root accepted")
	}
}
